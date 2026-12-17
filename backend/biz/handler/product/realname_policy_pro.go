package product

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// GetRealNamePolicy GET /api/v1/admin/products/:id/realname-policy
//
// 商品「实名要求」（商业版）。权限沿用「商品-详情」（middleware.adminAuthorityAliases）。
func GetRealNamePolicy(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	v, ret := product_service.GetRealNamePolicy(ctx, id)
	if ret != pkgcode.ProductSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, v)
}

// SaveRealNamePolicy PUT /api/v1/admin/products/:id/realname-policy  {realname_policy: inherit|on|off}
//
// 权限沿用「商品-更新」（middleware.adminAuthorityAliases）。
func SaveRealNamePolicy(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		RealnamePolicy string `json:"realname_policy"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	v, ret := product_service.SaveRealNamePolicy(ctx, id, b.RealnamePolicy, utils.CurrentAdminID(c))
	if ret != pkgcode.ProductSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, v)
}
