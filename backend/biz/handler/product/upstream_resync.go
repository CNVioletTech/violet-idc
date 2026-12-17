package product

// 渠道插件升级后「需要重新同步上游」的商品：后台商品列表顶上那条提示 + 一键同步。
// 手写路由，见 internal/app/common_routes.go。

import (
	"context"

	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPendingUpstreamResync GET /api/v1/admin/products/upstream-resync
//
// 回 {products, custom_products, instances, orders}：跟随上游的待同步商品（可一键同步）、
// 自定价的待同步商品（逐个点「同步上游规格」）、规格快照还是旧取值的实例与待支付订单（人工处理）。
func ListPendingUpstreamResync(ctx context.Context, c *app.RequestContext) {
	rep, err := product_service.ListPendingUpstreamResync(ctx)
	if err != nil {
		failWith(c, pkgcode.ProductInvalidResource, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, rep)
}

// RunPendingUpstreamResync POST /api/v1/admin/products/upstream-resync  {"ids": [...]}
//
// 对待同步的跟随上游商品逐个走「同步上游」（直接写入）；ids 为空 = 全部。逐个回结果。
func RunPendingUpstreamResync(ctx context.Context, c *app.RequestContext) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	_ = c.BindJSON(&body)
	results, err := product_service.RunPendingUpstreamResync(ctx, body.IDs)
	if err != nil {
		failWith(c, pkgcode.ProductUpdateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, map[string]any{"results": results})
}
