package user

import (
	"context"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// contactReq 绑定联系方式请求。
type contactReq struct {
	Channel string `json:"channel"` // email / sms
	Target  string `json:"target"`
	Code    string `json:"code"`
}

// SendBindCode POST /api/v1/user/contact/send-code —— 已登录用户给待绑定的邮箱 / 手机号发码。
func SendBindCode(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return
	}
	var req contactReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	ch, target, ret := auth_service.ResolveChannelTarget(req.Channel, req.Target)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	if ret := captcha_service.Check(ctx, c, captcha_service.SceneSendCode); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	if !verify_code_service.ChannelAvailable(ch) {
		utils.Error(ctx, c, code.VerifyCodeChannelUnavailable)
		return
	}
	if ret := contactTaken(ctx, ch, target); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	ret = verify_code_service.Send(ctx, verify_code_service.SendRequest{
		Channel: ch, Target: target, Scene: verify_code_service.SceneBind, ClientIP: c.ClientIP(),
		// 已登录：模板里的 {tenant_name} 称呼用昵称，而不是笼统的「用户」
		RecipientName: auth_service.DisplayName(repo.NewUserAuthAccessWithPool(nil).FindByID(ctx, userID)),
	})
	utils.Ok(ctx, c, ret, nil)
}

// BindContact POST /api/v1/user/contact/bind —— 校验验证码后把邮箱 / 手机号写到当前账号。
// 换绑走同一个接口：新目标验证通过即覆盖旧值。
func BindContact(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.MustGetUserID(ctx, c)
	if !ok {
		return
	}
	var req contactReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	ch, target, ret := auth_service.ResolveChannelTarget(req.Channel, req.Target)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	if ret := contactTaken(ctx, ch, target); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	if !verify_code_service.Verify(ctx, verify_code_service.SceneBind, ch, target, strings.TrimSpace(req.Code)) {
		utils.Error(ctx, c, code.VerifyCodeInvalid)
		return
	}
	column := "email"
	if ch == verify_code_service.ChannelSMS {
		column = "phone"
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE users SET `+column+` = $1, updated_at = NOW() WHERE id = $2 AND deleted_at IS NULL`, target, userID); err != nil {
		hlog.CtxErrorf(ctx, "bind contact: update users.%s failed userId=%d: %v", column, userID, err)
		utils.Error(ctx, c, code.DBUpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.ContactBindSuccess, map[string]any{column: target})
}

// contactTaken 目标是否已被其他账号绑定。
func contactTaken(ctx context.Context, ch verify_code_service.Channel, target string) int {
	users := repo.NewUserAuthAccessWithPool(nil)
	if ch == verify_code_service.ChannelEmail {
		if users.FindByEmail(ctx, target) != nil {
			return code.EmailAlreadyBound
		}
		return code.Success
	}
	if users.FindByPhone(ctx, target) != nil {
		return code.PhoneAlreadyBound
	}
	return code.Success
}
