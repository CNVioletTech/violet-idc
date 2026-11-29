package auth_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/service/agreement_service"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// CodeLoginReq 邮箱 / 手机验证码登录。
type CodeLoginReq struct {
	// Channel email / sms；留空按 Target 格式猜。
	Channel string `json:"channel"`
	Target  string `json:"target"`
	Code    string `json:"code"`
	// Ref 推广码（可选，与注册表单的 ref 同义）。只在这次登录顺带自动注册了新账号时生效。
	Ref string `json:"ref"`
}

// CodeLogin 用验证码换令牌；后台开了「验证码登录时自动注册」且该渠道满足注册要求时，
// 没注册过的手机号 / 邮箱核过码就直接建号登录。
//
// 所有失败（未开启该方式、自动注册被风控拦下、联系方式属于已注销账号除外）统一回
// VerifyCodeInvalid：「邮箱没绑定账号」「码错了」「账号被禁用」在响应上必须无差别，
// 否则发码接口 + 登录接口合起来就是一台客户邮箱枚举器。真实原因只进审计。
// 例外的那几种都发生在码已核对通过之后——请求方已经证明了自己持有这个号码。
func (s *AuthService) CodeLogin(ctx context.Context, c *app.RequestContext, req *CodeLoginReq) (*auth.LoginResp, int) {
	ch, target, ret := ResolveChannelTarget(req.Channel, req.Target)
	if ret != code.Success {
		return nil, ret
	}
	if ret := agreement_service.Check(ctx, c); ret != code.Success {
		return nil, ret
	}
	settings := authsetting.Load(ctx)
	if (ch == verify_code_service.ChannelEmail && !settings.LoginEmailCode) ||
		(ch == verify_code_service.ChannelSMS && !settings.LoginSMSCode) {
		return nil, code.LoginMethodDisabled
	}

	user := s.findByContact(ctx, ch, target)
	fail := func(username, reason string) (*auth.LoginResp, int) {
		s.auditFailure(ctx, c, username, reason, login_audit_service.LoginTypeCode)
		return nil, code.VerifyCodeInvalid
	}
	if user == nil {
		if !settings.AutoRegisterVia(string(ch)) {
			// 不允许自动注册时，没绑定的目标从来不会真的发码（见 SendAuthCode），这里的码必然核不过；
			// 仍走一遍 Verify 消耗掉可能存在的键，并让耗时与正常路径一致。
			s.fx.verifyCode(ctx, verify_code_service.SceneLogin, ch, target, req.Code)
			return fail(target, login_audit_service.ReasonAccountNotFound)
		}
		if !s.fx.verifyCode(ctx, verify_code_service.SceneLogin, ch, target, req.Code) {
			return fail(target, "code_invalid")
		}
		return s.autoRegister(ctx, c, ch, target, strings.TrimSpace(req.Ref))
	}
	if reason, blocked := middleware.BlockedLoginStatus(user.Status); blocked {
		s.fx.verifyCode(ctx, verify_code_service.SceneLogin, ch, target, req.Code)
		return fail(user.Username, reason)
	}
	if !s.fx.verifyCode(ctx, verify_code_service.SceneLogin, ch, target, req.Code) {
		return fail(user.Username, "code_invalid")
	}

	// 验证码登录也算一次成功登录：清失败计数 / 临时锁，回填最后登录
	if user.LoginFailCount > 0 || !user.LockedUntil.ToTime().IsZero() {
		s.userRepo.ClearLoginLock(ctx, user.Id)
	}
	s.touchLastLogin(ctx, c, user)
	s.fx.audit(ctx, c, login_audit_service.Event{
		Username:    user.Username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   login_audit_service.LoginTypeCode,
		Result:      login_audit_service.ResultSuccess,
	})
	return issueLoginToken(user)
}

