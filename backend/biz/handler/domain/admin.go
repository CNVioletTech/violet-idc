package domain

import (
	"context"

	"Printf/backend_template/biz/service/domain_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 管理端（AdminJWTAuth，权限点按路径推导） ====================

// AdminRegistrars GET /api/v1/admin/domain/registrars
func AdminRegistrars(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"list": domain_service.AdminListRegistrars(ctx)})
}

// AdminConsent GET /api/v1/admin/domain/registrars/:name/consent
func AdminConsent(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.ConsentStatus(ctx, c.Param("name"))
	reply(ctx, c, v, e)
}

// AdminConfirmConsent POST /api/v1/admin/domain/registrars/:name/consent
func AdminConfirmConsent(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.ConfirmConsent(ctx, c.Param("name"), utils.CurrentAdminID(c))
	reply(ctx, c, v, e)
}

// AdminGetSettings GET /api/v1/admin/domain/settings
func AdminGetSettings(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, domain_service.LoadSettings(ctx))
}

// AdminSaveSettings PUT /api/v1/admin/domain/settings
func AdminSaveSettings(ctx context.Context, c *app.RequestContext) {
	s := domain_service.LoadSettings(ctx)
	if !bind(ctx, c, &s) {
		return
	}
	if e := domain_service.SaveSettings(ctx, s, utils.CurrentAdminID(c)); e != nil {
		replyErr(ctx, c, e)
		return
	}
	utils.Ok(ctx, c, code.Success, domain_service.LoadSettings(ctx))
}

// AdminSuffixes GET /api/v1/admin/domain/suffixes?registrar=&keyword=&enabled=
func AdminSuffixes(ctx context.Context, c *app.RequestContext) {
	list := domain_service.AdminListSuffixes(ctx, q(c, "registrar"), q(c, "keyword"), qBool(c, "enabled"))
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// AdminCreateSuffix POST /api/v1/admin/domain/suffixes {"suffix":".com","registrar":"registrar_mock"}
func AdminCreateSuffix(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Suffix    string `json:"suffix"`
		Registrar string `json:"registrar"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	id, e := domain_service.CreateSuffix(ctx, req.Suffix, req.Registrar)
	reply(ctx, c, map[string]any{"id": id}, e)
}

// AdminUpdateSuffix PUT /api/v1/admin/domain/suffixes/:id
func AdminUpdateSuffix(ctx context.Context, c *app.RequestContext) {
	var p domain_service.SuffixPatch
	if !bind(ctx, c, &p) {
		return
	}
	w, e := domain_service.UpdateSuffix(ctx, idParam(c, "id"), p)
	reply(ctx, c, map[string]any{"warnings": w}, e)
}

// AdminDeleteSuffix DELETE /api/v1/admin/domain/suffixes/:id
func AdminDeleteSuffix(ctx context.Context, c *app.RequestContext) {
	reply(ctx, c, nil, domain_service.DeleteSuffix(ctx, idParam(c, "id")))
}

// AdminSyncSuffixes POST /api/v1/admin/domain/suffixes/sync {"registrar":"…","enable_new":false}
func AdminSyncSuffixes(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Registrar string `json:"registrar"`
		EnableNew bool   `json:"enable_new"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := domain_service.SyncPrices(ctx, req.Registrar, req.EnableNew)
	reply(ctx, c, v, e)
}

// AdminBatchEnableSuffixes POST /api/v1/admin/domain/suffixes/batch-enable {"ids":[1,2],"enabled":true}
func AdminBatchEnableSuffixes(ctx context.Context, c *app.RequestContext) {
	var req struct {
		IDs     []int64 `json:"ids"`
		Enabled bool    `json:"enabled"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	n, e := domain_service.BatchSetSuffixEnabled(ctx, req.IDs, req.Enabled)
	reply(ctx, c, map[string]any{"updated": n}, e)
}

// AdminDomains GET /api/v1/admin/domain/domains
func AdminDomains(ctx context.Context, c *app.RequestContext) {
	list, n := domain_service.ListDomains(ctx, domain_service.DomainFilter{TenantID: qInt64(c, "tenant_id"), Keyword: q(c, "keyword"),
		Status: q(c, "status"), ExpiringDays: qInt(c, "expiring_days"), AutoRenew: qBool(c, "auto_renew"),
		Registrar: q(c, "registrar"), Suffix: q(c, "suffix"), Page: qInt(c, "page"), Limit: qInt(c, "limit"), OrderBy: q(c, "order_by"),
		Admin: true})
	page(ctx, c, n, list)
}

// AdminGetDomain GET /api/v1/admin/domain/domains/:id
func AdminGetDomain(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.GetDomain(ctx, 0, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// AdminSyncDomain POST /api/v1/admin/domain/domains/:id/sync 手动同步一个域名的状态
func AdminSyncDomain(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.SyncDomain(ctx, 0, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// AdminOrders GET /api/v1/admin/domain/orders 域名订单行（含上游任务状态）
func AdminOrders(ctx context.Context, c *app.RequestContext) {
	list, n := domain_service.ListOrderItems(ctx, domain_service.ItemFilter{TenantID: qInt64(c, "tenant_id"), OrderID: qInt64(c, "order_id"),
		Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// AdminGetOrder GET /api/v1/admin/domain/orders/:order_id
func AdminGetOrder(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.GetOrder(ctx, 0, idParam(c, "order_id"))
	reply(ctx, c, v, e)
}

// AdminTasks GET /api/v1/admin/domain/tasks?status=suspended
func AdminTasks(ctx context.Context, c *app.RequestContext) {
	list, n := domain_service.ListTasks(ctx, domain_service.TaskFilter{TenantID: qInt64(c, "tenant_id"), DomainID: qInt64(c, "domain_id"),
		Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// AdminRetryTask POST /api/v1/admin/domain/tasks/:id/retry 挂起任务一键重试
func AdminRetryTask(ctx context.Context, c *app.RequestContext) {
	reply(ctx, c, nil, domain_service.RetryTask(ctx, idParam(c, "id"), utils.CurrentAdminID(c)))
}

// AdminCancelTask POST /api/v1/admin/domain/tasks/:id/cancel {"reason":"…"} 放弃挂起任务并退款
func AdminCancelTask(ctx context.Context, c *app.RequestContext) {
	var req struct {
		Reason string `json:"reason"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	reply(ctx, c, nil, domain_service.CancelTask(ctx, idParam(c, "id"), utils.CurrentAdminID(c), req.Reason))
}

// AdminContacts GET /api/v1/admin/domain/contacts?registrar=&status=pending
func AdminContacts(ctx context.Context, c *app.RequestContext) {
	list, n := domain_service.AdminListContacts(ctx, domain_service.AdminContactFilter{TenantID: qInt64(c, "tenant_id"),
		Keyword: q(c, "keyword"), Registrar: q(c, "registrar"), Status: q(c, "status"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// AdminGetContact GET /api/v1/admin/domain/contacts/:id
func AdminGetContact(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.GetContact(ctx, 0, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// AdminRefreshContact POST /api/v1/admin/domain/contacts/:id/refresh
func AdminRefreshContact(ctx context.Context, c *app.RequestContext) {
	v, e := domain_service.RefreshContact(ctx, 0, idParam(c, "id"))
	reply(ctx, c, v, e)
}
