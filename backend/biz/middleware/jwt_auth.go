package middleware

import (
	"strings"

	"context"
	"errors"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	gojwt "github.com/golang-jwt/jwt/v4"
	"github.com/hertz-contrib/jwt"
)

// JWTAuth 返回JWT认证中间件函数
func JWTAuth() app.HandlerFunc {
	if AuthMiddleware == nil {
		panic("AuthMiddleware not initialized. Call InitJWTMiddleware first.")
	}
	return AuthMiddleware.MiddlewareFunc()
}

// JWTAuthOptional 可选的JWT认证中间件
// 如果提供了令牌则验证，未提供则继续（不设置用户信息）
// 适用于公开接口但登录用户有额外功能的场景
func JWTAuthOptional() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if AuthMiddleware == nil {
			c.Next(ctx)
			return
		}

		token := string(c.GetHeader("Authorization"))
		// 浏览器前端的令牌在 HttpOnly Cookie 里（见 auth_cookie.go）；没有 Authorization 头时兜底读它
		if strings.TrimSpace(token) == "" {
			token = AuthCookieToken(c, UserAuthCookie)
		}
		if token == "" {
			c.Next(ctx)
			return
		}
		// 剥离 Bearer 前缀（ParseTokenString 只接受裸令牌）
		if len(token) > 7 && strings.EqualFold(token[:7], "Bearer ") {
			token = strings.TrimSpace(token[7:])
		}

		// 手动解析 token，无效时静默跳过而非返回 401
		tok, err := AuthMiddleware.ParseTokenString(token)
		if err != nil || tok == nil || !tok.Valid {
			c.Next(ctx)
			return
		}

		claims := jwt.ExtractClaimsFromToken(tok)
		c.Set("JWT_TOKEN", tok)
		c.Set("JWT_PAYLOAD", claims)
		identity := AuthMiddleware.IdentityHandler(ctx, c)

		// 吊销与改密两道闸必须在这里再跑一遍。
		//
		// authorizeUser 是 Authorizator，只有库的 MiddlewareFunc 会调它
		// （hertz-contrib/jwt 的 middlewareImpl）；本函数是手工解析令牌，
		// **不经过 Authorizator**。而挂 JWTAuthOptional 的路由组覆盖了
		// 订单/支付/账单/资产(含提现)/优惠券/实例/购物车/发票等整个资金面 ——
		// 不补这两道闸，登出、强制下线、改密作废在这些路由上全部归零：
		// 令牌被复制走后，攻击者可以一直用到自然过期。
		//
		// 失败时按「匿名」处理而不是 401：本中间件的契约就是"没有有效身份
		// 就继续走"，下游 handler 自己判断是否需要登录（大多返回业务码而非 401）。
		if identity != nil {
			revoked := requestTokenRevoked(ctx, c)
			if !revoked {
				if u, ok := identity.(*UserIdentity); ok && u != nil {
					revoked = tokenIssuedBeforePasswordChange(ctx, claims, SubjectUser, u.UserID) ||
						!subjectActive(ctx, SubjectUser, u.UserID) // 账号被禁用 / 锁定 / 删除
				}
			}
			if revoked {
				// 退化为匿名：把上面 Set 进去的两个键**删掉**，而不是置 nil。
				// hertz-contrib/jwt 的 ExtractClaims 是 `c.Get(...)` 后直接
				// `.(MapClaims)` 断言，键存在但值为 nil 会 panic（Recovery 兜成 500）——
				// 下游 MustGetUserID / TenantResolver 都走 ExtractClaims，
				// 于是"登出后再用旧令牌访问订单列表"这种最普通的场景直接 500。
				delete(c.Keys, "JWT_TOKEN")
				delete(c.Keys, "JWT_PAYLOAD")
				c.Next(ctx)
				return
			}
			c.Set(AuthMiddleware.IdentityKey, identity)
		}
		c.Next(ctx)
	}
}

// GetUserIDFromContext 从上下文获取用户ID（兼容两种中间件）
// 返回用户ID和是否存在
func GetUserIDFromContext(ctx context.Context, c *app.RequestContext) (int64, bool) {
	// 首先尝试从 claims 中获取
	claims := jwt.ExtractClaims(ctx, c)
	if claims != nil {
		if userID, ok := claims[IdentityKeyUserID].(float64); ok {
			return int64(userID), true
		}
	}

	if identity, ok := GetUserIdentity(c); ok {
		return identity.UserID, true
	}

	return 0, false
}

// GetUsernameFromContext 从上下文获取用户名（兼容两种中间件）
// 返回用户名和是否存在
func GetUsernameFromContext(ctx context.Context, c *app.RequestContext) (string, bool) {
	// 首先尝试从 claims 中获取
	claims := jwt.ExtractClaims(ctx, c)
	if claims != nil {
		if username, ok := claims[IdentityKeyUsername].(string); ok {
			return username, true
		}
	}

	// 备用：从 UserIdentity 中获取
	if identity, ok := GetUserIdentity(c); ok {
		return identity.Username, true
	}

	return "", false
}

// LoginHandler 返回登录处理器
func LoginHandler() app.HandlerFunc {
	if AuthMiddleware == nil {
		panic("AuthMiddleware not initialized. Call InitJWTMiddleware first.")
	}
	return AuthMiddleware.LoginHandler
}

