package user

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/biz/utils"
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

// ChangePassword PUT /api/v1/user/password —— 客户改自己的密码。
//
// 此前客户完全没有改密码的途径：只有管理员的
// POST /api/v1/admin/users/:user_id/reset-password 能改，
// 也就是说密码疑似泄露时客户只能提工单等人工处理。
//
// 旧密码必须校验：令牌被偷走（XSS、共用设备）时，无需旧密码的改密接口
// 会让攻击者直接把账号锁死——而账号背后是钱包余额和云主机控制权。
func ChangePassword(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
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

	userRepo := repo.NewUserRepo()
	existing := userRepo.FindByID(ctx, userID)
	if existing == nil {
		utils.Error(ctx, c, code.UserNotFound)
		return
	}
	// Password 为空表示这是个无密码账号（验证码 / 第三方注册），没有"旧密码"可校验。
	// 这类账号设密码走 POST /api/v1/user/password/init（要收已绑定手机号 / 邮箱的验证码），
	// 不能从这里悄悄塞一个进去。给独立错误码，前端据此换成「设置登录密码」。
	if existing.Password == "" {
		utils.Error(ctx, c, code.PasswordNotSet)
		return
	}
	if !password.CheckPassword(req.OldPassword, existing.Password) {
		utils.Error(ctx, c, code.OldPasswordIncorrect)
		return
	}

	hashed, err := password.HashPassword(req.NewPassword)
	if err != nil {
		utils.Error(ctx, c, code.PasswordHashFailed)
		return
	}
	existing.Password = hashed
	if !userRepo.Update(ctx, existing) {
		hlog.CtxErrorf(ctx, "[USER] 自助改密失败 id=%d", userID)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}

	// 改完密码把当前令牌拉黑：不拉黑的话，"我怀疑密码泄露了所以改密码"
	// 这个动作对已经被偷走的令牌毫无作用，对方在令牌到期前照样能用。
	// 客户端需要用新密码重新登录。
	middleware.RevokeCurrentToken(ctx, c)
	// 再按用户维度打一个时间戳：拉黑只覆盖**本次请求带的**那一张令牌，
	// 同一账号在另一台设备上、或已被复制走的那些令牌，服务端从来没见过 jti，
	// 点名拉黑够不着。时间戳让改密之前签发的所有令牌一次性失效。
	middleware.MarkPasswordChanged(ctx, middleware.SubjectUser, userID)

	utils.Ok(ctx, c, code.PasswordChanged, nil)
}

// SendInitPasswordCode POST /api/v1/user/password/init/send-code ——
// 无密码账号设置登录密码前，给自己已绑定的手机号 / 邮箱发验证码。
// 收件目标只取账号上已绑定的值，不接受请求体里的号码。
func SendInitPasswordCode(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return
	}
	var req auth_service.SetPasswordCodeReq
	if body := c.Request.Body(); len(body) > 0 {
		if err := sonic.Unmarshal(body, &req); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	ret, channel := auth_service.Get().SendSetPasswordCode(ctx, c, userID, &req)
	utils.Ok(ctx, c, ret, map[string]any{"channel": channel})
}

// InitPassword POST /api/v1/user/password/init —— 无密码账号设置登录密码（验证码校验）。
//
// 与 ChangePassword 不同，这里**不吊销当前令牌**：本人在已登录状态下第一次设密码，
// 没有"密码泄露"的前提，踢下线只会让人莫名其妙地重新登录一次。
func InitPassword(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return
	}
	var req auth_service.InitPasswordReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if req.NewPassword == "" || req.Code == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	utils.Ok(ctx, c, auth_service.Get().InitPassword(ctx, userID, &req), nil)
}
