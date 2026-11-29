package asset

import (
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListAssetAccount .
// @Summary AdminListAssetAccount
// @Description // AdminListAssetAccount .
// @router /api/v1/admin/tenants/:tenantId/asset-accounts [GET]
// @Tags asset
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query asset.AdminListAssetAccountReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=asset.AdminListAssetAccountResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListAssetAccount(ctx context.Context, c *app.RequestContext) {
	var req asset.AdminListAssetAccountReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().AdminListAssetAccount(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminAdjustAssetAccount .
// @Summary AdminAdjustAssetAccount
// @Description // AdminAdjustAssetAccount .
// @router /api/v1/admin/asset-accounts/:id/adjust [POST]
// @Tags asset
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body asset.AdminAdjustAssetAccountReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=asset.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminAdjustAssetAccount(ctx context.Context, c *app.RequestContext) {
	var req asset.AdminAdjustAssetAccountReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().AdminAdjustAssetAccount(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminFreezeAssetAccount .
// @Summary AdminFreezeAssetAccount
// @Description // AdminFreezeAssetAccount .
// @router /api/v1/admin/asset-accounts/:id/freeze [POST]
// @Tags asset
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body asset.AdminFreezeAssetAccountReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=asset.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminFreezeAssetAccount(ctx context.Context, c *app.RequestContext) {
	var req asset.AdminFreezeAssetAccountReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().AdminFreezeAssetAccount(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUnfreezeAssetAccount .
// @Summary AdminUnfreezeAssetAccount
// @Description // AdminUnfreezeAssetAccount .
// @router /api/v1/admin/asset-accounts/:id/unfreeze [POST]
// @Tags asset
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body asset.AdminUnfreezeAssetAccountReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=asset.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUnfreezeAssetAccount(ctx context.Context, c *app.RequestContext) {
	var req asset.AdminUnfreezeAssetAccountReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().AdminUnfreezeAssetAccount(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListAssetTransaction .
// @Summary AdminListAssetTransaction
// @Description // AdminListAssetTransaction .
// @router /api/v1/admin/asset-accounts/:id/transactions [GET]
// @Tags asset
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query asset.AdminListAssetTransactionReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=asset.AdminListAssetTransactionResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListAssetTransaction(ctx context.Context, c *app.RequestContext) {
	var req asset.AdminListAssetTransactionReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().AdminListAssetTransaction(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListAssetAccount .
// @Summary ListAssetAccount
// @Description // ListAssetAccount .
// @router /api/v1/asset-accounts [GET]
// @Tags asset
// @Produce json
// @Param req query asset.ListAssetAccountReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=asset.ListAssetAccountResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListAssetAccount(ctx context.Context, c *app.RequestContext) {
	var req asset.ListAssetAccountReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().ListAssetAccount(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListAssetTransaction .
// @Summary ListAssetTransaction
// @Description // ListAssetTransaction .
// @router /api/v1/asset-accounts/:id/transactions [GET]
// @Tags asset
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query asset.ListAssetTransactionReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=asset.ListAssetTransactionResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListAssetTransaction(ctx context.Context, c *app.RequestContext) {
	var req asset.ListAssetTransactionReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().ListAssetTransaction(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// Recharge .
// @Summary Recharge
// @Description // Recharge .
// @router /api/v1/asset-accounts/recharge [POST]
// @Tags asset
// @Accept json
// @Produce json
// @Param req body asset.RechargeReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=asset.RechargeResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func Recharge(ctx context.Context, c *app.RequestContext) {
	var req asset.RechargeReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := asset_service.Get().Recharge(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// Withdraw .
// @router /api/v1/asset-accounts/withdraw [POST]
func Withdraw(ctx context.Context, c *app.RequestContext) {
	var req asset.WithdrawReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := asset_service.Get().Withdraw(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
