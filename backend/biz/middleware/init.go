package middleware

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/agreement_service"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/contact"
	"Printf/backend_template/pkg/online"
	"Printf/backend_template/pkg/password"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	hertzI18n "github.com/hertz-contrib/i18n"
	"github.com/hertz-contrib/jwt"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// AuthMiddleware JWT认证中间件实例
var AuthMiddleware *jwt.HertzJWTMiddleware

// 身份标识键
const (
	IdentityKeyUserID    = "user_id"
	IdentityKeyUsername  = "username"
	IdentityKeyNickname  = "nickname"
	IdentityKeyTokenType = "token_type"
	TokenTypeUser        = "user"
	TokenTypeAdmin       = "admin"
)

// loginRequest 登录请求结构
type loginRequest struct {
	Username string `form:"username" json:"username" binding:"required"`
	Password string `form:"password" json:"password" binding:"required"`
}

// 客户账号的失败锁定阈值，与管理员侧（admin_service）保持一致。
// 客户账号背后是钱包余额和云主机控制权，限流只能压慢撞库速度，压不住慢速长跑
const (
	maxUserLoginFailCount = 5
	userLoginLockDuration = 30 * time.Minute
)

// 账号不存在/账号无密码时用来空跑一次 bcrypt 的占位哈希（明文是随机串，生成后即丢弃，永远比对失败）。
// 直接 return 会让这两条分支比"密码错误"快上一个 bcrypt 的量级，
// 光靠响应时间同样能枚举出哪些客户账号存在。
const absentUserPasswordHash = "$2a$10$0t0dWVFY8zraYgWrnn9pOufhiCh3E/qAcy.2FgLNbOcCBeFvu/2aa"

// UserIdentity 用户身份信息（存储在上下文中）
type UserIdentity struct {
	UserID   int64
	Username string
	Nickname string
}

// GetUserID 实现 utils.CurrentUserID 依赖的行为接口，理由同 AdminIdentity.GetAdminID。
func (u *UserIdentity) GetUserID() int64 {
	if u == nil {
		return 0
	}
	return u.UserID
}

// InitJWTMiddleware 初始化JWT中间件
func InitJWTMiddleware() error {
	var err error

	cfg := globals.Cfg.Security.JWT

	AuthMiddleware, err = jwt.New(&jwt.HertzJWTMiddleware{
		Realm:       "backend-template",
		Key:         []byte(cfg.Secret),
		Timeout:     cfg.AccessTokenTTL,
		MaxRefresh:  cfg.RefreshTokenTTL,
		IdentityKey: IdentityKeyUserID,
		// 头优先、Cookie 兜底：API 客户端照旧带 Authorization；浏览器前端只有 HttpOnly Cookie（见 auth_cookie.go）
		TokenLookup:      "header: Authorization, cookie: " + UserAuthCookie,
		TokenHeadName:    "Bearer",
		SigningAlgorithm: "HS256",

		// Authenticator 验证用户登录凭据
		Authenticator: authenticateUser,

		// PayloadFunc 添加自定义声明到令牌
		PayloadFunc: createPayload,

		// IdentityHandler 从令牌中提取用户身份
		IdentityHandler: extractIdentity,

		// Authorizator 授权检查（默认允许所有已认证用户）
		Authorizator: authorizeUser,

		// 未授权响应处理器
		Unauthorized: unauthorizedResponse,

		// 自定义响应处理器
		LoginResponse:   loginResponse,
		LogoutResponse:  logoutResponse,
		RefreshResponse: refreshResponse,

		// 时间函数
		TimeFunc: time.Now,
	})

	return err
}

