package service_instance_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminTerminateServiceInstance 管理端终止服务实例
func (s *ServiceInstanceService) AdminTerminateServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminActionServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for terminate, id=%v", req.Id)
		return &resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 {
		return &resp, code.ServiceInstanceTerminated
	}

	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}

	ok := s.service_instanceRepo.AdminTerminateServiceInstance(ctx, req.Id, reason)
	if !ok {
		hlog.CtxErrorf(ctx, "terminate ServiceInstance failed, id=%v", req.Id)
		return &resp, code.TerminateFailed
	}

	// 远端释放资源（尽力而为；失败记 ERROR，由人工/对账兜底，避免远端资源泄漏）
	// 远端释放失败同样打标交对账重试（与用户端退订同一口径），成功则复位主机行
	if err := DispatchProvisioner(ctx, existing, VerbTerminate, reason, nil); err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] service_instance %d 管理端终止后远端释放失败，已打标待重试: %v", req.Id, err)
		markTerminateFailed(ctx, req.Id, err)
	} else {
		setHostProvision(ctx, req.Id, entity.ProvisionStatusNone, "")
	}

	return &resp, code.Success
}
