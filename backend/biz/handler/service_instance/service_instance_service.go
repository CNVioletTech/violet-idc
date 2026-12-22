package service_instance

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListServiceInstance .
// @Summary AdminListServiceInstance
// @Description // AdminListServiceInstance .
// @router /api/v1/admin/service-instances [GET]
// @Tags service_instance
// @Produce json
// @Param req query service_instance.AdminListServiceInstanceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.AdminListServiceInstanceResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminListServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().AdminListServiceInstance(ctx, c, &req)
	if resp != nil && pkgcode.IsSuccess(code) {
		// 每项多带 renew_keeps_admin_suspend（续费弹窗提示「仍保持管理员暂停」，E6）
		utils.Ok(ctx, c, code, withAdminListFlags(resp))
		return
	}
	utils.Ok(ctx, c, code, resp)
}

// AdminGetServiceInstance .
// @Summary AdminGetServiceInstance
// @Description // AdminGetServiceInstance .
// @router /api/v1/admin/service-instances/:id [GET]
// @Tags service_instance
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query service_instance.AdminGetServiceInstanceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.ServiceInstanceInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminGetServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().AdminGetServiceInstance(ctx, c, &req)
	if resp != nil && pkgcode.IsSuccess(code) {
		// 客户备注只读带出（2.6.1 #110 A2），和管理员内部备注 remark 分开；另带 renew_keeps_admin_suspend（E6）
		utils.Ok(ctx, c, code, withAdminDetail(resp, service_instance_service.CustomerNoteOf(ctx, resp.Id)))
		return
	}
	utils.Ok(ctx, c, code, resp)
}

// AdminUpdateServiceInstance .
// @Summary AdminUpdateServiceInstance
// @Description // AdminUpdateServiceInstance .
// @router /api/v1/admin/service-instances/:id [PUT]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.AdminUpdateServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminUpdateServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().AdminUpdateServiceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminSuspendServiceInstance .
// @Summary AdminSuspendServiceInstance
// @Description // AdminSuspendServiceInstance .
// @router /api/v1/admin/service-instances/:id/suspend [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.AdminActionServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminSuspendServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminActionServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	ctx, slot := service_instance_service.WithSyncNotice(ctx)
	resp, code := service_instance_service.Get().AdminSuspendServiceInstance(ctx, c, &req)
	okWithSyncNotice(ctx, c, code, resp, slot)
}

// AdminUnsuspendServiceInstance .
// @Summary AdminUnsuspendServiceInstance
// @Description // AdminUnsuspendServiceInstance .
// @router /api/v1/admin/service-instances/:id/unsuspend [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.AdminActionServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUnsuspendServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminActionServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	ctx, slot := service_instance_service.WithSyncNotice(ctx)
	resp, code := service_instance_service.Get().AdminUnsuspendServiceInstance(ctx, c, &req)
	okWithSyncNotice(ctx, c, code, resp, slot)
}

// AdminTerminateServiceInstance .
// @Summary AdminTerminateServiceInstance
// @Description // AdminTerminateServiceInstance .
// @router /api/v1/admin/service-instances/:id/terminate [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.AdminActionServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminTerminateServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminActionServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	ctx, slot := service_instance_service.WithSyncNotice(ctx)
	resp, code := service_instance_service.Get().AdminTerminateServiceInstance(ctx, c, &req)
	okWithSyncNotice(ctx, c, code, resp, slot)
}

// AdminRenewServiceInstance .
// @Summary AdminRenewServiceInstance
// @Description // AdminRenewServiceInstance .
// @router /api/v1/admin/service-instances/:id/renew [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.AdminRenewServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminRenewServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.AdminRenewServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	ctx, slot := service_instance_service.WithSyncNotice(ctx)
	resp, code := service_instance_service.Get().AdminRenewServiceInstance(ctx, c, &req)
	okWithSyncNotice(ctx, c, code, resp, slot)
}

// ListServiceInstance .
// @Summary ListServiceInstance
// @Description // ListServiceInstance .
// @router /api/v1/service-instances [GET]
// @Tags service_instance
// @Produce json
// @Param req query service_instance.ListServiceInstanceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.ListServiceInstanceResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.ListServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().ListServiceInstance(ctx, c, &req)
	// 每项多一个 product_line（业务线 key）；按业务线筛走查询串 product_line=，见 service 注释
	utils.Ok(ctx, c, code, service_instance_service.WithProductLines(ctx, resp))
}

// GetServiceInstance .
// @Summary GetServiceInstance
// @Description // GetServiceInstance .
// @router /api/v1/service-instances/:id [GET]
// @Tags service_instance
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query service_instance.GetServiceInstanceReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.ServiceInstanceInfo} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.GetServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().GetServiceInstance(ctx, c, &req)
	okWithSyncPending(ctx, c, code, resp)
}

// RenewServiceInstance .
// @Summary RenewServiceInstance
// @Description // RenewServiceInstance .
// @router /api/v1/service-instances/:id/renew [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.RenewServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.ChangeOrderResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func RenewServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.RenewServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().RenewServiceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// UpgradeServiceInstance .
// @Summary UpgradeServiceInstance
// @Description // UpgradeServiceInstance .
// @router /api/v1/service-instances/:id/upgrade [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.UpgradeServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.ChangeOrderResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func UpgradeServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.UpgradeServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().UpgradeServiceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DowngradeServiceInstance .
// @Summary DowngradeServiceInstance
// @Description // DowngradeServiceInstance .
// @router /api/v1/service-instances/:id/downgrade [POST]
// @Tags service_instance
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.DowngradeServiceInstanceReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=service_instance.ChangeOrderResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DowngradeServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.DowngradeServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().DowngradeServiceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// DeleteServiceInstance .
// @Summary DeleteServiceInstance
// @Description // DeleteServiceInstance .
// @router /api/v1/service-instances/:id [DELETE]
// @Tags service_instance
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body service_instance.DeleteServiceInstanceReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=service_instance.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func DeleteServiceInstance(ctx context.Context, c *app.RequestContext) {
	var req service_instance.DeleteServiceInstanceReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := service_instance_service.Get().DeleteServiceInstance(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetServiceInstanceUsage .
// @router /api/v1/service-instances/:id/usage [GET]
func GetServiceInstanceUsage(ctx context.Context, c *app.RequestContext) {
	var req service_instance.GetServiceInstanceUsageReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := service_instance_service.Get().GetServiceInstanceUsage(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetServiceInstanceBillingHistory .
// @router /api/v1/service-instances/:id/billing-history [GET]
func GetServiceInstanceBillingHistory(ctx context.Context, c *app.RequestContext) {
	var req service_instance.GetServiceInstanceBillingHistoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, code := service_instance_service.Get().GetServiceInstanceBillingHistory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