// authenticateUser 验证用户登录凭据
func authenticateUser(ctx context.Context, c *app.RequestContext) (any, error) {
	var req loginRequest
	if err := c.BindAndValidate(&req); err != nil {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.LoginValuesMissing)))
	}

	// 后台可关闭账号密码登录（只留验证码 / 第三方）。
	if !authsetting.Load(ctx).LoginPassword {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.LoginMethodDisabled)))
	}

	// 用户协议勾选（后台开关 + 存在已发布协议文章时才要求）
	if ret := agreement_service.Check(ctx, c); ret != code.Success {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(ret)))
	}

	// 人机验证（后台「登录需要验证码」或 APP_SECURITY_CAPTCHA_LOGIN_ENABLED）。
	// 放在查库之前：验证码没过就不该消耗一次数据库查询和一次 bcrypt，
	// 否则验证码起不到"抬高单次尝试成本"的作用。
	if ret := VerifyLoginCaptcha(ctx, c); ret != code.Success {
		recordUserLoginAudit(ctx, c, &userLoginFailure{
			reason: login_audit_service.ReasonPasswordIncorrect, username: req.Username})
		return nil, errors.New(CaptchaFailedMessage(ctx))
	}

	userRepo := repo.NewUserRepo()
	user, failure := verifyUserCredentials(ctx, userRepo, req.Username, req.Password)
	if user == nil {
		// 响应上"账号不存在 / 密码错误 / 账号已锁定"必须完全一致（理由见 verifyUserCredentials），
		// 但审计里要留下真实原因，否则被撞库时只能看到一堆无差别的失败
		recordUserLoginAudit(ctx, c, failure)
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.InvalidCredentials)))
	}

	// 登录成功：回填最后登录时间/IP（客户健康分的"长期未登录"信号依赖此列），
	// 并写一条 login_records（admin_id 留空 + subject_type=user，见 login_audit_service）。
	// 两者失败都只记日志，不阻断登录。
	now := time.Now()
	ip := c.ClientIP()
	login_audit_service.Record(ctx, c, login_audit_service.Event{
		Username:    user.Username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   login_audit_service.LoginTypePassword,
		Result:      login_audit_service.ResultSuccess,
	})
	if !userRepo.UpdateLastLogin(ctx, user.Id, now, ip) {
		hlog.CtxWarnf(ctx, "user login audit: update users.last_login failed, userId=%d username=%s",
			user.Id, user.Username)
	}
	user.LastLoginAt = types.ZeroNullJsonTime(now)
	user.LastLoginIp = zeronull.Text(ip)

	// 返回用户实体，将被传递给 PayloadFunc
	return user, nil
}

// userLoginFailure 一次客户登录失败的审计事实。
// 只进 login_records，绝不出现在响应里——它区分了各种失败原因，泄出去就是枚举面。
type userLoginFailure struct {
	reason   string
	username string
}

// recordUserLoginAudit 把失败事实写进 login_records。
// admin_id 恒为空：该列的外键指向 admins(id)，客户 ID 写进去必然违反约束。
// tenant_id 也不填——查租户要多打一次库，为一条旁路审计不值得。
func recordUserLoginAudit(ctx context.Context, c *app.RequestContext, f *userLoginFailure) {
	if f == nil {
		return
	}
	login_audit_service.RecordFailure(ctx, c, login_audit_service.SubjectUser, 0,
		f.username, f.reason, login_audit_service.LoginTypePassword, 0)
}

// verifyUserCredentials 校验客户凭据并维护失败计数/锁定状态。
// 第一个返回值为 nil 表示不予放行，此时第二个返回值给出仅供审计的失败原因。
//
// 所有失败分支（账号不存在、无密码、锁定中、密码错误）对外必须完全一致：
// 一旦给"账号已锁定"单独一个错误码或文案，攻击者只要对任意用户名连送 5 个错误密码，
// 看第 6 次的返回就能确定这个账号是否存在——登录接口就成了免费的客户账号枚举器，
// 枚举出来的账号还能被同一手法定点锁死。所以锁定状态只写日志和审计，不出现在响应里。
// legacyPasswordUpgrader 旧哈希校验通过后把密码换成 bcrypt 的回调，由迁移模块注册
// （SetLegacyPasswordUpgrader）。放回调而不是直接 import 迁移模块，避免 middleware 依赖业务服务。
var legacyPasswordUpgrader func(ctx context.Context, userID int64, plain string)

