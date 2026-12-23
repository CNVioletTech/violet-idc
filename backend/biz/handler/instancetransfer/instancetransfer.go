// Package instancetransfer 客户自助实例过户（商业版）的 HTTP 薄层。
// 路由见 internal/app/commercial_modules.go，业务在 biz/service/transfer_service。
package instancetransfer

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/handler/sitecms"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/transfer_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hertzI18n "github.com/hertz-contrib/i18n"
)

func actorOf(ctx context.Context, c *app.RequestContext) transfer_service.Actor {
	uid, _ := middleware.GetUserIDFromClaims(ctx, c)
	name, _ := middleware.GetUsernameFromClaims(ctx, c)
	return transfer_service.Actor{
		TenantID: middleware.TenantIDFromRequest(c), UserID: uid,
		Role: middleware.TenantRoleFromRequest(c), Name: name, IP: c.ClientIP(),
	}
}

func adminActorOf(c *app.RequestContext) transfer_service.AdminActor {
	a := transfer_service.AdminActor{IP: c.ClientIP()}
	if id, ok := middleware.GetAdminFromContext(c); ok && id != nil {
		a.AdminID, a.Name = id.AdminID, id.Username
	}
	return a
}

func idParam(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

func bind(c *app.RequestContext, v any) bool {
	body := c.Request.Body()
	if len(body) == 0 {
		return true
	}
	return sonic.Unmarshal(body, v) == nil
}

// Reason 一条不能过户的原因。
type Reason struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func reasonsOf(ctx context.Context, codes []int) []Reason {
	out := make([]Reason, 0, len(codes))
	for _, c := range codes {
		out = append(out, Reason{Code: c, Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(c))})
	}
	return out
}

// failWithReasons 拒绝时把全部原因放进 data.reasons（第一条就是错误码本身）。
func failWithReasons(ctx context.Context, c *app.RequestContext, ret int, reasons []int) {
	if len(reasons) > 0 {
		utils.ErrorWithData(ctx, c, ret, map[string]any{"reasons": reasonsOf(ctx, reasons)})
		return
	}
	utils.Error(ctx, c, ret)
}

// Check GET /api/v1/instance-transfers/check?service_instance_id=
func Check(ctx context.Context, c *app.RequestContext) {
	siID, _ := strconv.ParseInt(c.Query("service_instance_id"), 10, 64)
	res, ret := transfer_service.Check(ctx, actorOf(ctx, c), siID)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"transferable": res.Transferable,
		"reasons":      reasonsOf(ctx, res.Reasons),
		"may_restart":  res.MayRestart,
	})
}

// Create POST /api/v1/instance-transfers
func Create(ctx context.Context, c *app.RequestContext) {
	var req transfer_service.CreateReq
	if !bind(c, &req) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	v, ret, reasons := transfer_service.Create(ctx, actorOf(ctx, c), req)
	if ret != code.Success {
		failWithReasons(ctx, c, ret, reasons)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

func listQuery(c *app.RequestContext) transfer_service.ListQuery {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	return transfer_service.ListQuery{Status: c.Query("status"), Page: page, Limit: limit}
}

// ListOutgoing GET /api/v1/instance-transfers/outgoing
func ListOutgoing(ctx context.Context, c *app.RequestContext) {
	list, total, ret := transfer_service.ListOutgoing(ctx, actorOf(ctx, c), listQuery(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// ListIncoming GET /api/v1/instance-transfers/incoming
func ListIncoming(ctx context.Context, c *app.RequestContext) {
	list, total, ret := transfer_service.ListIncoming(ctx, actorOf(ctx, c), listQuery(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// Get GET /api/v1/instance-transfers/:id
func Get(ctx context.Context, c *app.RequestContext) {
	v, ret := transfer_service.Get(ctx, actorOf(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

// Cancel POST /api/v1/instance-transfers/:id/cancel （发起方撤回）
func Cancel(ctx context.Context, c *app.RequestContext) {
	v, ret := transfer_service.Cancel(ctx, actorOf(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

// Accept POST /api/v1/instance-transfers/:id/accept （接收方接受）
func Accept(ctx context.Context, c *app.RequestContext) {
	v, ret, reasons := transfer_service.Accept(ctx, actorOf(ctx, c), idParam(c))
	if ret != code.Success {
		failWithReasons(ctx, c, ret, reasons)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

// Reject POST /api/v1/instance-transfers/:id/reject （接收方拒绝）
func Reject(ctx context.Context, c *app.RequestContext) {
	v, ret := transfer_service.Reject(ctx, actorOf(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

// ==================== 管理端 ====================

// AdminList GET /api/v1/admin/instance-transfers
func AdminList(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	tid, _ := strconv.ParseInt(c.Query("tenant_id"), 10, 64)
	sid, _ := strconv.ParseInt(c.Query("service_instance_id"), 10, 64)
	list, total := transfer_service.AdminList(ctx, transfer_service.AdminQuery{
		Status: c.Query("status"), TenantID: tid, InstanceID: sid, Keyword: c.Query("keyword"), Page: page, Limit: limit,
	})
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// AdminGet GET /api/v1/admin/instance-transfers/:id
func AdminGet(ctx context.Context, c *app.RequestContext) {
	v, ret := transfer_service.AdminGet(ctx, idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

// AdminCancel POST /api/v1/admin/instance-transfers/:id/cancel {reason}
func AdminCancel(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &b) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	v, ret := transfer_service.AdminCancel(ctx, adminActorOf(c), idParam(c), b.Reason)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, v)
}

// AdminGetSettings GET /api/v1/admin/instance-transfers/settings
func AdminGetSettings(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, transfer_service.GetSettings(ctx))
}

// AdminSaveSettings PUT /api/v1/admin/instance-transfers/settings {enabled}
func AdminSaveSettings(ctx context.Context, c *app.RequestContext) {
	var s transfer_service.Settings
	if !bind(c, &s) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := transfer_service.SaveSettings(ctx, s); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	// 开关也在站点信息里（features.instance_transfer），控制台从 bootstrap 读，这里让缓存立即失效
	sitecms.InvalidateBootstrap()
	utils.Ok(ctx, c, code.Success, transfer_service.GetSettings(ctx))
}
