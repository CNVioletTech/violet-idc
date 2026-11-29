package pricing

import (
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPricingPlan .
// @Summary ListPricingPlan
// @Description // ListPricingPlan .
// @router /api/v1/admin/products/:productId/pricing-plans [GET]
// @Tags pricing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query pricing.ListPricingPlanReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=pricing.ListPricingPlanResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListPricingPlan(ctx context.Context, c *app.RequestContext) {
	var req pricing.ListPricingPlanReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().ListPricingPlan(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CreatePricingPlan .
// @Summary CreatePricingPlan
// @Description // CreatePricingPlan .
// @router /api/v1/admin/products/:productId/pricing-plans [POST]
// @Tags pricing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body pricing.CreatePricingPlanReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=pricing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreatePricingPlan(ctx context.Context, c *app.RequestContext) {
	var req pricing.CreatePricingPlanReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().CreatePricingPlan(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// UpdatePricingPlan .
// @Summary UpdatePricingPlan
// @Description // UpdatePricingPlan .
// @router /api/v1/admin/pricing-plans/:id [PUT]
// @Tags pricing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body pricing.UpdatePricingPlanReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=pricing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpdatePricingPlan(ctx context.Context, c *app.RequestContext) {
	var req pricing.UpdatePricingPlanReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().UpdatePricingPlan(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeletePricingPlan .
// @Summary DeletePricingPlan
// @Description // DeletePricingPlan .
// @router /api/v1/admin/pricing-plans/:id [DELETE]
// @Tags pricing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body pricing.DeletePricingPlanReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=pricing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeletePricingPlan(ctx context.Context, c *app.RequestContext) {
	var req pricing.DeletePricingPlanReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().DeletePricingPlan(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListPricingItem .
// @Summary ListPricingItem
// @Description // ListPricingItem .
// @router /api/v1/admin/pricing-plans/:planId/items [GET]
// @Tags pricing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query pricing.ListPricingItemReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=pricing.ListPricingItemResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListPricingItem(ctx context.Context, c *app.RequestContext) {
	var req pricing.ListPricingItemReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().ListPricingItem(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// BatchSavePricingItem .
// @Summary BatchSavePricingItem
// @Description // BatchSavePricingItem .
// @router /api/v1/admin/pricing-plans/:planId/items [POST]
// @Tags pricing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body pricing.BatchSavePricingItemReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=pricing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func BatchSavePricingItem(ctx context.Context, c *app.RequestContext) {
	var req pricing.BatchSavePricingItemReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().BatchSavePricingItem(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeletePricingItem .
// @Summary DeletePricingItem
// @Description // DeletePricingItem .
// @router /api/v1/admin/pricing-items/:id [DELETE]
// @Tags pricing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body pricing.DeletePricingItemReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=pricing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeletePricingItem(ctx context.Context, c *app.RequestContext) {
	var req pricing.DeletePricingItemReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().DeletePricingItem(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListPricingTier .
// @Summary ListPricingTier
// @Description // ListPricingTier .
// @router /api/v1/admin/pricing-items/:itemId/tiers [GET]
// @Tags pricing
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query pricing.ListPricingTierReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=pricing.ListPricingTierResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListPricingTier(ctx context.Context, c *app.RequestContext) {
	var req pricing.ListPricingTierReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().ListPricingTier(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// BatchSavePricingTier .
// @Summary BatchSavePricingTier
// @Description // BatchSavePricingTier .
// @router /api/v1/admin/pricing-items/:itemId/tiers [POST]
// @Tags pricing
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body pricing.BatchSavePricingTierReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=pricing.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func BatchSavePricingTier(ctx context.Context, c *app.RequestContext) {
	var req pricing.BatchSavePricingTierReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().BatchSavePricingTier(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CalculatePrice .
// @Summary CalculatePrice
// @Description // CalculatePrice .
// @router /api/v1/pricing/calculate [POST]
// @Tags pricing
// @Accept json
// @Produce json
// @Param req body pricing.CalculatePriceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=pricing.CalculatePriceResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CalculatePrice(ctx context.Context, c *app.RequestContext) {
	var req pricing.CalculatePriceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := pricing_service.Get().CalculatePrice(ctx, c, &req)
	utils.Ok(ctx, c, code, pricing_service.WithRuleHints(ctx, &req, resp, code))
}

// UpgradePreview .
// @router /api/v1/pricing/upgrade-preview [POST]
func UpgradePreview(ctx context.Context, c *app.RequestContext) {
	var req pricing.UpgradePreviewReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := pricing_service.Get().UpgradePreview(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DowngradePreview .
// @router /api/v1/pricing/downgrade-preview [POST]
func DowngradePreview(ctx context.Context, c *app.RequestContext) {
	var req pricing.DowngradePreviewReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := pricing_service.Get().DowngradePreview(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// RenewalPreview .
// @router /api/v1/pricing/renewal-preview [POST]
func RenewalPreview(ctx context.Context, c *app.RequestContext) {
	var req pricing.RenewalPreviewReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := pricing_service.Get().RenewalPreview(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
