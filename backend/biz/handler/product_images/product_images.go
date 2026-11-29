// Package product_images 客户端：按商品返回其节点已同步的镜像列表，供下单选系统。
// 手写路由，见 internal/app/common_routes.go 注册。
package product_images

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListProductImages GET /v1/products/:id/images
// 商品 → 资源类型(provisioner_type) + 商品参数(node) → 该节点已同步镜像。
// 商品未绑定 provisioner 或未同步镜像时返回空列表（前端据此不显示系统选择）。
func ListProductImages(ctx context.Context, c *app.RequestContext) {
	empty := map[string]any{"list": []globals.CloudImage{}}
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
	node := ""
	if m, ok := any(product.ProvisionParams).(map[string]any); ok {
		if v, ok := m["node"].(string); ok {
			node = v
		} else if v, ok := m["node"].(float64); ok {
			node = intToStr(v)
		}
	}
	if node == "" {
		utils.Ok(ctx, c, code.Success, empty)
		return
	}
	imgs, err := globals.ListCloudImages(ctx, rt.ProvisionerType, node)
	if err != nil {
		utils.Ok(ctx, c, code.Success, empty)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": imgs})
}

func intToStr(f float64) string {
	return strconv.FormatInt(int64(f), 10)
}
