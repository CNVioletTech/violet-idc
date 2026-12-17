// Package accesskey 客户访问密钥（商业版）的 HTTP 薄层。
// 路由见 internal/app/commercial_modules.go，业务在 biz/service/accesskey_service。
package accesskey

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func actorOf(ctx context.Context, c *app.RequestContext) accesskey_service.Actor {
	uid, _ := middleware.GetUserIDFromClaims(ctx, c)
	name, _ := middleware.GetUsernameFromClaims(ctx, c)
	return accesskey_service.Actor{
		TenantID: middleware.TenantIDFromRequest(c),
		UserID:   uid,
		Role:     middleware.TenantRoleFromRequest(c),
		Name:     name,
		IP:       c.ClientIP(),
	}
}

func adminActorOf(ctx context.Context, c *app.RequestContext) accesskey_service.AdminActor {
	a := accesskey_service.AdminActor{IP: c.ClientIP()}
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

func pageArgs(c *app.RequestContext) (int, int) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	return page, limit
}

// List GET /api/v1/access-keys
func List(ctx context.Context, c *app.RequestContext) {
	list, meta, ret := accesskey_service.List(ctx, actorOf(ctx, c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "meta": meta})
}

// Create POST /api/v1/access-keys
func Create(ctx context.Context, c *app.RequestContext) {
	var req accesskey_service.CreateReq
	if !bind(c, &req) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	out, ret := accesskey_service.Create(ctx, actorOf(ctx, c), req)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, out)
}

// Update PUT /api/v1/access-keys/:id
func Update(ctx context.Context, c *app.RequestContext) {
	var req accesskey_service.UpdateReq
	if !bind(c, &req) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	out, ret := accesskey_service.Update(ctx, actorOf(ctx, c), idParam(c), req)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, out)
}

// Enable POST /api/v1/access-keys/:id/enable
func Enable(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, true) }

// Disable POST /api/v1/access-keys/:id/disable
func Disable(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, false) }

func setEnabled(ctx context.Context, c *app.RequestContext, enable bool) {
	out, ret := accesskey_service.SetEnabled(ctx, actorOf(ctx, c), idParam(c), enable)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, out)
}

// ResetSecret POST /api/v1/access-keys/:id/reset-secret
func ResetSecret(ctx context.Context, c *app.RequestContext) {
	out, ret := accesskey_service.ResetSecret(ctx, actorOf(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, out)
}

// Delete DELETE /api/v1/access-keys/:id
func Delete(ctx context.Context, c *app.RequestContext) {
	if ret := accesskey_service.Delete(ctx, actorOf(ctx, c), idParam(c)); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Logs GET /api/v1/access-keys/logs
func Logs(ctx context.Context, c *app.RequestContext) {
	page, limit := pageArgs(c)
	list, total, ret := accesskey_service.Logs(ctx, actorOf(ctx, c), page, limit)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	if list == nil {
		list = []entity.TenantAuditLog{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// ==================== 管理端 ====================

// AdminList GET /api/v1/admin/access-keys
func AdminList(ctx context.Context, c *app.RequestContext) {
	page, limit := pageArgs(c)
	tid, _ := strconv.ParseInt(c.Query("tenant_id"), 10, 64)
	st, _ := strconv.Atoi(c.Query("status"))
	list, total := accesskey_service.AdminList(ctx, accesskey_service.AdminQuery{
		TenantID: tid, Keyword: c.Query("keyword"), Status: int16(st), Source: c.Query("source"), Page: page, Limit: limit,
	})
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// AdminEnable POST /api/v1/admin/access-keys/:id/enable
func AdminEnable(ctx context.Context, c *app.RequestContext) { adminSetEnabled(ctx, c, true) }

// AdminDisable POST /api/v1/admin/access-keys/:id/disable
func AdminDisable(ctx context.Context, c *app.RequestContext) { adminSetEnabled(ctx, c, false) }

func adminSetEnabled(ctx context.Context, c *app.RequestContext, enable bool) {
	out, ret := accesskey_service.AdminSetEnabled(ctx, adminActorOf(ctx, c), idParam(c), enable)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, out)
}

// AdminLogs GET /api/v1/admin/access-keys/logs?tenant_id=&key_id=
func AdminLogs(ctx context.Context, c *app.RequestContext) {
	page, limit := pageArgs(c)
	tid, _ := strconv.ParseInt(c.Query("tenant_id"), 10, 64)
	kid, _ := strconv.ParseInt(c.Query("key_id"), 10, 64)
	list, total := accesskey_service.AdminLogs(ctx, tid, kid, page, limit)
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// AdminGetSettings GET /api/v1/admin/access-keys/settings
func AdminGetSettings(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, accesskey_service.GetSettings(ctx))
}

// AdminSaveSettings PUT /api/v1/admin/access-keys/settings
func AdminSaveSettings(ctx context.Context, c *app.RequestContext) {
	var s accesskey_service.Settings
	if !bind(c, &s) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := accesskey_service.SaveSettings(ctx, s); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, accesskey_service.GetSettings(ctx))
}

// OpenAPIActor 开放 API 资源操作的操作人显示名：「访问密钥 ck_xxx」（代理商密钥是 ak_xxx）。
// 挂在 vmops.ActionLog 之前，实例操作记录里就能看出是哪把密钥干的。
func OpenAPIActor() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if v, ok := c.Get(middleware.CtxKeyApiKeyCode); ok {
			if s, _ := v.(string); s != "" {
				c.Set("username", "访问密钥 "+s)
			}
		}
		c.Next(ctx)
	}
}
