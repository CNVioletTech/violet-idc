package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminSuspendServiceInstance 管理端暂停服务实例
func (s *ServiceInstanceService) AdminSuspendServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminActionServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for suspend, id=%v", req.Id)
		return &resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 { // terminated
		return &resp, code.ServiceInstanceTerminated
	}
	if existing.Status == 2 { // already suspended
		return &resp, code.ServiceInstanceSuspended
	}

	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}

	ok := s.service_instanceRepo.AdminSuspendServiceInstance(ctx, req.Id, reason)
	if !ok {
		hlog.CtxErrorf(ctx, "suspend ServiceInstance failed, id=%v", req.Id)
		return &resp, code.SuspendFailed
	}

	// 远端同步停机（尽力而为，失败不回滚本地状态，见 DispatchProvisioner）
	_ = DispatchProvisioner(ctx, existing, VerbSuspend, reason, nil)

	return &resp, code.Success
}
