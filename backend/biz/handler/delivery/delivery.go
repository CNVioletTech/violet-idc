// Package delivery 交付模块的管理端接口（接入点测试 / 影响面 / 上游位置候选、地域与可用区、
// 镜像、开通任务）和选购页的可用区接口。手写路由，见 internal/app/delivery_module.go。
//
// 薄层：取参数 → delivery_service → 统一响应。接口说明见 docs/delivery-frontend-api.md。
package delivery

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/delivery_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func idParam(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

func qInt64(c *app.RequestContext, k string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(c.Query(k)), 10, 64)
	return v
}

func qInt(c *app.RequestContext, k string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(c.Query(k)))
	return v
}

func qBool(c *app.RequestContext, k string) *bool {
	switch strings.ToLower(strings.TrimSpace(c.Query(k))) {
	case "1", "true":
		b := true
		return &b
	case "0", "false":
		b := false
		return &b
	}
	return nil
}

// bind 解析 JSON 请求体；空体当成 {}。
func bind(ctx context.Context, c *app.RequestContext, v any) bool {
	body := c.Request.Body()
	if len(strings.TrimSpace(string(body))) == 0 {
		return true
	}
	if err := sonic.Unmarshal(body, v); err != nil {
		utils.BadRequest(ctx, c, err)
		return false
	}
	return true
}

func respond(ctx context.Context, c *app.RequestContext, f *delivery_service.Fail, data any) {
	if f != nil {
		if f.Detail != "" {
			utils.ErrorDetail(ctx, c, f.Code, f.Detail)
		} else {
			utils.Error(ctx, c, f.Code)
		}
		return
	}
	utils.Ok(ctx, c, code.Success, data)
}

// ==================== 接入点 ====================

// TestEndpoint POST /api/v1/admin/provisioner-endpoints/:id/test
func TestEndpoint(ctx context.Context, c *app.RequestContext) {
	r, f := delivery_service.TestEndpoint(ctx, idParam(c))
	respond(ctx, c, f, r)
}

// TestAllEndpoints POST /api/v1/admin/provisioner-endpoints/test-all
func TestAllEndpoints(ctx context.Context, c *app.RequestContext) {
	list, f := delivery_service.TestAllEndpoints(ctx)
	respond(ctx, c, f, map[string]any{"list": list})
}

// TestEndpointConfig POST /api/v1/admin/provisioner-endpoints/test  body {plugin_name, config, endpoint_id?}
func TestEndpointConfig(ctx context.Context, c *app.RequestContext) {
	var b struct {
		PluginName string            `json:"plugin_name"`
		Config     map[string]string `json:"config"`
		EndpointID int64             `json:"endpoint_id"`
	}
	if !bind(ctx, c, &b) {
		return
	}
	r, f := delivery_service.TestConfig(ctx, b.PluginName, b.Config, b.EndpointID)
	respond(ctx, c, f, r)
}

// EndpointImpact GET /api/v1/admin/provisioner-endpoints/:id/impact
func EndpointImpact(ctx context.Context, c *app.RequestContext) {
	r, f := delivery_service.EndpointImpact(ctx, idParam(c))
	respond(ctx, c, f, r)
}

// UpstreamLocations GET /api/v1/admin/provisioner-endpoints/:id/upstream-locations?key=node&region=1
// 除 key 以外的查询参数都当作已选的上级位置（只取该键 depends_on 里声明的）。
func UpstreamLocations(ctx context.Context, c *app.RequestContext) {
	params := map[string]string{}
	c.QueryArgs().VisitAll(func(k, v []byte) {
		if key := string(k); key != "key" {
			params[key] = string(v)
		}
	})
	r, f := delivery_service.UpstreamLocations(ctx, idParam(c), strings.TrimSpace(c.Query("key")), params)
	respond(ctx, c, f, r)
}

// ==================== 地域与可用区 ====================

// ListRegions GET /api/v1/admin/regions
func ListRegions(ctx context.Context, c *app.RequestContext) {
	list, g, f := delivery_service.ListRegions(ctx)
	respond(ctx, c, f, map[string]any{"list": list, "global": g})
}

// CreateRegion POST /api/v1/admin/regions
func CreateRegion(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.RegionInput
	if !bind(ctx, c, &in) {
		return
	}
	id, f := delivery_service.CreateRegion(ctx, in)
	respond(ctx, c, f, map[string]any{"id": id})
}

// UpdateRegion PUT /api/v1/admin/regions/:id
func UpdateRegion(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.RegionInput
	if !bind(ctx, c, &in) {
		return
	}
	respond(ctx, c, delivery_service.UpdateRegion(ctx, idParam(c), in), nil)
}

