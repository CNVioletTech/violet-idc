package coupon

import (
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/service/coupon_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListCouponTemplate .
// @Summary AdminListCouponTemplate
// @Description // AdminListCouponTemplate .
// @router /api/v1/admin/coupon-templates [GET]
// @Tags coupon
// @Produce json
// @Param req query coupon.AdminListCouponTemplateReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=coupon.AdminListCouponTemplateResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListCouponTemplate(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminListCouponTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminListCouponTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCreateCouponTemplate .
// @Summary AdminCreateCouponTemplate
// @Description // AdminCreateCouponTemplate .
// @router /api/v1/admin/coupon-templates [POST]
// @Tags coupon
// @Accept json
// @Produce json
// @Param req body coupon.AdminCreateCouponTemplateReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=coupon.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCreateCouponTemplate(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminCreateCouponTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminCreateCouponTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, utils.WithCreatedID(c, resp))
}

// AdminUpdateCouponTemplate .
// @Summary AdminUpdateCouponTemplate
// @Description // AdminUpdateCouponTemplate .
// @router /api/v1/admin/coupon-templates/:id [PUT]
// @Tags coupon
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body coupon.AdminUpdateCouponTemplateReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=coupon.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateCouponTemplate(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminUpdateCouponTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminUpdateCouponTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminDeleteCouponTemplate .
// @Summary AdminDeleteCouponTemplate
// @Description // AdminDeleteCouponTemplate .
// @router /api/v1/admin/coupon-templates/:id [DELETE]
// @Tags coupon
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body coupon.AdminDeleteCouponTemplateReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=coupon.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminDeleteCouponTemplate(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminDeleteCouponTemplateReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminDeleteCouponTemplate(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGenerateCoupon .
// @Summary AdminGenerateCoupon
// @Description // AdminGenerateCoupon .
// @router /api/v1/admin/coupon-templates/:id/generate [POST]
// @Tags coupon
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body coupon.AdminGenerateCouponReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=coupon.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGenerateCoupon(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminGenerateCouponReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminGenerateCoupon(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminIssueCoupon .
// @Summary AdminIssueCoupon
// @Description // AdminIssueCoupon .
// @router /api/v1/admin/coupon-templates/:id/issue [POST]
// @Tags coupon
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body coupon.AdminIssueCouponReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=coupon.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminIssueCoupon(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminIssueCouponReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminIssueCoupon(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListCoupon .
// @Summary AdminListCoupon
// @Description // AdminListCoupon .
// @router /api/v1/admin/coupons [GET]
// @Tags coupon
// @Produce json
// @Param req query coupon.AdminListCouponReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=coupon.AdminListCouponResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListCoupon(ctx context.Context, c *app.RequestContext) {
	var req coupon.AdminListCouponReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().AdminListCoupon(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListCoupon .
// @Summary ListCoupon
// @Description // ListCoupon .
// @router /api/v1/coupons [GET]
// @Tags coupon
// @Produce json
// @Param req query coupon.ListCouponReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=coupon.ListCouponResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListCoupon(ctx context.Context, c *app.RequestContext) {
	var req coupon.ListCouponReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().ListCoupon(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// RedeemCoupon .
// @Summary RedeemCoupon
// @Description // RedeemCoupon .
// @router /api/v1/coupons/redeem [POST]
// @Tags coupon
// @Accept json
// @Produce json
// @Param req body coupon.RedeemCouponReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=coupon.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func RedeemCoupon(ctx context.Context, c *app.RequestContext) {
	var req coupon.RedeemCouponReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := coupon_service.Get().RedeemCoupon(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