// autoRegister 验证码登录时目标还没有账号、且允许自动注册：码已经核过，建号并签发令牌。
//
// 与 Register 守同一套规矩：风控（IP / 邮箱 / 手机号黑名单 + 同 IP 注册频控）、推广码、
// 风控事件关联、登录审计、user.registered 事件。区别只有两处——用户名随机生成
// （绝不拿手机号当用户名，理由见 autoUsername），以及没有密码（以后在个人中心设置）。
func (s *AuthService) autoRegister(ctx context.Context, c *app.RequestContext, ch verify_code_service.Channel, target, ref string) (*auth.LoginResp, int) {
	var email, phone string
	if ch == verify_code_service.ChannelEmail {
		email = target
	} else {
		phone = target
	}
	clientIP := c.ClientIP()
	if ret := s.fx.checkRegister(ctx, clientIP, email, phone); ret != code.Success {
		return nil, ret
	}
	username, ok := s.autoUsername(ctx)
	if !ok {
		return nil, ErrCreateUserFailed
	}
	user, ret := s.createUser(ctx, newAccount{
		Username: username,
		Nickname: autoNickname(email, phone),
		Email:    email,
		Phone:    phone,
	})
	if ret != code.Success {
		return nil, ret
	}
	if ref != "" {
		s.fx.bindReferral(ctx, user.Id, ref)
	}
	s.fx.bindRegistered(ctx, clientIP, user.Id)

	s.touchLastLogin(ctx, c, user)
	s.fx.audit(ctx, c, login_audit_service.Event{
		Username:    user.Username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   login_audit_service.LoginTypeRegister,
		Result:      login_audit_service.ResultSuccess,
		Comments:    "验证码登录时自动注册（" + channelLabel(ch) + "）",
	})
	resp, ret := issueLoginToken(user)
	if ret != code.Success {
		return nil, ret
	}
	s.publishEvent(ctx, mq.SubjectNotificationSend, "user.registered", map[string]any{
		"user_id":  user.Id,
		"username": user.Username,
		"via":      "code_login",
	})
	return resp, code.Success
}

// findByContact 按已绑定的邮箱 / 手机号找账号（不含已注销）。
func (s *AuthService) findByContact(ctx context.Context, ch verify_code_service.Channel, target string) *entity.User {
	if ch == verify_code_service.ChannelEmail {
		return s.userRepo.FindByEmail(ctx, target)
	}
	return s.userRepo.FindByPhone(ctx, target)
}

// touchLastLogin 回填最后登录时间 / IP。失败只记日志，不阻断登录。
func (s *AuthService) touchLastLogin(ctx context.Context, c *app.RequestContext, user *entity.User) {
	now := time.Now()
	ip := c.ClientIP()
	if !s.userRepo.UpdateLastLogin(ctx, user.Id, now, ip) {
		hlog.CtxWarnf(ctx, "code login: update users.last_login failed, userId=%d", user.Id)
	}
	user.LastLoginAt = types.ZeroNullJsonTime(now)
	user.LastLoginIp = zeronull.Text(ip)
}

func issueLoginToken(user *entity.User) (*auth.LoginResp, int) {
	token, expire, err := middleware.GenerateToken(user)
	if err != nil {
		return nil, ErrGenerateToken
	}
	return &auth.LoginResp{Token: token, Expire: expire.Format(time.RFC3339)}, code.Success
}

func channelLabel(ch verify_code_service.Channel) string {
	if ch == verify_code_service.ChannelEmail {
		return "邮箱"
	}
	return "手机号"
}

// ResolveChannelTarget 解析渠道与目标；渠道留空时按目标格式判断。
func ResolveChannelTarget(channel, target string) (verify_code_service.Channel, string, int) {
	ch, ok := verify_code_service.ParseChannel(channel)
	if !ok {
		if v, code0 := verify_code_service.NormalizeTarget(verify_code_service.ChannelEmail, target); code0 == 0 {
			return verify_code_service.ChannelEmail, v, code.Success
		}
		if v, code0 := verify_code_service.NormalizeTarget(verify_code_service.ChannelSMS, target); code0 == 0 {
			return verify_code_service.ChannelSMS, v, code.Success
		}
		return "", "", code.InvalidRequest
	}
	v, ret := verify_code_service.NormalizeTarget(ch, target)
	if ret != 0 {
		return "", "", ret
	}
	return ch, v, code.Success
}
