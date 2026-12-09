package auth_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/service/agreement_service"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/contact"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// registerExtra 注册请求里 pb 之外的字段（RegisterReq 是生成代码，不能手改）。
//
// 邮箱 / 手机号是否必填由后台「注册强制绑定」决定；填了就必须带对应的验证码
// （scene=register 发的码），否则谁都能拿别人的邮箱注册。
type registerExtra struct {
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	EmailCode string `json:"email_code"`
	SmsCode   string `json:"sms_code"`
}

func bindRegisterExtra(c *app.RequestContext) registerExtra {
	var ex registerExtra
	if body := c.Request.Body(); len(body) > 0 {
		_ = sonic.Unmarshal(body, &ex)
	}
	if ex.Email == "" {
		ex.Email = c.PostForm("email")
	}
	if ex.Phone == "" {
		ex.Phone = c.PostForm("phone")
	}
	if ex.EmailCode == "" {
		ex.EmailCode = c.PostForm("email_code")
	}
	if ex.SmsCode == "" {
		ex.SmsCode = c.PostForm("sms_code")
	}
	ex.Email, ex.Phone = strings.TrimSpace(ex.Email), strings.TrimSpace(ex.Phone)
	ex.EmailCode, ex.SmsCode = strings.TrimSpace(ex.EmailCode), strings.TrimSpace(ex.SmsCode)
	return ex
}

