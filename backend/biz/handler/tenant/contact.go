package tenant

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/tenant_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// SendContactCode POST /api/v1/tenant/contact/send-code  body: {"channel":"email|sms","target":"..."}
// 客户改联系邮箱 / 手机前收验证码；保存还是走 PUT /api/v1/tenant，带上 contact_email_code / contact_phone_code。
// 响应 data.need_code=false：和现在的、或和主账号绑定的一样，不用验证，也没有发码。
func SendContactCode(ctx context.Context, c *app.RequestContext) {
	tid := middleware.TenantIDFromRequest(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.TenantUserIdentityMissing)
		return
	}
	var req tenant_service.ContactCodeReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	need, ret := tenant_service.Get().SendContactCode(ctx, c, tid, req)
	utils.Ok(ctx, c, ret, map[string]any{"need_code": need})
}