// DeleteRegion DELETE /api/v1/admin/regions/:id
func DeleteRegion(ctx context.Context, c *app.RequestContext) {
	respond(ctx, c, delivery_service.DeleteRegion(ctx, idParam(c)), nil)
}

// ListZones GET /api/v1/admin/zones?region_id=&endpoint_id=&storefront_status=&keyword=
func ListZones(ctx context.Context, c *app.RequestContext) {
	list, g, f := delivery_service.ListZones(ctx, delivery_service.ZoneFilter{
		RegionID: qInt64(c, "region_id"), EndpointID: qInt64(c, "endpoint_id"),
		StorefrontStatus: strings.TrimSpace(c.Query("storefront_status")), Keyword: c.Query("keyword"),
	})
	respond(ctx, c, f, map[string]any{"list": list, "count": len(list), "global": g})
}

// GetZone GET /api/v1/admin/zones/:id
func GetZone(ctx context.Context, c *app.RequestContext) {
	z, g, f := delivery_service.GetZone(ctx, idParam(c))
	respond(ctx, c, f, map[string]any{"zone": z, "global": g})
}

// CreateZone POST /api/v1/admin/zones
func CreateZone(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.ZoneInput
	if !bind(ctx, c, &in) {
		return
	}
	id, f := delivery_service.CreateZone(ctx, in)
	respond(ctx, c, f, map[string]any{"id": id})
}

// UpdateZone PUT /api/v1/admin/zones/:id
func UpdateZone(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.ZoneInput
	if !bind(ctx, c, &in) {
		return
	}
	respond(ctx, c, delivery_service.UpdateZone(ctx, idParam(c), in), nil)
}

// DeleteZone DELETE /api/v1/admin/zones/:id
func DeleteZone(ctx context.Context, c *app.RequestContext) {
	respond(ctx, c, delivery_service.DeleteZone(ctx, idParam(c)), nil)
}

// StorefrontZones GET /api/v1/zones?region_id=&product_id=  选购页：可选的可用区及各自的要求（访客可调）。
// 带 product_id 时实名要求叠加这个商品的「实名要求」（商业版）；不带与原来一样。
func StorefrontZones(ctx context.Context, c *app.RequestContext) {
	tid := middleware.TenantIDFromRequest(c)
	status, loggedIn := delivery_service.TenantRealNameStatus(ctx, tid)
	list, f := delivery_service.StorefrontZonesFor(ctx, qInt64(c, "region_id"), qInt64(c, "product_id"), status, loggedIn)
	respond(ctx, c, f, map[string]any{"list": list})
}

// ==================== 镜像 ====================

