package middleware

import (
	"context"
	"errors"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	hertzI18n "github.com/hertz-contrib/i18n"
	"github.com/hertz-contrib/jwt"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// AdminAuthMiddleware JWT认证中间件实例（管理员专用）
var AdminAuthMiddleware *jwt.HertzJWTMiddleware

// 管理员身份标识键
const (
	IdentityKeyAdminID   = "admin_id"
	IdentityKeyAdminName = "username"
	IdentityKeyRoleID    = "role_id"
)

// AdminIdentity 管理员身份信息（存储在上下文中）
type AdminIdentity struct {
	AdminID  int64
	Username string
	RoleID   int64
}

// GetAdminID 实现 utils.CurrentAdminID 依赖的行为接口。
// utils 不能反向 import 本包（会成环），只能靠方法集识别身份对象。
func (a *AdminIdentity) GetAdminID() int64 {
	if a == nil {
		return 0
	}
	return a.AdminID
}

// GetAdminName 同上：给 handler 取"操作员是谁"用（审计日志要落用户名）。
// 同样靠方法集识别，不让 handler 反向 import 本包。
func (a *AdminIdentity) GetAdminName() string {
	if a == nil {
		return ""
	}
	return a.Username
}

// adminLoginRequest 管理员登录请求结构
type adminLoginRequest struct {
	Username string `form:"username" json:"username" binding:"required"`
	Password string `form:"password" json:"password" binding:"required"`
}

// InitAdminJWTMiddleware 初始化管理员JWT中间件
func InitAdminJWTMiddleware() error {
	var err error

	cfg := globals.Cfg.Security.JWT

	AdminAuthMiddleware, err = jwt.New(&jwt.HertzJWTMiddleware{
		Realm:            "backend-template-admin",
		Key:              []byte(cfg.AdminSecret),
		Timeout:          cfg.AccessTokenTTL,
		MaxRefresh:       cfg.RefreshTokenTTL,
		IdentityKey:      IdentityKeyAdminID,
		TokenLookup:      "header: Authorization, cookie: " + AdminAuthCookie,
		TokenHeadName:    "Bearer",
		SigningAlgorithm: "HS256",

		Authenticator:   authenticateAdmin,
		PayloadFunc:     createAdminPayload,
		IdentityHandler: extractAdminIdentity,
		Authorizator:    authorizeAdmin,
		Unauthorized:    unauthorizedAdminResponse,

		TimeFunc: time.Now,
	})

	return err
}

// AdminJWTAuth 返回管理员JWT认证中间件函数
func AdminJWTAuth() app.HandlerFunc {
	if AdminAuthMiddleware == nil {
		panic("AdminAuthMiddleware not initialized. Call InitAdminJWTMiddleware first.")
	}
	return AdminAuthMiddleware.MiddlewareFunc()
}

// authenticateAdmin 是 JWT 中间件要求的 Authenticator 回调。
// 当前项目未使用 AdminAuthMiddleware.LoginHandler()，而是通过
// admin_service.AdminLogin + middleware.GenerateAdminToken 自行实现登录，
// 因此本函数实际不会被调用。保留仅为满足 jwt.HertzJWTMiddleware 配置要求。
func authenticateAdmin(ctx context.Context, c *app.RequestContext) (any, error) {
	var req adminLoginRequest
	if err := c.BindAndValidate(&req); err != nil {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.LoginValuesMissing)))
	}

	adminRepo := repo.NewAdminRepo()
	admin := adminRepo.FindByUsername(ctx, req.Username)
	if admin == nil {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.AdminNotFound)))
	}

	if admin.Status != 1 {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.AdminAccountDisabled)))
	}

	lockedUntilTime := admin.LockedUntil.ToTime()
	if !lockedUntilTime.IsZero() && lockedUntilTime.After(time.Now()) {
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.AdminAccountLocked)))
	}

	if !password.CheckPassword(req.Password, admin.Password) {
		adminRepo.IncrLoginFailCountAndLock(ctx, admin.Id, 5, 30*time.Minute)
		return nil, errors.New(hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.AdminLoginFailed)))
	}

	now := time.Now()
	admin.LastLoginAt = types.ZeroNullJsonTime(now)
	ip := c.ClientIP()
	admin.LastLoginIp = zeronull.Text(ip)
	admin.LoginFailCount = 0
	adminRepo.Update(ctx, admin)

	return admin, nil
}

