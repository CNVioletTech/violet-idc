package product_images

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListProductCustomerParams GET /v1/products/:id/customer-params
// 商品 → 资源类型(provisioner_type) → 插件 Manifest.CustomerParamSchema。
// 客户购买页按此渲染表单，填写值并入 specs 随订单进入 ProvisionRequest.Specs。
// 商品未绑定 provisioner 或插件没有客户参数时返回空列表（前端不显示该区块）。
func ListProductCustomerParams(ctx context.Context, c *app.RequestContext) {
	empty := map[string]any{"list": []plugin.ConfigField{}}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Ok(ctx, c, code.Success, empty)
		return
	}
	product := repo.NewProductRepo().FindByID(ctx, id)
	if product == nil || product.ResourceTypeId <= 0 {
		utils.Ok(ctx, c, code.Success, empty)
		return
	}
	rt := repo.NewCloudResourceTypeRepo().FindByID(ctx, product.ResourceTypeId)
	if rt == nil || rt.ProvisionerType == "" || rt.ProvisionerType == "manual" {
		utils.Ok(ctx, c, code.Success, empty)
		return
	}
	p, ok := plugin.Get(rt.ProvisionerType)
	if !ok {
		utils.Ok(ctx, c, code.Success, empty)
		return
	}
	fields := p.Manifest().CustomerParamSchema
	if fields == nil {
		fields = []plugin.ConfigField{}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": fields})
}
