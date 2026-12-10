package product

// 商品管理 2.6.0.0（需求表 #13 #14 #15 #16，两版都有）的手写接口，路由在 internal/app/common_routes.go。
// 接口约定见 docs《前端对接说明》商品管理一节。

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// sourceFilterFromQuery 商品列表的上游来源筛选：provisioner / endpoint_id / import_batch。
// endpoint_id 不是数字当没传。
func sourceFilterFromQuery(c *app.RequestContext) repo.ProductSourceFilter {
	f := repo.ProductSourceFilter{
		Provisioner: strings.TrimSpace(string(c.Query("provisioner"))),
		ImportBatch: strings.TrimSpace(string(c.Query("import_batch"))),
	}
	if raw := strings.TrimSpace(string(c.Query("endpoint_id"))); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
			f.EndpointID = &n
		}
	}
	return f
}

// batchIDsBody 批量接口的请求体。
type batchIDsBody struct {
	IDs    []int64 `json:"ids"`
	Status int32   `json:"status"`
}

// BatchDeleteProducts POST /api/v1/admin/products/batch-delete  {"ids":[…]}
// 有在用实例的跳过，data.deleted / data.skipped 列出结果。
func BatchDeleteProducts(ctx context.Context, c *app.RequestContext) {
	var body batchIDsBody
	if err := c.BindJSON(&body); err != nil {
		utils.Error(ctx, c, pkgcode.ProductBatchInvalid)
		return
	}
	res, code := product_service.Get().BatchDeleteProducts(ctx, body.IDs)
	utils.Ok(ctx, c, code, res)
}

// BatchSetProductStatus POST /api/v1/admin/products/batch-status  {"ids":[…],"status":2}
func BatchSetProductStatus(ctx context.Context, c *app.RequestContext) {
	var body batchIDsBody
	if err := c.BindJSON(&body); err != nil {
		utils.Error(ctx, c, pkgcode.ProductBatchInvalid)
		return
	}
	res, code := product_service.Get().BatchSetProductStatus(ctx, body.IDs, body.Status)
	utils.Ok(ctx, c, code, res)
}

// ListDeletedProducts GET /api/v1/admin/products/deleted?page=&limit=&name=
func ListDeletedProducts(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.ParseInt(string(c.Query("page")), 10, 32)
	limit, _ := strconv.ParseInt(string(c.Query("limit")), 10, 32)
	res, code := product_service.Get().ListDeletedProducts(ctx, int32(page), int32(limit), string(c.Query("name")))
	utils.Ok(ctx, c, code, res)
}

// RestoreProduct POST /api/v1/admin/products/:id/restore
func RestoreProduct(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, pkgcode.ProductNotFound)
		return
	}
	res, code := product_service.Get().RestoreProduct(ctx, id)
	utils.Ok(ctx, c, code, res)
}

// ListUpstreamSources GET /api/v1/admin/products/upstream-sources
func ListUpstreamSources(ctx context.Context, c *app.RequestContext) {
	list, code := product_service.Get().ListUpstreamSources(ctx)
	if list == nil {
		list = []product_service.UpstreamSource{}
	}
	utils.Ok(ctx, c, code, map[string]any{"list": list})
}

// GetInstanceProduct GET /api/v1/service-instances/:id/product（用户端）
// 只给实例的主人；商品下架、已删除也给（升降配弹窗用）。
func GetInstanceProduct(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	res, code := product_service.Get().GetInstanceProduct(ctx, id, middleware.TenantIDFromRequest(c))
	if res == nil {
		utils.Error(ctx, c, code)
		return
	}
	utils.Ok(ctx, c, code, res)
}
