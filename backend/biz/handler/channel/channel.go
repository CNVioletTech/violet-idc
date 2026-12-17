// Package channel 渠道码（后台管理 + 平台级只读开放接口）与平台级只读 API Key 的后台管理。
//
// 开放接口的鉴权、错误格式见 middleware.PlatformKeyAuth；统计口径见 channel_service/stats.go；
// 对接文档见 docs/open-api.md「平台级只读接口」一节。
package channel

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/channel_service"
	"Printf/backend_template/biz/service/platformkey_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func idParam(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

func intQuery(c *app.RequestContext, key string, def int) int {
	if v, err := strconv.Atoi(string(c.Query(key))); err == nil {
		return v
	}
	return def
}

// ==================== 后台：渠道码 ====================

// AdminList GET /api/v1/admin/channel-codes
func AdminList(ctx context.Context, c *app.RequestContext) {
	list, err := channel_service.ListWithTotals(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel admin list: %v", err)
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, map[string]any{"list": list})
}

// AdminCreate POST /api/v1/admin/channel-codes
func AdminCreate(ctx context.Context, c *app.RequestContext) {
	var in channel_service.SaveInput
	if err := sonic.Unmarshal(c.Request.Body(), &in); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	id, ret := channel_service.Create(ctx, in, utils.CurrentAdminID(c))
	if ret != code.ChannelSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, map[string]any{"id": id})
}

// AdminUpdate PUT /api/v1/admin/channel-codes/:id
func AdminUpdate(ctx context.Context, c *app.RequestContext) {
	var in channel_service.SaveInput
	if err := sonic.Unmarshal(c.Request.Body(), &in); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if ret := channel_service.Update(ctx, idParam(c), in); ret != code.ChannelSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, nil)
}

// AdminDelete DELETE /api/v1/admin/channel-codes/:id
func AdminDelete(ctx context.Context, c *app.RequestContext) {
	if ret := channel_service.Delete(ctx, idParam(c)); ret != code.ChannelSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, nil)
}

// AdminStats GET /api/v1/admin/channel-codes/:id/stats?from=&to=
func AdminStats(ctx context.Context, c *app.RequestContext) {
	ch, err := channel_service.FindByID(ctx, idParam(c))
	if err != nil || ch == nil {
		utils.Error(ctx, c, code.ChannelCodeNotFound)
		return
	}
	from, to, ok := channel_service.ParseRange(string(c.Query("from")), string(c.Query("to")), time.Now())
	if !ok {
		utils.Error(ctx, c, code.ChannelDateRangeInvalid)
		return
	}
	st, err := channel_service.ComputeStats(ctx, ch, from, to)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel admin stats: %v", err)
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, st)
}

// AdminBindings GET /api/v1/admin/channel-codes/:id/bindings?page=&limit=
func AdminBindings(ctx context.Context, c *app.RequestContext) {
	list, total, err := channel_service.ListBindings(ctx, idParam(c), intQuery(c, "page", 1), intQuery(c, "limit", 20))
	if err != nil {
		hlog.CtxErrorf(ctx, "channel admin bindings: %v", err)
		utils.ServerError(ctx, c)
		return
	}
	utils.SuccessPage(ctx, c, code.ChannelSuccess, total, list)
}

// ==================== 后台：平台级只读 API Key ====================

// AdminListKeys GET /api/v1/admin/platform-api-keys
func AdminListKeys(ctx context.Context, c *app.RequestContext) {
	list, err := platformkey_service.List(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "platform keys list: %v", err)
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, map[string]any{
		"list":               list,
		"scopes":             middleware.PlatformScopes,
		"default_rate_limit": 60,
		"max_rate_limit":     platformkey_service.MaxRateLimit,
	})
}

// AdminCreateKey POST /api/v1/admin/platform-api-keys —— secret 只在这次响应里出现
func AdminCreateKey(ctx context.Context, c *app.RequestContext) {
	var in platformkey_service.Input
	if err := sonic.Unmarshal(c.Request.Body(), &in); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	out, ret := platformkey_service.Create(ctx, in, utils.CurrentAdminID(c))
	if ret != code.ChannelSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, out)
}

// AdminUpdateKey PUT /api/v1/admin/platform-api-keys/:id
func AdminUpdateKey(ctx context.Context, c *app.RequestContext) {
	var in platformkey_service.Input
	if err := sonic.Unmarshal(c.Request.Body(), &in); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if ret := platformkey_service.Update(ctx, idParam(c), in); ret != code.ChannelSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, nil)
}

// AdminRevokeKey POST /api/v1/admin/platform-api-keys/:id/revoke
func AdminRevokeKey(ctx context.Context, c *app.RequestContext) {
	if ret := platformkey_service.Revoke(ctx, idParam(c)); ret != code.ChannelSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.ChannelSuccess, nil)
}

// AdminKeyLogs GET /api/v1/admin/platform-api-keys/:id/logs?page=&limit=
func AdminKeyLogs(ctx context.Context, c *app.RequestContext) {
	list, total, err := platformkey_service.Logs(ctx, idParam(c), intQuery(c, "page", 1), intQuery(c, "limit", 20))
	if err != nil {
		hlog.CtxErrorf(ctx, "platform key logs: %v", err)
		utils.ServerError(ctx, c)
		return
	}
	utils.SuccessPage(ctx, c, code.ChannelSuccess, total, list)
}

// ==================== 平台级只读开放接口 ====================

// openCode 开放接口里的一条渠道码：不带备注（备注是运营写给自己看的）。
type openCode struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	Status           int16  `json:"status"`
	CouponTemplateID int64  `json:"coupon_template_id"`
	CreatedAt        string `json:"created_at"`
}

func openOK(c *app.RequestContext, data any) {
	c.JSON(200, map[string]any{"code": 0, "success": true, "message": "ok", "data": data})
}

// OpenListCodes GET /api/open/v1/channel-codes（scope: channel:read）
func OpenListCodes(ctx context.Context, c *app.RequestContext) {
	list, err := channel_service.List(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "open channel list: %v", err)
		middleware.PlatformError(c, 500, "internal_error", "internal error")
		return
	}
	out := make([]openCode, 0, len(list))
	for _, r := range list {
		out = append(out, openCode{Code: r.Code, Name: r.Name, Status: r.Status,
			CouponTemplateID: r.CouponTemplateID, CreatedAt: r.CreatedAt})
	}
	openOK(c, map[string]any{"list": out})
}

// OpenStats GET /api/open/v1/channel-codes/:code/stats?from=&to=（scope: stats:read）
func OpenStats(ctx context.Context, c *app.RequestContext) {
	ch, err := channel_service.Find(ctx, c.Param("code"))
	if err != nil {
		hlog.CtxErrorf(ctx, "open channel stats find: %v", err)
		middleware.PlatformError(c, 500, "internal_error", "internal error")
		return
	}
	if ch == nil {
		middleware.PlatformError(c, 404, "channel_code_not_found", "channel code not found")
		return
	}
	from, to, ok := channel_service.ParseRange(string(c.Query("from")), string(c.Query("to")), time.Now())
	if !ok {
		middleware.PlatformError(c, 400, "invalid_date_range",
			"from/to must be YYYY-MM-DD, from <= to, at most 90 days inclusive")
		return
	}
	st, err := channel_service.ComputeStats(ctx, ch, from, to)
	if err != nil {
		hlog.CtxErrorf(ctx, "open channel stats: %v", err)
		middleware.PlatformError(c, 500, "internal_error", "internal error")
		return
	}
	openOK(c, st)
}