// SetLegacyPasswordUpgrader 注册旧密码升级回调。
func SetLegacyPasswordUpgrader(f func(ctx context.Context, userID int64, plain string)) {
	legacyPasswordUpgrader = f
}

func verifyUserCredentials(ctx context.Context, userRepo repo.UserRepo, username, plainPassword string) (*entity.User, *userLoginFailure) {
	user := findUserByAccount(ctx, userRepo, username)
	if user == nil {
		password.CheckPassword(plainPassword, absentUserPasswordHash)
		return nil, &userLoginFailure{reason: login_audit_service.ReasonAccountNotFound, username: username}
	}

	// 密码为空表示该账号只能走第三方登录，不参与失败计数（本来就没有密码可撞）。
	// 审计归类为 password_incorrect：这条路径上提交的密码确实没能通过校验，
	// 且不额外造一个枚举值，免得日志把"哪些账号是三方登录"也一并交代出去
	if user.Password == "" {
		password.CheckPassword(plainPassword, absentUserPasswordHash)
		return nil, &userLoginFailure{reason: login_audit_service.ReasonPasswordIncorrect, username: user.Username}
	}

	// 账号状态拦在密码校验之前，位置与下面的"锁定中"一致。
	//
	// 选之前而不是之后，是因为 status 是管理员显式置的终态，跟本次提交的密码对不对无关：
	// 放到密码校验之后的话，一个已被禁用的客户输错密码会被记成 password_incorrect，
	// 还会把 login_fail_count 一路顶到上限，给一个本来就进不来的账号再叠一层 30 分钟的锁，
	// 审计表里于是全是噪音，排查时看不出人家其实是被禁用了。
	//
	// "放之前会有时序差"这个顾虑靠空跑一次 bcrypt 消掉（与"锁定中"分支同样处理）：
	// 直接 return 会比"密码错误"快上一个 bcrypt 的量级，光看响应耗时就能把
	// "哪些账号被禁用/锁定"扫出来，等于换了个信道的账号枚举。
	if reason, blocked := BlockedLoginStatus(user.Status); blocked {
		password.CheckPassword(plainPassword, user.Password)
		hlog.CtxWarnf(ctx, "user login rejected: status=%d, userId=%d username=%s",
			user.Status, user.Id, user.Username)
		return nil, &userLoginFailure{reason: reason, username: user.Username}
	}

	lockedUntil := user.LockedUntil.ToTime()
	if !lockedUntil.IsZero() && lockedUntil.After(time.Now()) {
		// 锁定期内一律拒绝，且不再递增计数：递增会让每次尝试都把 locked_until 往后推 30 分钟，
		// 攻击者持续发错误密码就能把账号永久锁死。
		// 这里仍空跑一次 bcrypt，让"已锁定"和"密码错误"在响应耗时上无法区分
		password.CheckPassword(plainPassword, user.Password)
		hlog.CtxWarnf(ctx, "user login rejected: account locked, userId=%d username=%s until=%s",
			user.Id, user.Username, lockedUntil.Format(time.RFC3339))
		return nil, &userLoginFailure{reason: login_audit_service.ReasonAccountLocked, username: user.Username}
	}
	if !lockedUntil.IsZero() {
		// 锁定期已过：必须在校验密码之前把失败计数连同 locked_until 一起清掉。
		// 否则计数仍停在上限，下一次密码错误会被 IncrLoginFailCountAndLock 的
		// CASE WHEN login_fail_count + 1 >= maxFail 直接命中，锁再往后推 30 分钟，
		// 攻击者每 30 分钟送一个错误密码就能把账号永久锁死。
		// locked_until 为 NULL 但计数 > 0 属于正常累积中（还没到上限），不能清，
		// 清了失败次数永远攒不满，锁定机制形同虚设。
		userRepo.ClearLoginLock(ctx, user.Id)
		user.LoginFailCount = 0
		user.LockedUntil = types.ZeroNullJsonTime{}
	}

	if !password.CheckPassword(plainPassword, user.Password) {
		// 迁移来的账号：bcrypt 不过再试旧系统的哈希（钩子未注册 / 账号没有旧哈希时恒为 false）。
		// 通过即升级成 bcrypt 并清掉旧哈希，下次登录就是正常路径。
		extra, _ := any(user.Extra).(map[string]any)
		if password.CheckLegacy(extra, plainPassword) {
			if up := legacyPasswordUpgrader; up != nil {
				up(ctx, user.Id, plainPassword)
			}
		} else {
			userRepo.IncrLoginFailCountAndLock(ctx, user.Id, maxUserLoginFailCount, userLoginLockDuration)
			return nil, &userLoginFailure{reason: login_audit_service.ReasonPasswordIncorrect, username: user.Username}
		}
	}

	// 登录成功即清空累积的失败痕迹，避免历史计数把下一次偶发失误直接顶到上限
	if user.LoginFailCount > 0 {
		userRepo.ClearLoginLock(ctx, user.Id)
		user.LoginFailCount = 0
	}

	return user, nil
}

