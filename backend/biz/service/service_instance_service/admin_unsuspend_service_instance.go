package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminUnsuspendServiceInstance 管理端恢复服务实例
func (s *ServiceInstanceService) AdminUnsuspendServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminActionServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for unsuspend, id=%v", req.Id)
		return &resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 { // terminated
		return &resp, code.ServiceInstanceTerminated
	}
	if existing.Status != 2 { // not suspended
		return &resp, code.ServiceInstanceNotSuspended
	}

	ok := s.service_instanceRepo.AdminUnsuspendServiceInstance(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "unsuspend ServiceInstance failed, id=%v", req.Id)
		return &resp, code.UnsuspendFailed
	}

	// 上游同步开机：失败（含渠道用不了）落任务重试并马上告警，响应带 notice（见 SyncRemote）
	SyncRemote(ctx, existing, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerAdmin, Actor: adminTaskActor(c)})

	return &resp, code.Success
}