// ListImages GET /api/v1/admin/os-images
func ListImages(ctx context.Context, c *app.RequestContext) {
	list, total, f := delivery_service.ListImages(ctx, delivery_service.ImageFilter{
		EndpointID: qInt64(c, "endpoint_id"), CategoryID: qInt64(c, "category_id"), ZoneID: qInt64(c, "zone_id"),
		Visible: qBool(c, "visible"), OsType: strings.TrimSpace(c.Query("os_type")), Keyword: c.Query("keyword"),
		Page: qInt(c, "page"), Limit: qInt(c, "limit"),
	})
	if f != nil {
		respond(ctx, c, f, nil)
		return
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// PreviewUpstreamImages GET /api/v1/admin/os-images/upstream?endpoint_id=
func PreviewUpstreamImages(ctx context.Context, c *app.RequestContext) {
	list, f := delivery_service.PreviewUpstreamImages(ctx, qInt64(c, "endpoint_id"))
	respond(ctx, c, f, map[string]any{"list": list})
}

// ImportImages POST /api/v1/admin/os-images/import  body {endpoint_id, system_disk_gb}
func ImportImages(ctx context.Context, c *app.RequestContext) {
	var b struct {
		EndpointID   int64 `json:"endpoint_id"`
		SystemDiskGB int   `json:"system_disk_gb"`
	}
	if !bind(ctx, c, &b) {
		return
	}
	r, f := delivery_service.ImportImages(ctx, b.EndpointID, b.SystemDiskGB)
	respond(ctx, c, f, r)
}

// UpdateImage PUT /api/v1/admin/os-images/:id
func UpdateImage(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.ImageInput
	if !bind(ctx, c, &in) {
		return
	}
	id := idParam(c)
	if f := delivery_service.UpdateImage(ctx, id, in); f != nil {
		respond(ctx, c, f, nil)
		return
	}
	it, f := delivery_service.GetImage(ctx, id)
	respond(ctx, c, f, it)
}

type visibleBody struct {
	Visible *bool `json:"visible"`
}

// SetImageVisible PUT /api/v1/admin/os-images/:id/visibility  body {visible}
func SetImageVisible(ctx context.Context, c *app.RequestContext) {
	var b visibleBody
	if !bind(ctx, c, &b) {
		return
	}
	if b.Visible == nil {
		utils.Error(ctx, c, code.DeliveryInvalidRequest)
		return
	}
	respond(ctx, c, delivery_service.SetImageVisible(ctx, idParam(c), *b.Visible), nil)
}

// ListCategories GET /api/v1/admin/os-image-categories
func ListCategories(ctx context.Context, c *app.RequestContext) {
	list, f := delivery_service.ListCategories(ctx)
	respond(ctx, c, f, map[string]any{"list": list})
}

// CreateCategory POST /api/v1/admin/os-image-categories
func CreateCategory(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.CategoryInput
	if !bind(ctx, c, &in) {
		return
	}
	id, f := delivery_service.CreateCategory(ctx, in)
	respond(ctx, c, f, map[string]any{"id": id})
}

// UpdateCategory PUT /api/v1/admin/os-image-categories/:id
func UpdateCategory(ctx context.Context, c *app.RequestContext) {
	var in delivery_service.CategoryInput
	if !bind(ctx, c, &in) {
		return
	}
	respond(ctx, c, delivery_service.UpdateCategory(ctx, idParam(c), in), nil)
}

// SetCategoryVisible PUT /api/v1/admin/os-image-categories/:id/visibility  body {visible}
func SetCategoryVisible(ctx context.Context, c *app.RequestContext) {
	var b visibleBody
	if !bind(ctx, c, &b) {
		return
	}
	if b.Visible == nil {
		utils.Error(ctx, c, code.DeliveryInvalidRequest)
		return
	}
	respond(ctx, c, delivery_service.UpdateCategory(ctx, idParam(c), delivery_service.CategoryInput{Visible: b.Visible}), nil)
}

// ==================== 开通任务 ====================

// ListTasks GET /api/v1/admin/provision-tasks?stage=&verb=&trigger=&service_instance_id=&tenant_id=&order_id=
// &skipped_with_channel=1&channel_unavailable=1&page=&limit=
func ListTasks(ctx context.Context, c *app.RequestContext) {
	skipped := qBool(c, "skipped_with_channel")
	unavailable := qBool(c, "channel_unavailable")
	filter := delivery_service.TaskFilter{
		Stage: strings.TrimSpace(c.Query("stage")), Verb: strings.TrimSpace(c.Query("verb")),
		Trigger:           strings.TrimSpace(c.Query("trigger")),
		ServiceInstanceID: qInt64(c, "service_instance_id"), TenantID: qInt64(c, "tenant_id"),
		OrderID: qInt64(c, "order_id"), SkippedWithChannel: skipped != nil && *skipped,
		ChannelUnavailable: unavailable != nil && *unavailable,
		Page:               qInt(c, "page"), Limit: qInt(c, "limit"),
	}
	list, total, stats, f := delivery_service.ListTasks(ctx, filter)
	var manual map[string]int64
	if f == nil {
		manual = delivery_service.ManualByVerb(ctx, filter)
	}
	respond(ctx, c, f, map[string]any{"list": list, "count": total, "stats": stats, "manual_by_verb": manual})
}

// GetTask GET /api/v1/admin/provision-tasks/:id
func GetTask(ctx context.Context, c *app.RequestContext) {
	d, f := delivery_service.GetTask(ctx, idParam(c))
	respond(ctx, c, f, d)
}

// RetryTask POST /api/v1/admin/provision-tasks/:id/retry
func RetryTask(ctx context.Context, c *app.RequestContext) {
	d, f := delivery_service.RetryTask(ctx, idParam(c), utils.CurrentAdminID(c))
	respond(ctx, c, f, d)
}

// NoteTask PUT /api/v1/admin/provision-tasks/:id/note  body {note}
func NoteTask(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Note string `json:"note"`
	}
	if !bind(ctx, c, &b) {
		return
	}
	d, f := delivery_service.NoteTask(ctx, idParam(c), utils.CurrentAdminID(c), b.Note)
	respond(ctx, c, f, d)
}

// CloseTask POST /api/v1/admin/provision-tasks/:id/close  body {reason}
func CloseTask(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Reason string `json:"reason"`
	}
	if !bind(ctx, c, &b) {
		return
	}
	d, f := delivery_service.CloseTask(ctx, idParam(c), utils.CurrentAdminID(c), b.Reason)
	respond(ctx, c, f, d)
}