// findUserByAccount 账号框里既可以填用户名，也可以填已绑定的邮箱 / 手机号。
//
// 先按用户名精确找（用户名允许包含 @ 或纯数字的老账号），找不到再按格式猜：
// 邮箱、手机号在 users 上都有唯一索引，不会撞出第二个人。
func findUserByAccount(ctx context.Context, userRepo repo.UserRepo, account string) *entity.User {
	if u := userRepo.FindByUsername(ctx, account); u != nil {
		return u
	}
	if email, ok := contact.NormalizeEmail(account); ok {
		return userRepo.FindByEmail(ctx, email)
	}
	if phone, ok := contact.NormalizePhone(account); ok {
		return userRepo.FindByPhone(ctx, phone)
	}
	return nil
}

// BlockedLoginStatus 判断 users.status 是否应当拒绝登录，返回值第二项为 true 时第一项是审计原因。
//
// 导出是因为密码登录不是唯一的发令牌入口：auth_service 的 OAuth 登录/回调
// 拿到已绑定的老账号后也会直接签发令牌，那条路必须用同一份判据，
// 否则被禁用的客户只要绑过微信就能绕开封禁。
//
// 用黑名单而不是白名单（只认 status==1）：users.status 的历史数据是脏的 ——
// 建号路径长期漏设该列，一批老账号停在 0（STATUS_UNSPECIFIED），
// 白名单会把这些付了钱的客户直接锁在门外，一次发布就是一片登录失败。
// 2（未激活）同样放行：系统里压根没有激活流程（没有邮箱验证这一步），
// 拦下来就是个自己永远出不来的死账号。
//
// 只拦管理员主动置的两个终态：3 已禁用、4 已锁定。
// 新增枚举值默认放行，宁可漏拦一个也不批量误伤客户 —— 真要拦，来这里显式加。
func BlockedLoginStatus(status int16) (string, bool) {
	switch status {
	case repo.UserStatusBanned:
		return login_audit_service.ReasonAccountDisabled, true
	case repo.UserStatusLocked:
		return login_audit_service.ReasonAccountStatusLocked, true
	default:
		return "", false
	}
}

// createPayload 创建令牌的自定义声明
func createPayload(data any) jwt.MapClaims {
	if user, ok := data.(*entity.User); ok {
		return jwt.MapClaims{
			IdentityKeyUserID:    user.Id,
			IdentityKeyUsername:  user.Username,
			IdentityKeyNickname:  user.Nickname,
			IdentityKeyTokenType: TokenTypeUser,
			// jti 让这张令牌可被点名吊销（登出/强制下线）。
			// 没有它，签出去的令牌在过期前谁也收不回来。
			IdentityKeyJTI: NewJTI(),
			// 微秒签发时刻：改密后同一秒内重新登录不被误判成旧令牌（见 token_revoke.go）
			IdentityKeyIssuedUs: time.Now().UnixMicro(),
		}
	}
	return jwt.MapClaims{}
}