// LogoutHandler 返回登出处理器。
//
// JWT 库自带的 LogoutHandler 只会删 cookie —— 令牌本身是自包含的，
// 登出之后那串字符在到期前依旧有效。这里先把它的 jti 写进吊销黑名单，
// 登出才真的是登出（被复制走的那份也一起失效）。
// 本处理器挂在 JWTAuth 之后（见 biz/router/auth/middleware.go），
// 走到这里时声明已经解析好了。
func LogoutHandler() app.HandlerFunc {
	if AuthMiddleware == nil {
		panic("AuthMiddleware not initialized. Call InitJWTMiddleware first.")
	}
	return func(ctx context.Context, c *app.RequestContext) {
		RevokeCurrentToken(ctx, c)
		AuthMiddleware.LogoutHandler(ctx, c)
	}
}

// RefreshHandler 返回刷新令牌处理器。
//
// 刷新是唯一一条"不经过 JWTAuth 中间件也能拿到新令牌"的路径
// （见 biz/router/auth/middleware.go 的 _refreshtokenMw），因此
// Authorizator 里那两道闸在这里都不会跑。必须在这里自己补上：
//
//  1. 吊销黑名单：不查的话，登出/强制下线之后拿旧令牌来刷新就能续命，
//     而且刷出来的新令牌沿用同一个 jti，等于把吊销无限期地绕过去；
//  2. 改密时间戳：刷新会把 orig_iat 重置成当前时刻，Authorizator 里那道
//     "签发于改密之前"的判断在刷新之后就失效了——必须在刷新前查一次；
//  3. users.status：账号被禁用/锁定之后，只要令牌还在 MaxRefresh 窗口内
//     就能一直换新的，封禁在令牌到期前形同虚设。
func RefreshHandler() app.HandlerFunc {
	if AuthMiddleware == nil {
		panic("AuthMiddleware not initialized. Call InitJWTMiddleware first.")
	}
	return func(ctx context.Context, c *app.RequestContext) {
		if !refreshAllowed(ctx, c) {
			utils.Unauthorized(ctx, c)
			c.Abort()
			return
		}
		AuthMiddleware.RefreshHandler(ctx, c)
	}
}

// refreshAllowed 刷新前置校验。
//
// **过期令牌必须照样跑这三道闸**。刷新这条路径的存在意义就是"拿一张已经
// 过期、但还在 MaxRefresh 窗口内的令牌换新的"——hertz-contrib/jwt 的
// RefreshToken 内部用 SkipClaimsValidation 解析，正常受理过期令牌。
// 而 ParseToken 走的是完整校验，过期时返回 ValidationErrorExpired。
// 如果这里见到 err 就 return true（放行给库处理），那么**所有真正需要刷新的
// 请求**都会绕过黑名单/封禁/改密三道闸——三道闸只对"还没过期"的令牌生效，
// 等于形同虚设：登出、封号、改密之后，等访问令牌自然过期再来刷新即可续命。
//
// 因此：仅仅是过期（ValidationErrorExpired，且不夹带其它错误位）时，
// 从 token 里取声明继续跑三道闸；签名不对、格式不对、缺令牌等其它错误
// 一律直接拒绝（那种令牌本来也刷不出东西，没有放行给库的必要）。
func refreshAllowed(ctx context.Context, c *app.RequestContext) bool {
	tok, err := AuthMiddleware.ParseToken(ctx, c)
	if err != nil {
		// 只接受"纯过期"这一种错误；Errors 是位掩码，必须整体相等，
		// 夹带 SignatureInvalid 等其它位时不能放行。
		var ve *gojwt.ValidationError
		if !errors.As(err, &ve) || ve.Errors != gojwt.ValidationErrorExpired || tok == nil {
			return false
		}
	}
	if tok == nil {
		return false
	}
	claims := jwt.ExtractClaimsFromToken(tok)
	if len(claims) == 0 {
		return false
	}

	if jti, _ := claims[IdentityKeyJTI].(string); IsJTIRevoked(ctx, jti) {
		return false
	}

	userIDFloat, ok := claims[IdentityKeyUserID].(float64)
	if !ok || userIDFloat <= 0 {
		return true
	}
	userID := int64(userIDFloat)

	// 3. 改密时间戳。这一条**必须**在刷新这里单独查：
	//    hertz-contrib/jwt 的 RefreshToken 会把 orig_iat 重置成当前时刻
	//    （auth_jwt.go: newClaims["orig_iat"] = mw.TimeFunc().Unix()），
	//    也就是说刷新一次就能把"签发于改密之前"这个事实抹掉。
	//    不在这里拦的话，另一台设备上的旧令牌只要在 MaxRefresh 窗口内
	//    刷新一次，就能绕过改密作废并无限续命——而改密的全部意义就是断掉它。
	if tokenIssuedBeforePasswordChange(ctx, claims, SubjectUser, userID) {
		hlog.CtxWarnf(ctx, "token refresh rejected: 令牌签发于改密之前, userId=%d", userID)
		return false
	}

	user := repo.NewUserRepo().FindByID(ctx, userID)
	if user == nil {
		// 账号已被删除（软删也查不出来）——不能再给新令牌。
		return false
	}
	if reason, blocked := BlockedLoginStatus(user.Status); blocked {
		hlog.CtxWarnf(ctx, "token refresh rejected: %s, userId=%d status=%d",
			reason, user.Id, user.Status)
		return false
	}
	return true
}

// MustGetUserID 从上下文获取用户ID，如果不存在则返回错误响应并中止请求
func MustGetUserID(ctx context.Context, c *app.RequestContext) (int64, bool) {
	userID, ok := GetUserIDFromContext(ctx, c)
	if !ok {
		utils.Unauthorized(ctx, c)
		c.Abort()
		return 0, false
	}
	return userID, true
}
