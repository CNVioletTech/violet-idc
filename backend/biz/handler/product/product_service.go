package product

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"
	"context"
	"strconv"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListCloudResourceType .
// @Summary ListCloudResourceType
// @Description // ListCloudResourceType .
// @router /api/v1/admin/cloud-resource-types [GET]
// @Tags product
// @Produce json
// @Param req query product.ListCloudResourceTypeReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=product.ListCloudResourceTypeResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListCloudResourceType(ctx context.Context, c *app.RequestContext) {
	var req product.ListCloudResourceTypeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().ListCloudResourceType(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateCloudResourceType .
// @Summary CreateCloudResourceType
// @Description // CreateCloudResourceType .
// @router /api/v1/admin/cloud-resource-types [POST]
// @Tags product
// @Accept json
// @Produce json
// @Param req body product.CreateCloudResourceTypeReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateCloudResourceType(ctx context.Context, c *app.RequestContext) {
	var req product.CreateCloudResourceTypeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().CreateCloudResourceType(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// UpdateCloudResourceType .
// @Summary UpdateCloudResourceType
// @Description // UpdateCloudResourceType .
// @router /api/v1/admin/cloud-resource-types/:id [PUT]
// @Tags product
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body product.UpdateCloudResourceTypeReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateCloudResourceType(ctx context.Context, c *app.RequestContext) {
	var req product.UpdateCloudResourceTypeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().UpdateCloudResourceType(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteCloudResourceType .
// @Summary DeleteCloudResourceType
// @Description // DeleteCloudResourceType .
// @router /api/v1/admin/cloud-resource-types/:id [DELETE]
// @Tags product
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body product.DeleteCloudResourceTypeReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteCloudResourceType(ctx context.Context, c *app.RequestContext) {
	var req product.DeleteCloudResourceTypeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().DeleteCloudResourceType(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListProductCategory .
// @Summary ListProductCategory
// @Description // ListProductCategory .
// @router /api/v1/admin/product-categories [GET]
// @Tags product
// @Produce json
// @Param req query product.ListProductCategoryReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=product.ListProductCategoryResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListProductCategory(ctx context.Context, c *app.RequestContext) {
	var req product.ListProductCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().ListProductCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateProductCategory .
// @Summary CreateProductCategory
// @Description // CreateProductCategory .
// @router /api/v1/admin/product-categories [POST]
// @Tags product
// @Accept json
// @Produce json
// @Param req body product.CreateProductCategoryReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateProductCategory(ctx context.Context, c *app.RequestContext) {
	var req product.CreateProductCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().CreateProductCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// UpdateProductCategory .
// @Summary UpdateProductCategory
// @Description // UpdateProductCategory .
// @router /api/v1/admin/product-categories/:id [PUT]
// @Tags product
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body product.UpdateProductCategoryReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateProductCategory(ctx context.Context, c *app.RequestContext) {
	var req product.UpdateProductCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().UpdateProductCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteProductCategory .
// @Summary DeleteProductCategory
// @Description // DeleteProductCategory .
// @router /api/v1/admin/product-categories/:id [DELETE]
// @Tags product
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body product.DeleteProductCategoryReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteProductCategory(ctx context.Context, c *app.RequestContext) {
	var req product.DeleteProductCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().DeleteProductCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListProduct .
// @Summary ListProduct
// @Description // ListProduct .
// @router /api/v1/admin/products [GET]
// @Tags product
// @Produce json
// @Param req query product.ListProductReq true "查询参数"
// @Param provisioner query string false "对接平台（资源类型的对接模块名）"
// @Param endpoint_id query int false "接入点 id（0 = 没填接入点，需同时给 provisioner）"
// @Param import_batch query string false "批量导入批次号（商业版）"
// @Success 200 {object} utils.ApiResult{data=product_service.AdminProductList} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListProduct(ctx context.Context, c *app.RequestContext) {
	var req product.ListProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	// 上游来源三个筛选（2.6.0.0）不进 proto：product.pb.go 是生成的，几路同时改会冲突。
	// 列表每行多 in_use_count / provisioner / endpoint_id / import_batch，原字段原样平铺。
	resp, code := product_service.Get().ListProductAdmin(ctx, &req, sourceFilterFromQuery(c))
	utils.Ok(ctx, c, code, resp)
}

// GetProduct .
// @Summary GetProduct
// @Description // GetProduct .
// @router /api/v1/admin/products/:id [GET]
// @Tags product
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query product.GetProductReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=product.ProductDetailInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetProduct(ctx context.Context, c *app.RequestContext) {
	var req product.GetProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().GetProduct(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreateProduct .
// @Summary CreateProduct
// @Description // CreateProduct .
// @router /api/v1/admin/products [POST]
// @Tags product
// @Accept json
// @Produce json
// @Param req body product.CreateProductReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateProduct(ctx context.Context, c *app.RequestContext) {
	var req product.CreateProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().CreateProduct(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// UpdateProduct .
// @Summary UpdateProduct
// @Description // UpdateProduct .
// @router /api/v1/admin/products/:id [PUT]
// @Tags product
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body product.UpdateProductReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdateProduct(ctx context.Context, c *app.RequestContext) {
	var req product.UpdateProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().UpdateProduct(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteProduct .
// @Summary DeleteProduct
// @Description // DeleteProduct .
// @router /api/v1/admin/products/:id [DELETE]
// @Tags product
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body product.DeleteProductReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=product.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteProduct(ctx context.Context, c *app.RequestContext) {
	var req product.DeleteProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	// 有在用实例不删（2.6.0.0）：回 60111，data.in_use_count 给前端弹窗用
	res := product_service.Get().DeleteProductChecked(ctx, req.GetId())
	if res.Code == pkgcode.ProductInUse {
		utils.ErrorWithData(ctx, c, res.Code, map[string]any{"in_use_count": res.InUse})
		return
	}
	utils.Ok(ctx, c, res.Code, &product.CommonResp{})
}

// ListPublicProduct .
// @Summary ListPublicProduct
// @Description // ListPublicProduct .
// @router /api/v1/products [GET]
// @Tags product
// @Produce json
// @Param req query product.ListPublicProductReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=product.ListProductResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListPublicProduct(ctx context.Context, c *app.RequestContext) {
	var req product.ListPublicProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().ListPublicProduct(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetPublicProduct .
// @Summary GetPublicProduct
// @Description // GetPublicProduct .
// @router /api/v1/products/:id [GET]
// @Tags product
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query product.GetProductReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=product.ProductDetailInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetPublicProduct(ctx context.Context, c *app.RequestContext) {
	var req product.GetProductReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := product_service.Get().GetPublicProduct(ctx, c, &req)
	utils.Ok(ctx, c, code, product_service.WithSpecRules(ctx, resp))
}

// GetProductDomains .
// @router /api/v1/catalog/products/:id/domains [GET]
func GetProductDomains(ctx context.Context, c *app.RequestContext) {
	var req product.GetProductDomainsReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := product_service.Get().GetProductDomains(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CloneProduct POST /api/v1/admin/products/:id/clone —— 复制商品（含定价方案、规格模板、开通参数），副本默认下架。
func CloneProduct(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, pkgcode.ProductNotFound)
		return
	}
	newID, ret := product_service.Get().CloneProduct(ctx, id)
	if ret != pkgcode.ProductSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, map[string]any{"id": newID})
}