// extractIdentity 从令牌声明中提取用户身份
func extractIdentity(ctx context.Context, c *app.RequestContext) any {
	claims := jwt.ExtractClaims(ctx, c)

	tokenType, _ := claims[IdentityKeyTokenType].(string)
	if tokenType != TokenTypeUser {
		return nil
	}

	userID, _ := claims[IdentityKeyUserID].(float64)
	username, _ := claims[IdentityKeyUsername].(string)
	nickname, _ := claims[IdentityKeyNickname].(string)

	return &UserIdentity{
		UserID:   int64(userID),
		Username: username,
		Nickname: nickname,
	}
}

// authorizeUser 授权检查
func authorizeUser(data any, ctx context.Context, c *app.RequestContext) bool {
	// 默认允许所有已认证用户
	identity, ok := data.(*UserIdentity)
	if !ok {
		return denySession(c)
	}
	// 吊销检查放在这里而不是包一层中间件：Authorizator 是 JWT 库里
	// 「签名已验、声明已解」之后唯一的统一钩子，包中间件的话每个挂了
	// JWTAuth 的路由组都得记得再挂一遍，漏一个就是一个绕过口。
	// 这里的拒绝都是"令牌失效"，回 401 让前端登出，见 auth_deny.go。
	if requestTokenRevoked(ctx, c) {
		return denySession(c)
	}
	// 改密后签发时刻更早的令牌一律作废（jti 黑名单只覆盖服务端见过的那张，
	// 覆盖不到另一台设备上、或被复制走的那份）。
	if tokenIssuedBeforePasswordChange(ctx, jwt.ExtractClaims(ctx, c), SubjectUser, identity.UserID) {
		return denySession(c)
	}
	// 账号被禁用 / 锁定 / 删除：登录和刷新早就拦了，已签出的令牌这里补上（见 subject_active.go）。
	if !subjectActive(ctx, SubjectUser, identity.UserID) {
		return denySession(c)
	}
	return true
}

// unauthorizedResponse 未授权响应处理器
func unauthorizedResponse(ctx context.Context, c *app.RequestContext, statusCode int, message string) {
	// 将 JWT 库内置英文错误映射到 i18n
	var msg = message
	switch message {
	case jwt.ErrExpiredToken.Error():
		msg = hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.TokenExpired))
	case jwt.ErrEmptyAuthHeader.Error(), jwt.ErrInvalidAuthHeader.Error(),
		jwt.ErrMissingExpField.Error(), jwt.ErrWrongFormatOfExp.Error():
		msg = hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.TokenInvalid))
	case jwt.ErrForbidden.Error():
		// 登录有效、只是没有权限：403，前端不登出。用户端 Authorizator 目前只判
		// 令牌失效（全走下面的 401），子账号权限不足在 tenant_resolver 里另回 68101。
		if !deniedForSession(c) {
			permissionDeniedResponse(ctx, c)
			return
		}
		msg = sessionInvalidMessage(ctx)
	}

	c.JSON(http.StatusUnauthorized, utils.ApiResult{
		Code:    code.Unauthorized,
		Message: msg,
	})
}

// loginResponse 登录成功响应
func loginResponse(ctx context.Context, c *app.RequestContext, statusCode int, token string, expire time.Time) {
	SetUserAuthCookie(c, token, expire)
	c.JSON(http.StatusOK, utils.ApiResult{
		Code:    code.Success,
		Success: true,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.LoginSuccess)),
		Data: map[string]any{
			"token":  token,
			"expire": expire.Format(time.RFC3339),
		},
	})
}