// createAdminPayload 创建管理员令牌的自定义声明
func createAdminPayload(data any) jwt.MapClaims {
	if admin, ok := data.(*entity.Admin); ok {
		return jwt.MapClaims{
			IdentityKeyAdminID:   admin.Id,
			IdentityKeyAdminName: admin.Username,
			IdentityKeyRoleID:    int64(admin.RoleId),
			IdentityKeyTokenType: TokenTypeAdmin,
			// jti：让这张管理员令牌可被点名吊销（见 token_revoke.go）
			IdentityKeyJTI: NewJTI(),
			// 微秒签发时刻：改密 / 禁用后同一秒内重新登录不被误判成旧令牌（见 token_revoke.go）
			IdentityKeyIssuedUs: time.Now().UnixMicro(),
		}
	}
	return jwt.MapClaims{}
}

// extractAdminIdentity 从令牌声明中提取管理员身份
func extractAdminIdentity(ctx context.Context, c *app.RequestContext) any {
	claims := jwt.ExtractClaims(ctx, c)

	tokenType, _ := claims[IdentityKeyTokenType].(string)
	if tokenType != TokenTypeAdmin {
		return nil
	}

	adminID, _ := claims[IdentityKeyAdminID].(float64)
	username, _ := claims[IdentityKeyAdminName].(string)
	roleID, _ := claims[IdentityKeyRoleID].(float64)

	return &AdminIdentity{
		AdminID:  int64(adminID),
		Username: username,
		RoleID:   int64(roleID),
	}
}

// authorizeAdmin 管理员授权检查（基于角色菜单的 RBAC）
func authorizeAdmin(data any, ctx context.Context, c *app.RequestContext) bool {
	identity, ok := data.(*AdminIdentity)
	if !ok {
		return denySession(c)
	}

	// 吊销检查必须在超管放行之前：超管的令牌一样会被登出/强制下线，
	// 放在后面等于给权限最大的那把令牌开了免检通道。
	// 这三种拒绝是"令牌失效"（回 401 让前端登出），不是"没权限"（403），见 auth_deny.go。
	if requestTokenRevoked(ctx, c) {
		return denySession(c)
	}

	// 改密作废同样必须在超管放行之前，理由同上。
	if tokenIssuedBeforePasswordChange(ctx, jwt.ExtractClaims(ctx, c), SubjectAdmin, identity.AdminID) {
		return denySession(c)
	}

	// 账号已被禁用 / 删除：令牌再新也不能用（兜底，见 subject_active.go）。理由同上，在超管放行之前。
	active, roleID, known := adminCurrent(ctx, identity.AdminID)
	if !active {
		return denySession(c)
	}
	// 角色以库里现在的为准，不用令牌里登录那一刻的：换了角色马上按新角色算。
	// 写回身份里，后面的业务层（审批中心、AdminCan）看到的是同一个角色。
	if known {
		identity.RoleID = roleID
	}

	// 超管只认角色编码，不认角色编号：编号是自增的，站长建到那个号的角色一个权限不勾也会变成超管。
	if isSuperAdminRole(ctx, identity.RoleID) {
		return true
	}

	authority := CanonicalAuthority(PathToAuthority(c.FullPath(), string(c.Method())))
	if authority == "" {
		// authority 为空 = 这条路由不在 /api/v1/ 下，PathToAuthority 推不出权限点。
		//
		// 这里原本 `return true`（默认放行），等于：任何一个挂了 AdminJWTAuth 但
		// 不在 /api/v1/ 前缀下的路由，对**任意**已登录管理员完全开放，
		// 无视其角色菜单——RBAC 在这类路由上整个失效。新增一条这样的路由不会有任何提示。
		//
		// 改为默认拒绝（fail-closed）。确实需要"任意已登录管理员都能访问"的
		// 非 /api/v1 路由，在 adminAuthPathWhitelist 里按完整路径显式登记。
		return IsAdminPathWhitelisted(c.FullPath())
	}

	if IsAdminWhitelisted(authority) {
		return true
	}

	allowed := collectAuthorities(ctx, identity.RoleID)
	return allowed[authority] || anyAlternativeAllowed(allowed, authority)
}

// SuperAdminRoleCode 超级管理员角色的编码。认超管只看它，所以这个编码不能随便建、随便改、随便删
// （见 admin_role_service）。
const SuperAdminRoleCode = "super_admin"