func (s *AuthService) Register(ctx context.Context, c *app.RequestContext, req *auth.RegisterReq) (*auth.RegisterResp, int) {
	settings := authsetting.Load(ctx)
	if !settings.RegisterEnabled {
		return nil, code.RegisterDisabled
	}

	ex := bindRegisterExtra(c)

	// 人机验证。排在风控之前：验证码是最便宜的一道闸，不该让脚本先把风控计数打满。
	// 带着手机号和短信验证码来的、并且后台开了「发验证码要人机验证」时不再要求（需求表 #9）：注册页发短信和注册共用一个
	// 人机验证框，发完短信验证框就换了新题，客户填完短信码点注册又被要求重做一遍。发短信那一步已经过了人机验证，
	// 短信码在后面照样核验（核不过注册不了，每个码最多试 5 次），能证明是人在操作。发码不要人机验证的站点、
	// 不走短信的注册（只填用户名密码、邮箱验证码）照旧要人机验证。
	if !smsCodeStandsInForCaptcha(ctx, ex) {
		if ret := captcha_service.Check(ctx, c, captcha_service.SceneRegister); ret != code.Success {
			return nil, ret
		}
	}

	// 用户协议 / 隐私政策勾选（后台开关 + 存在已发布协议文章时才要求）
	if ret := agreement_service.Check(ctx, c); ret != code.Success {
		return nil, ret
	}

	// 邮箱 / 手机号：格式 → 强制绑定要求 → 风控 → 未被占用 → 验证码
	var email, phone string
	if ex.Email != "" {
		v, ok := contact.NormalizeEmail(ex.Email)
		if !ok {
			return nil, code.InvalidEmailFormat
		}
		email = v
	}
	if ex.Phone != "" {
		v, ok := contact.NormalizePhone(ex.Phone)
		if !ok {
			return nil, code.InvalidPhoneFormat
		}
		phone = v
	}
	if ret := checkRegisterRequire(settings.RegisterRequire, email, phone); ret != code.Success {
		return nil, ret
	}

	// 风控前置：黑名单 IP / 邮箱 / 手机号 + 同 IP 注册频控（risk_service）。
	// 排在格式校验之后：邮箱 / 手机号黑名单要拿归一化后的值去比，
	// 此前这里传的是空串，黑名单里的邮箱 / 手机号从来没拦住过任何一次注册。
	clientIP := c.ClientIP()
	if ret := s.fx.checkRegister(ctx, clientIP, email, phone); ret != code.Success {
		return nil, ret
	}

	// 检查用户名是否已存在
	existingUser := s.userRepo.FindByUsername(ctx, req.Username)
	if existingUser != nil {
		return nil, ErrUsernameExists
	}
	if email != "" && s.userRepo.FindByEmail(ctx, email) != nil {
		return nil, code.EmailAlreadyBound
	}
	if phone != "" && s.userRepo.FindByPhone(ctx, phone) != nil {
		return nil, code.PhoneAlreadyBound
	}
	// 已注销账号占着的邮箱 / 手机号上面查不出来（FindBy* 过滤软删），建号时却会撞唯一键。
	// 在核验（消耗）验证码之前说清楚，免得用户白等一次重发间隔。
	if ret := s.contactsFree(ctx, email, phone); ret != code.Success {
		return nil, ret
	}

	// if err := moderation.GetClient().CheckText(ctx, moderation.EventNickname, req.Username); err != nil {
	// 	return nil, err
	// }

	// 密码强度。pb 上的 vd 标签只约束了 len>=6，"123456" 照样能过；
	// 统一走 password.ValidateStrength（≥8 位 + 字母 + 数字）。
	if err := password.ValidateStrength(req.Password); err != nil {
		return nil, code.PasswordTooWeak
	}

	// 验证码放在所有"便宜"的检查之后：核验会消耗掉这个码，
	// 前面任何一项没过都不该让用户白白再等一次重发间隔。
	if email != "" && !s.fx.verifyCode(ctx, verify_code_service.SceneRegister,
		verify_code_service.ChannelEmail, email, ex.EmailCode) {
		return nil, code.VerifyCodeInvalid
	}
	if phone != "" && !s.fx.verifyCode(ctx, verify_code_service.SceneRegister,
		verify_code_service.ChannelSMS, phone, ex.SmsCode) {
		return nil, code.VerifyCodeInvalid
	}

	// 密码加密
	hashedPassword, err := password.HashPassword(req.Password)
	if err != nil {
		return nil, ErrHashPasswordFailed
	}

	// 创建用户（默认昵称为用户名）
	createdUser, ret := s.createUser(ctx, newAccount{
		Username:     req.Username,
		PasswordHash: hashedPassword,
		Email:        email,
		Phone:        phone,
	})
	if ret != code.Success {
		return nil, ret
	}

	// 推广绑定（可选 ref 推广码；非法码静默忽略）
	if ref := req.GetRef(); ref != "" {
		s.fx.bindReferral(ctx, createdUser.Id, ref)
	}
	// 风控事件关联注册用户（审计追踪用）
	s.fx.bindRegistered(ctx, clientIP, createdUser.Id)

	// 使用 jwt 生成令牌
	accessToken, expire, err := middleware.GenerateToken(createdUser)
	if err != nil {
		return nil, ErrGenerateToken
	}

	// 注册即登录：和密码登录一样留一条登录记录、回填最后登录时间/IP，
	// 否则这次会话在登录审计/风控/客户健康分里都是看不见的。失败只记日志。
	s.fx.audit(ctx, c, login_audit_service.Event{
		Username:    createdUser.Username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   login_audit_service.LoginTypeRegister,
		Result:      login_audit_service.ResultSuccess,
	})
	if !s.userRepo.UpdateLastLogin(ctx, createdUser.Id, time.Now(), clientIP) {
		hlog.CtxWarnf(ctx, "register: update users.last_login failed userId=%d", createdUser.Id)
	}

	// 构建响应
	resp := &auth.RegisterResp{
		Token:  accessToken,
		Expire: expire.Format(time.RFC3339),
	}

	s.publishEvent(ctx, mq.SubjectNotificationSend, "user.registered", map[string]any{
		"user_id":  createdUser.Id,
		"username": createdUser.Username,
	})

	return resp, code.Success
}

// checkRegisterRequire 按「注册强制绑定」策略检查邮箱 / 手机号是否齐全。
func checkRegisterRequire(require, email, phone string) int {
	switch require {
	case authsetting.RequireEmail:
		if email == "" {
			return code.RegisterContactRequired
		}
	case authsetting.RequirePhone:
		if phone == "" {
			return code.RegisterContactRequired
		}
	case authsetting.RequireEither:
		if email == "" && phone == "" {
			return code.RegisterContactRequired
		}
	case authsetting.RequireBoth:
		if email == "" || phone == "" {
			return code.RegisterContactRequired
		}
	}
	return code.Success
}

// smsCodeStandsInForCaptcha 注册请求带的短信验证码能不能顶替人机验证：带了手机号和短信码，并且发码要人机验证
// （那个短信码是过了人机验证才发出来的）。只看有没有带；码对不对在后面核验，核不过整个注册失败。
func smsCodeStandsInForCaptcha(ctx context.Context, ex registerExtra) bool {
	return ex.Phone != "" && ex.SmsCode != "" && captcha_service.Required(ctx, captcha_service.SceneSendCode)
}
