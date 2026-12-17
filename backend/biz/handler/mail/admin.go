package mail

import (
	"context"

	"Printf/backend_template/biz/service/mail_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 管理端（AdminJWTAuth，权限点按路径推导） ====================

// AdminProviders GET /api/v1/admin/mail/providers
func AdminProviders(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"list": mail_service.AdminListProviders(ctx)})
}

// AdminGetSettings GET /api/v1/admin/mail/settings
func AdminGetSettings(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, mail_service.LoadSettings(ctx))
}

// AdminSaveSettings PUT /api/v1/admin/mail/settings（传要改的字段即可）
func AdminSaveSettings(ctx context.Context, c *app.RequestContext) {
	s := mail_service.LoadSettings(ctx)
	if !bind(ctx, c, &s) {
		return
	}
	if e := mail_service.SaveSettings(ctx, s, utils.CurrentAdminID(c)); e != nil {
		replyErr(ctx, c, e)
		return
	}
	utils.Ok(ctx, c, code.Success, mail_service.LoadSettings(ctx))
}

// AdminEditions GET /api/v1/admin/mail/editions?provider=&enabled=
func AdminEditions(ctx context.Context, c *app.RequestContext) {
	list := mail_service.AdminListEditions(ctx, q(c, "provider"), qBool(c, "enabled"))
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// AdminSyncEditions POST /api/v1/admin/mail/editions/sync {"provider":"mail_mock","enable_new":false}
func AdminSyncEditions(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Provider  string `json:"provider"`
		EnableNew bool   `json:"enable_new"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.SyncEditions(ctx, req.Provider, req.EnableNew)
	reply(ctx, c, v, e)
}

// AdminUpdateEdition PUT /api/v1/admin/mail/editions/:id
func AdminUpdateEdition(ctx context.Context, c *app.RequestContext) {
	var p mail_service.EditionPatch
	if !bind(ctx, c, &p) {
		return
	}
	reply(ctx, c, nil, mail_service.UpdateEdition(ctx, idParam(c, "id"), p))
}

// AdminBatchEnableEditions POST /api/v1/admin/mail/editions/batch-enable {"ids":[1,2],"enabled":true}
func AdminBatchEnableEditions(ctx context.Context, c *app.RequestContext) {
	var req struct {
		IDs     []int64 `json:"ids"`
		Enabled bool    `json:"enabled"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	n, e := mail_service.BatchSetEditionEnabled(ctx, req.IDs, req.Enabled)
	reply(ctx, c, map[string]any{"updated": n}, e)
}

// AdminDeleteEdition DELETE /api/v1/admin/mail/editions/:id
func AdminDeleteEdition(ctx context.Context, c *app.RequestContext) {
	reply(ctx, c, nil, mail_service.DeleteEdition(ctx, idParam(c, "id")))
}

// AdminMailboxes GET /api/v1/admin/mail/mailboxes
func AdminMailboxes(ctx context.Context, c *app.RequestContext) {
	list, n := mail_service.ListMailboxes(ctx, mail_service.MailboxFilter{TenantID: qInt64(c, "tenant_id"), Admin: true,
		Keyword: q(c, "keyword"), Status: q(c, "status"), Provider: q(c, "provider"), ExpiringDays: qInt(c, "expiring_days"),
		AutoRenew: qBool(c, "auto_renew"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// AdminGetMailbox GET /api/v1/admin/mail/mailboxes/:id
func AdminGetMailbox(ctx context.Context, c *app.RequestContext) {
	v, e := mail_service.GetMailbox(ctx, 0, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// AdminSyncMailbox POST /api/v1/admin/mail/mailboxes/:id/sync
func AdminSyncMailbox(ctx context.Context, c *app.RequestContext) {
	v, e := mail_service.SyncMailbox(ctx, 0, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// AdminOrders GET /api/v1/admin/mail/orders
func AdminOrders(ctx context.Context, c *app.RequestContext) {
	list, n := mail_service.ListOrderItems(ctx, mail_service.ItemFilter{TenantID: qInt64(c, "tenant_id"), OrderID: qInt64(c, "order_id"),
		MailboxID: qInt64(c, "mailbox_id"), Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"),
		Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// AdminGetOrder GET /api/v1/admin/mail/orders/:order_id
func AdminGetOrder(ctx context.Context, c *app.RequestContext) {
	v, e := mail_service.GetOrder(ctx, 0, idParam(c, "order_id"))
	reply(ctx, c, v, e)
}

// AdminTasks GET /api/v1/admin/mail/tasks?status=suspended
func AdminTasks(ctx context.Context, c *app.RequestContext) {
	list, n := mail_service.ListTasks(ctx, mail_service.TaskFilter{TenantID: qInt64(c, "tenant_id"), MailboxID: qInt64(c, "mailbox_id"),
		Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// AdminRetryTask POST /api/v1/admin/mail/tasks/:id/retry
func AdminRetryTask(ctx context.Context, c *app.RequestContext) {
	reply(ctx, c, nil, mail_service.RetryTask(ctx, idParam(c, "id"), utils.CurrentAdminID(c)))
}

// AdminCancelTask POST /api/v1/admin/mail/tasks/:id/cancel {"reason":"上游确认未开通"}
func AdminCancelTask(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Reason string `json:"reason"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	reply(ctx, c, nil, mail_service.CancelTask(ctx, idParam(c, "id"), utils.CurrentAdminID(c), req.Reason))
}
