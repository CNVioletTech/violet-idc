package service_instance_service

import (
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

	// 上游释放资源：成功复位主机行；失败（含渠道用不了）落退订任务重试约 24 小时，主机行标 terminate_failed，
	// 用尽转待人工并告警；响应带 notice（见 SyncRemote）。
	// 发给上游的原因是固定文案，管理员填的原因只留在本地（C8，见 upstreamTerminateReason）
	SyncRemote(ctx, existing, SyncRequest{Verb: VerbTerminate, Trigger: TriggerAdmin, Reason: upstreamTerminateReason, Actor: adminTaskActor(c)})

	return &resp, code.Success
}
