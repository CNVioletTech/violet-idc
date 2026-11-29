package admin_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/pquerna/otp/totp"
)

const (
	maxLoginFailCount = 5
	loginLockDuration = 30 * time.Minute
)

// 账号不存在时用来空跑一次 bcrypt 的占位哈希（明文无人知晓，永远比对失败）。
// 直接 return 会让"查无此人"比"密码不对"快上一个 bcrypt 的量级，
// 光靠响应时间同样能枚举出哪些管理员账号存在。
const absentAdminPasswordHash = "$2a$10$wuEJuhyk08Hl2DjmH35x2.ClHUuXIRTFunkrdlmYxz8KmbU1yQULG"

func (s *AdminService) AdminLogin(ctx context.Context, c *app.RequestContext, req *admin.AdminLoginReq) (*admin.AdminLoginResp, int) {
	// 人机验证（后台「管理员登录需要验证码」开关）。放在查库之前，理由同客户登录。
	if ret := captcha_service.Check(ctx, c, captcha_service.SceneAdminLogin); ret != code.Success {
		return nil, ret
	}
	adminEntity := s.adminRepo.FindByUsername(ctx, req.Username)
	if adminEntity == nil {
		password.CheckPassword(req.Password, absentAdminPasswordHash)
		// 对外与密码错误共用 InvalidCredentials（否则攻击者零成本就能问出哪个账号存在，
		// 再拿它去撞失败计数做定点锁死），但审计里必须留下真实原因：
		// 满屏 account_not_found 才是扫号正在发生的信号
		s.recordAdminLoginFailure(ctx, c, nil, req.Username, login_audit_service.ReasonAccountNotFound, loginTypePassword)
		return nil, code.InvalidCredentials
	}

	// 被禁用同样只回 InvalidCredentials，与"账号不存在 / 密码错误"逐字节一致。
	// 独立的 AdminAccountDisabled 等于告诉攻击者"这个用户名确实存在，只是被封了"，
	// 拿去撞库/社工都是现成的线索；客户侧（middleware.verifyUserCredentials）本轮已统一，
	// 管理端账号价值更高，没有理由反而更松。
	// 空跑一次 bcrypt 是为了堵掉第二条信道：直接 return 会比密码错误快一个 bcrypt 的量级，
	// 光看响应耗时照样能把"哪些管理员被禁用"扫出来。真实原因只落审计。
	// deleted 是 admins 的软删标记：鉴权路径（middleware.subjectActive）不认这种账号，
	// 这里不拦的话会"登录成功、下一个请求就 401"。
	if adminEntity.Status != 1 || adminEntity.Deleted {
		password.CheckPassword(req.Password, adminEntity.Password)
		s.recordAdminLoginFailure(ctx, c, adminEntity, "", login_audit_service.ReasonAccountDisabled, loginTypePassword)
		return nil, code.InvalidCredentials
	}

	lockedUntilTime := adminEntity.LockedUntil.ToTime()
	if !lockedUntilTime.IsZero() {
		if lockedUntilTime.After(time.Now()) {
			// 锁定与禁用是同一类枚举信道，而且更好用：对任意用户名连送 5 个错误密码，
			// 第 6 次收到"已锁定"就说明这个管理员存在 —— 不存在的账号永远只回密码错误。
			// 所以这里同样统一成 InvalidCredentials + 空跑 bcrypt。
			// 代价是管理员自己被锁时看不到"已锁定"的提示，只能等 30 分钟或找人解；
			// 这个提示的价值撑不起一个免费的账号枚举器，客户侧也是这么取舍的。
			password.CheckPassword(req.Password, adminEntity.Password)
			s.recordAdminLoginFailure(ctx, c, adminEntity, "", login_audit_service.ReasonAccountLocked, loginTypePassword)
			return nil, code.InvalidCredentials
		}
		// 锁定期已过：必须在校验密码之前把失败计数连同 locked_until 一起清掉。
		// 否则计数仍停在上限，下一次密码错误会被 IncrLoginFailCountAndLock 的
		// CASE WHEN login_fail_count + 1 >= maxFail 直接命中，锁再往后推 30 分钟，
		// 攻击者每 30 分钟送一个错误密码就能把账号永久锁死。
		// locked_until 为 NULL 但计数 > 0 属于正常累积中（还没到上限），不能清，
		// 清了失败次数永远攒不满，锁定机制形同虚设。
		s.adminRepo.ClearLoginLock(ctx, adminEntity.Id)
		adminEntity.LoginFailCount = 0
		adminEntity.LockedUntil = types.ZeroNullJsonTime{}
	}

	if !password.CheckPassword(req.Password, adminEntity.Password) {
		s.adminRepo.IncrLoginFailCountAndLock(ctx, adminEntity.Id, maxLoginFailCount, loginLockDuration)
		s.recordAdminLoginFailure(ctx, c, adminEntity, "", login_audit_service.ReasonPasswordIncorrect, loginTypePassword)
		return nil, code.InvalidCredentials
	}

	loginType := loginTypePassword
	if adminEntity.TotpEnabled {
		if req.TotpCode == nil || *req.TotpCode == "" {
			// 不记审计：开了双因子的账号本来就是两步提交，第一步只带密码是正常流程，
			// 记下来等于每次正常登录都产出一条"失败"，把真失败淹没掉
			return nil, code.AdminTotpRequired
		}
		secret := string(adminEntity.TotpSecret)
		if !totp.Validate(*req.TotpCode, secret) {
			// 动态码只有 10^6 空间，不计入失败计数等于给拿到密码的人留了无限次爆破机会
			s.adminRepo.IncrLoginFailCountAndLock(ctx, adminEntity.Id, maxLoginFailCount, loginLockDuration)
			// 密码已经对了却卡在动态码，说明密码可能已泄露，这条审计的价值高于其它失败
			s.recordAdminLoginFailure(ctx, c, adminEntity, "", login_audit_service.ReasonTotpInvalid, loginTypeTotp)
			return nil, code.AdminTotpInvalid
		}
		loginType = loginTypeTotp
	}

	if adminEntity.LoginFailCount > 0 {
		s.adminRepo.ResetLoginFailCount(ctx, adminEntity.Id)
	}

	token, expire, err := middleware.GenerateAdminToken(adminEntity)
	if err != nil {
		return nil, code.TokenGenerateFailed
	}

	// 登录审计 + 最后登录回填，失败只记日志不阻断登录（见 login_record.go）
	s.recordAdminLogin(ctx, c, adminEntity, loginType)

	return &admin.AdminLoginResp{
		Token:  token,
		Expire: expire.Format(time.RFC3339),
		Admin:  convertToAdminInfo(adminEntity),
	}, code.LoginSuccess
}

func convertToAdminInfo(adminEntity *entity.Admin) *admin.AdminInfo {
	if adminEntity == nil {
		return nil
	}

	return &admin.AdminInfo{
		UserId:         adminEntity.Id,
		Username:       adminEntity.Username,
		Email:          string(adminEntity.Email),
		Nickname:       string(adminEntity.Nickname),
		Status:         int32(adminEntity.Status),
		OrganizationId: int64(adminEntity.OrganizationId),
		Sex:            string(adminEntity.Sex),
		Phone:          string(adminEntity.Phone),
		Avatar:         string(adminEntity.Avatar),
		TenantId:       adminEntity.TenantId,
		CreateTime:     adminEntity.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
		TotpEnabled:    adminEntity.TotpEnabled,
	}
}
