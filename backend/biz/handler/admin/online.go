package admin

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetOnlineUsers 获取在线用户列表
func GetOnlineUsers(ctx context.Context, c *app.RequestContext) {
	list := globals.OnlineTracker.List()
	utils.Ok(ctx, c, code.Success, map[string]any{
		"list":  list,
		"count": len(list),
	})
}

// ForceLogout 强制下线
func ForceLogout(ctx context.Context, c *app.RequestContext) {
	var req struct {
		UserID int64 `json:"user_id" binding:"required"`
	}
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 先拉黑令牌再从在线表里摘掉。
	//
	// 只调 Remove 的话"强制下线"只是把这一行从在线列表里抹了：
	// 用户手上的 JWT 是自包含的，下一次请求照样通过鉴权，还会被
	// TouchOnline 重新写回在线列表——管理员看到的是"踢了又冒出来"。
	// jti/exp 由 TouchOnline 在每次请求时记进会话（见 pkg/online.Token）。
	//
	// 会话里的令牌要**逐张**拉黑，不能只拉最后活跃的那一张：同一个账号在手机、
	// 网页、另一台电脑上各持一张自包含的 JWT，只吊销一张等于只踢掉一台设备，
	// 其余设备毫无察觉地继续在线——而按下这个按钮的场景（账号被盗、员工离职）
	// 想踢的恰恰是"别的那几台"。
	//
	// 逐张拉黑仍然不够：会话表每个用户最多留 10 张令牌，超出按 exp 最早淘汰
	// （见 pkg/online.upsertToken）。被踢的人只要在被踢前连开 11 个会话，
	// 最早那张就已经被挤出集合，这个循环根本遍历不到它 ——
	// "强制下线"对那张令牌完全无效，而它恰恰是最可能被复制走的那张（最早签发）。
	// 所以再打一个**主体级**的失效时间戳：凡 orig_iat 早于此刻的令牌一律拒绝，
	// 与会话表里存了几张令牌无关。两者互补 —— 时间戳管"此刻之前的全部会话"，
	// jti 黑名单管"这张具体的令牌"（后者对没有 orig_iat 的历史令牌仍然必要）。
	middleware.MarkForceLogout(ctx, middleware.SubjectUser, req.UserID)

	revoked := 0
	if sess := globals.OnlineTracker.Session(req.UserID); sess != nil {
		for _, tok := range sess.Tokens {
			middleware.RevokeJTI(ctx, tok.JTI, tok.ExpiresAt)
			revoked++
		}
	}
	if revoked == 0 {
		hlog.CtxWarnf(ctx, "[ADMIN] 强制下线：用户 %d 无可吊销的令牌标识（可能自本次启动后未再请求过），"+
			"已打主体级失效时间戳并从在线列表移除", req.UserID)
	} else {
		hlog.CtxInfof(ctx, "[ADMIN] 强制下线：用户 %d 已吊销 %d 张令牌", req.UserID, revoked)
	}
	globals.OnlineTracker.Remove(req.UserID)
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminLogout POST /api/v1/admin/logout —— 管理员登出。
//
// 此前管理端**没有**登出接口：前端"退出登录"只是把本地存的令牌删了，
// 那串字符在 AccessTokenTTL（默认 2h）内依旧有效——共用电脑上退出登录、
// 或怀疑令牌泄露时主动退出，实际什么都没发生。
//
// 免菜单权限（admin:logout:post 在 adminAuthWhitelist 里）：
// 任何已登录管理员都必须能把自己踢下线，权限没配全不该成为退不出去的理由。
func AdminLogout(ctx context.Context, c *app.RequestContext) {
	middleware.RevokeCurrentToken(ctx, c)
	middleware.ClearAdminAuthCookie(c)
	utils.Ok(ctx, c, code.Success, nil)
}
