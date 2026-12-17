package product

// 从上游批量导入（需求表 #3）的管理端接口。手写路由（internal/app/pro_routes.go）。
// 预览、导入都是后台任务：提交后立刻回任务，前端轮询 GET jobs/:id。出错把原因原样给运营看。

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListUpstreamBatchEndpoints GET /api/v1/admin/products/upstream-batch/endpoints
func ListUpstreamBatchEndpoints(ctx context.Context, c *app.RequestContext) {
	list, err := product_service.ListBatchEndpoints(ctx)
	if err != nil {
		failWith(c, pkgcode.ProductInvalidResource, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, map[string]any{"list": list})
}

// GetUpstreamBatchCatalog GET /api/v1/admin/products/upstream-batch/catalog?endpoint_id=&plugin=&refresh=1
func GetUpstreamBatchCatalog(ctx context.Context, c *app.RequestContext) {
	endpointID, _ := strconv.ParseInt(strings.TrimSpace(string(c.Query("endpoint_id"))), 10, 64)
	refresh := string(c.Query("refresh"))
	cat, err := product_service.GetBatchCatalog(ctx, endpointID, strings.TrimSpace(string(c.Query("plugin"))), refresh == "1" || refresh == "true")
	if err != nil {
		failWith(c, pkgcode.ProductInvalidResource, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, cat)
}

// StartUpstreamBatchPreview POST /api/v1/admin/products/upstream-batch/preview  body 见 product_service.BatchImportReq
func StartUpstreamBatchPreview(ctx context.Context, c *app.RequestContext) {
	var req product_service.BatchImportReq
	if err := c.BindJSON(&req); err != nil {
		failWith(c, pkgcode.ProductInvalidResource, err)
		return
	}
	job, err := product_service.StartBatchPreview(ctx, &req, utils.CurrentAdminID(c))
	if err != nil {
		failWith(c, pkgcode.ProductInvalidResource, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, job)
}

// StartUpstreamBatchImport POST /api/v1/admin/products/upstream-batch/import  {"preview_id": "bp…"}
func StartUpstreamBatchImport(ctx context.Context, c *app.RequestContext) {
	var body struct {
		PreviewID string `json:"preview_id"`
	}
	if err := c.BindJSON(&body); err != nil {
		failWith(c, pkgcode.ProductCreateFailed, err)
		return
	}
	job, err := product_service.StartBatchImport(ctx, body.PreviewID, utils.CurrentAdminID(c))
	if err != nil {
		failWith(c, pkgcode.ProductCreateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, job)
}

// GetUpstreamBatchJob GET /api/v1/admin/products/upstream-batch/jobs/:id
func GetUpstreamBatchJob(ctx context.Context, c *app.RequestContext) {
	job, err := product_service.GetBatchJob(c.Param("id"))
	if err != nil {
		failWith(c, pkgcode.ProductNotFound, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, job)
}