// isSuperAdminRole 判断角色 code 是否为 super_admin（种子/约定角色，全量放行）。
// 结果并入权限缓存体系：以特殊 authority 键缓存，避免每请求查库。
func isSuperAdminRole(ctx context.Context, roleID int64) bool {
	if roleID == 0 {
		return false
	}
	if cached := GetCachedAuthorities(roleID); cached != nil {
		return cached["__super_admin__"]
	}
	roleRepo := repo.NewRoleRepo()
	role := roleRepo.FindByID(ctx, roleID)
	// 仓储的 FindByID 不过滤软删：角色被删掉之后，绑在上面的管理员
	// 不该还留着权限。空集合照样进缓存，避免每请求回查。
	if role == nil || role.Deleted {
		SetCachedAuthorities(roleID, map[string]bool{})
		return false
	}
	authSet := authoritiesOf(role.Menu)
	if role.Code == SuperAdminRoleCode {
		authSet["__super_admin__"] = true
	}
	SetCachedAuthorities(roleID, authSet)
	return authSet["__super_admin__"]
}

// authoritiesOf 从角色的菜单快照提取权限串集合。
//
// 快照的语义是「已授权集合」（见 admin_role_service.UpdateRoleMenus）。
// checked 显式为 false 的行是旧版「全表 + 标记」写法留下的脏数据，
// 必须跳过——不跳的话保存过一次权限的角色就是全权限。
// checked 缺失（nil）的是 seed 写的快照，整行存在即已授权。
func authoritiesOf(menu []entity.MenuInfo) map[string]bool {
	authSet := make(map[string]bool, len(menu))
	for _, m := range menu {
		if m.Checked != nil && !*m.Checked {
			continue
		}
		if m.Authority != "" {
			authSet[string(m.Authority)] = true
		}
	}
	return authSet
}

// collectAuthorities 获取角色的权限集合，优先读缓存。
func collectAuthorities(ctx context.Context, roleID int64) map[string]bool {
	if roleID == 0 {
		return nil
	}

	if cached := GetCachedAuthorities(roleID); cached != nil {
		return cached
	}

	roleRepo := repo.NewRoleRepo()
	role := roleRepo.FindByID(ctx, roleID)
	if role == nil || role.Deleted {
		SetCachedAuthorities(roleID, map[string]bool{})
		return nil
	}

	authSet := authoritiesOf(role.Menu)

	SetCachedAuthorities(roleID, authSet)
	return authSet
}

// unauthorizedAdminResponse 管理员未授权响应处理器
func unauthorizedAdminResponse(ctx context.Context, c *app.RequestContext, statusCode int, message string) {
	var msg = message
	switch message {
	case jwt.ErrExpiredToken.Error():
		msg = hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.TokenExpired))
	case jwt.ErrEmptyAuthHeader.Error(), jwt.ErrInvalidAuthHeader.Error(),
		jwt.ErrMissingExpField.Error(), jwt.ErrWrongFormatOfExp.Error():
		msg = hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.TokenInvalid))
	case jwt.ErrForbidden.Error():
		// 登录有效、只是没有这个权限点：403，前端不登出（见 auth_deny.go）
		if !deniedForSession(c) {
			permissionDeniedResponse(ctx, c)
			return
		}
		msg = sessionInvalidMessage(ctx)
	}

	utils.Unauthorized(ctx, c, msg)
}

// GetAdminIDFromContext 从上下文获取管理员ID
func GetAdminIDFromContext(ctx context.Context, c *app.RequestContext) (int64, bool) {
	claims := jwt.ExtractClaims(ctx, c)
	if claims != nil {
		if adminID, ok := claims[IdentityKeyAdminID].(float64); ok {
			return int64(adminID), true
		}
	}

	if identity, ok := GetAdminFromContext(c); ok {
		return identity.AdminID, true
	}

	return 0, false
}

// GetAdminFromContext 从上下文获取管理员身份信息
func GetAdminFromContext(c *app.RequestContext) (*AdminIdentity, bool) {
	value, exists := c.Get(IdentityKeyAdminID)
	if !exists {
		return nil, false
	}

	if identity, ok := value.(*AdminIdentity); ok {
		return identity, true
	}
	return nil, false
}

// MustGetAdminID 从上下文获取管理员ID，如果不存在则返回错误响应并中止请求
func MustGetAdminID(ctx context.Context, c *app.RequestContext) (int64, bool) {
	adminID, ok := GetAdminIDFromContext(ctx, c)
	if !ok {
		utils.Unauthorized(ctx, c)
		c.Abort()
		return 0, false
	}
	return adminID, true
}

// GenerateAdminToken 为管理员生成JWT令牌
func GenerateAdminToken(admin *entity.Admin) (token string, expire time.Time, err error) {
	if AdminAuthMiddleware == nil {
		return "", time.Time{}, jwt.ErrFailedTokenCreation
	}

	return AdminAuthMiddleware.TokenGenerator(admin)
}