// logoutResponse 登出响应
func logoutResponse(ctx context.Context, c *app.RequestContext, statusCode int) {
	ClearUserAuthCookie(c)
	c.JSON(http.StatusOK, utils.ApiResult{
		Code:    code.Success,
		Success: true,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.LogoutSuccess)),
	})
}

// refreshResponse 刷新令牌响应
func refreshResponse(ctx context.Context, c *app.RequestContext, statusCode int, token string, expire time.Time) {
	SetUserAuthCookie(c, token, expire)
	c.JSON(http.StatusOK, utils.ApiResult{
		Code:    code.Success,
		Success: true,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.TokenRefreshed)),
		Data: map[string]any{
			"token":  token,
			"expire": expire.Format(time.RFC3339),
		},
	})
}

// GetUserIdentity 从上下文获取用户身份信息
func GetUserIdentity(c *app.RequestContext) (*UserIdentity, bool) {
	value, exists := c.Get(IdentityKeyUserID)
	if !exists {
		return nil, false
	}

	if identity, ok := value.(*UserIdentity); ok {
		return identity, true
	}
	return nil, false
}

// GetUserIDFromClaims 从JWT声明中获取用户ID
func GetUserIDFromClaims(ctx context.Context, c *app.RequestContext) (int64, bool) {
	claims := jwt.ExtractClaims(ctx, c)
	if claims == nil {
		return 0, false
	}

	if userID, ok := claims[IdentityKeyUserID].(float64); ok {
		return int64(userID), true
	}
	return 0, false
}

// GetUsernameFromClaims 从JWT声明中获取用户名
func GetUsernameFromClaims(ctx context.Context, c *app.RequestContext) (string, bool) {
	claims := jwt.ExtractClaims(ctx, c)
	if claims == nil {
		return "", false
	}

	if username, ok := claims[IdentityKeyUsername].(string); ok {
		return username, true
	}
	return "", false
}

// GenerateToken 为用户生成JWT令牌
// 用于OAuth登录和用户注册等非标准登录流程
func GenerateToken(user *entity.User) (token string, expire time.Time, err error) {
	if AuthMiddleware == nil {
		return "", time.Time{}, jwt.ErrFailedTokenCreation
	}

	return AuthMiddleware.TokenGenerator(user)
}

// GetAccessTokenTTL 获取访问令牌过期时间（秒）
func GetAccessTokenTTL() int64 {
	return int64(globals.Cfg.Security.JWT.AccessTokenTTL.Seconds())
}

// TouchOnline 更新在线用户活跃状态的中间件。
//
// 全局挂载（见 internal/server/hertz/server.go）而不是逐个路由组挂：
// JWTAuth 散落在十几个 biz/router/*/middleware.go 与 common_routes.go 里，
// 逐个挂漏一个就是一条"踢不下线"的路由——强制下线要靠这里记下的
// jti/exp 才能把令牌拉黑（见 biz/handler/admin/online.go 的 ForceLogout）。
// 没有用户声明的请求（匿名、管理端令牌用的是 admin_id）在这里直接跳过。
func TouchOnline() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Next(ctx)
		if globals.OnlineTracker == nil {
			return
		}
		// 在请求处理后更新活跃时间
		if userID, ok := GetUserIDFromClaims(ctx, c); ok {
			username, _ := GetUsernameFromClaims(ctx, c)
			// 顺手记下 jti 与 exp：管理端「强制下线」要靠它们把令牌拉黑，
			// 否则被踢的人只是从在线列表里消失，令牌照用不误。
			// Touch 是 upsert 进会话的**令牌集合**（见 pkg/online.upsertToken）：
			// 同一账号多设备各有一张令牌，只记最后一张的话强制下线只踢得掉一台。
			claims := jwt.ExtractClaims(ctx, c)
			jti, _ := claims[IdentityKeyJTI].(string)
			globals.OnlineTracker.Touch(userID, username, c.ClientIP(),
				online.Token{JTI: jti, ExpiresAt: tokenExpiry(claims)})
		}
	}
}
