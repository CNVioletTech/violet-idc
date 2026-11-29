// Package cart 购物车与商品增值服务接口。
// 手写路由，见 internal/app/common_routes.go 注册。
package cart

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 用户端购物车 ====================

// List GET /v1/cart
func List(ctx context.Context, c *app.RequestContext) {
	data, ret := cart_service.Get().List(ctx, c)
	utils.Ok(ctx, c, ret, data)
}

// Add POST /v1/cart
func Add(ctx context.Context, c *app.RequestContext) {
	var req cart_service.AddReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, cart_service.Get().Add(ctx, c, &req), nil)
}

// Update PUT /v1/cart/:id
func Update(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req cart_service.AddReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, cart_service.Get().Update(ctx, c, id, &req), nil)
}

// Remove DELETE /v1/cart/:id
func Remove(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	utils.Ok(ctx, c, cart_service.Get().Remove(ctx, c, id), nil)
}

// Clear DELETE /v1/cart
func Clear(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, cart_service.Get().Clear(ctx, c), nil)
}

// Checkout POST /v1/cart/checkout
//
// 请求体可选：{"coupon_code": "XXX"}。空 body 与不带 coupon_code 等价（不用券），
// 保持对老前端的兼容。
func Checkout(ctx context.Context, c *app.RequestContext) {
	var req cart_service.CheckoutReq
	if body := c.Request.Body(); len(body) > 0 {
		if err := sonic.Unmarshal(body, &req); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	data, ret := cart_service.Get().Checkout(ctx, c, &req)
	utils.Ok(ctx, c, ret, data)
}

// ==================== 商品增值服务 ====================

// ListAddons GET /v1/products/:id/addons（公开，仅启用项）
func ListAddons(ctx context.Context, c *app.RequestContext) {
	productID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	enabled := int32(1)
	res := repo.NewProductAddonRepo().FindList(ctx, &repo.ProductAddonFindListReq{
		Page: 1, Limit: 100, ProductId: &productID, Status: &enabled,
	})
	list := []entity.ProductAddon{}
	if res != nil {
		list = res.List
	}
	utils.Ok(ctx, c, code.CartSuccess, map[string]any{"list": list})
}

// AdminListAddons GET /v1/admin/products/:id/addons（含停用）
func AdminListAddons(ctx context.Context, c *app.RequestContext) {
	productID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	res := repo.NewProductAddonRepo().FindList(ctx, &repo.ProductAddonFindListReq{
		Page: 1, Limit: 100, ProductId: &productID,
	})
	list := []entity.ProductAddon{}
	if res != nil {
		list = res.List
	}
	utils.Ok(ctx, c, code.CartSuccess, map[string]any{"list": list})
}

type addonBody struct {
	Id          int64  `json:"id"`
	ProductId   int64  `json:"product_id"`
	Name        string `json:"name"`
	Price       string `json:"price"`
	BillingType int16  `json:"billing_type"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	SortOrder   int    `json:"sort_order"`
	Status      int16  `json:"status"`
}

// AdminSaveAddon POST /v1/admin/product-addons（id>0 更新）
func AdminSaveAddon(ctx context.Context, c *app.RequestContext) {
	var b addonBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.Name == "" || b.Price == "" {
		utils.Error(ctx, c, code.AddonSaveFailed)
		return
	}
	if b.BillingType <= 0 {
		b.BillingType = 1
	}
	if b.Status <= 0 {
		b.Status = 1
	}
	r := repo.NewProductAddonRepo()
	if b.Id > 0 {
		ent := r.FindByID(ctx, b.Id)
		if ent == nil {
			utils.Error(ctx, c, code.AddonNotFound)
			return
		}
		ent.Name, ent.Price, ent.BillingType = b.Name, b.Price, b.BillingType
		ent.Description, ent.Required, ent.SortOrder, ent.Status = b.Description, b.Required, b.SortOrder, b.Status
		if !r.Update(ctx, ent) {
			utils.Error(ctx, c, code.AddonSaveFailed)
			return
		}
	} else {
		if b.ProductId <= 0 {
			utils.Error(ctx, c, code.AddonSaveFailed)
			return
		}
		if !r.Create(ctx, &entity.ProductAddon{
			ProductId:   b.ProductId,
			Name:        b.Name,
			Price:       b.Price,
			BillingType: b.BillingType,
			Description: b.Description,
			Required:    b.Required,
			SortOrder:   b.SortOrder,
			Status:      b.Status,
		}) {
			utils.Error(ctx, c, code.AddonSaveFailed)
			return
		}
	}
	utils.Ok(ctx, c, code.CartSuccess, nil)
}

// AdminDeleteAddon DELETE /v1/admin/product-addons/:id
func AdminDeleteAddon(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	r := repo.NewProductAddonRepo()
	if r.FindByID(ctx, id) == nil {
		utils.Error(ctx, c, code.AddonNotFound)
		return
	}
	if !r.Delete(ctx, id) {
		utils.Error(ctx, c, code.AddonSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.CartSuccess, nil)
}
