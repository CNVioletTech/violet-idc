package product

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// SyncUpstreamSpecs POST /api/v1/admin/products/:id/sync-upstream-specs
//
// 转售商品的规格只存在上游，不同步下来购买页就没有配置可选。
func SyncUpstreamSpecs(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, pkgcode.ProductNotFound)
		return
	}
	res, err := product_service.SyncUpstreamSpecs(ctx, id)
	if err != nil {
		// 失败原因（上游没配置项、渠道不支持、密钥不对…）要原样给运营看到，
		// 否则只能拿一个「同步失败」去猜
		c.JSON(200, utils.ApiResult{Code: pkgcode.ProductUpdateFailed, Message: err.Error()})
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, res)
}
