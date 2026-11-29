package adminentry

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// changePasswordReq 自助改密请求体。
type changePasswordReq struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// ChangePassword PUT /api/v1/admin/password —— 管理员改自己的密码。
//
// 此前系统里**没有任何**让管理员改自己密码的接口：只有
// POST /api/v1/admin/users/:user_id/reset-password（改客户的），
// 于是首次部署那把打印在日志里的初始密码永远换不掉，
// 而 setup 向导的「改密码」步骤只是个可以随手点掉的标记。
//
// 三件事必须一起做，缺一不可：
//  1. 校验旧密码——否则任何拿到令牌的人（XSS、借用的浏览器）都能直接改密码锁死账号；
//  2. 校验新密码强度——统一走 password.ValidateStrength；
//  3. 清掉 must_change_password 标记——这是"初始密码已换掉"的唯一事实来源，
//     setup 向导据此打勾（见 biz/handler/setup/setup.go）。
//
// 这条接口在 adminAuthWhitelist 里（任何已登录管理员都放行，否则首次部署
// 强制改密会死锁），所以"要不要允许自助改密"配不成菜单权限，只能是一个
// 后台开关：auth.admin_self_password（登录注册设置页，见 authsetting）。
func ChangePassword(ctx context.Context, c *app.RequestContext) {
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}

	var req changePasswordReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if req.OldPassword == "" || req.NewPassword == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if err := password.ValidateStrength(req.NewPassword); err != nil {
		utils.Error(ctx, c, code.PasswordTooWeak)
		return
	}

	var current, mustChange string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT password, COALESCE(extra ->> 'must_change_password', '')
		 FROM admins WHERE id = $1 AND deleted = false`, adminID).
		Scan(&current, &mustChange); err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN] 自助改密：读取管理员失败 id=%d: %v", adminID, err)
		utils.Error(ctx, c, code.AdminNotFound)
		return
	}

	// 后台开关关掉时不让自助改密（改密改由超管在「管理员管理」里重置）。
	//
	// 例外：还挂着 must_change_password 的账号照旧放行 —— 那是部署时生成的
	// 初始密码还没换掉，一并挡掉的话，关了开关的站点上新建的管理员会被
	// 永久卡在 setup 向导那一步，而向导本身也没有别的出路。
	if !authsetting.Load(ctx).AdminSelfPassword && !authsetting.IsTrue(mustChange) {
		hlog.CtxInfof(ctx, "[ADMIN] 自助改密已关闭，拒绝 id=%d", adminID)
		utils.Error(ctx, c, code.AdminSelfPasswordDisabled)
		return
	}
	if !password.CheckPassword(req.OldPassword, current) {
		utils.Error(ctx, c, code.OldPasswordIncorrect)
		return
	}

	hashed, err := password.HashPassword(req.NewPassword)
	if err != nil {
		utils.Error(ctx, c, code.PasswordHashFailed)
		return
	}

	// 密码与标记必须一条语句改完：分两条的话，第二条失败就会留下
	// "密码已换、向导还催你换"的状态，管理员再改一次也清不掉。
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE admins
		SET password = $2,
		    extra = COALESCE(extra, '{}'::jsonb) - 'must_change_password',
		    updated_at = NOW()
		WHERE id = $1`, adminID, hashed); err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN] 自助改密失败 id=%d: %v", adminID, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}

	// 改完密码作废旧会话，两层缺一不可：
	//  1. 拉黑当前令牌——否则"改密码"对已被偷走的这张令牌毫无作用；
	//  2. 按管理员维度打改密时间戳——拉黑只够得着本次请求带的那一张，
	//     另一台设备上、或已被复制走的令牌服务端没见过 jti，点名拉黑够不着。
	middleware.RevokeCurrentToken(ctx, c)
	middleware.MarkPasswordChanged(ctx, middleware.SubjectAdmin, adminID)

	hlog.CtxInfof(ctx, "[ADMIN] 管理员 %d 已修改自己的密码，旧令牌已作废", adminID)
	utils.Ok(ctx, c, code.PasswordChanged, nil)
}
