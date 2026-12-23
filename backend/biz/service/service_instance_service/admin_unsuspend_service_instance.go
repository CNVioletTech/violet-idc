package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/utils"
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

	// 管理员在后台点的：欠费一起清，清不掉的（还有逾期账单、自己到期没续）回包带 overdue_kept，前端提示还会再停（exec-10）。
	// 下游面板发来的解除暂停也走这里（没有管理员身份），只恢复、不清欠费——不能让下游自己把欠费抹掉。
	ok, kept := false, ""
	if utils.CurrentAdminID(c) > 0 {
		kept, ok = s.service_instanceRepo.AdminUnsuspendClearOverdue(ctx, req.Id)
	} else {
		ok = s.service_instanceRepo.AdminUnsuspendServiceInstance(ctx, req.Id)
	}
	if !ok {
		hlog.CtxErrorf(ctx, "unsuspend ServiceInstance failed, id=%v", req.Id)
		return &resp, code.UnsuspendFailed
	}

	if kept != "" {
		noteOverdueKept(ctx, kept)
		hlog.CtxInfof(ctx, "unsuspend ServiceInstance id=%v: 已恢复，欠费没清（%s），下一次欠费检查会再停", req.Id, kept)
	}

	// 上游同步开机：失败（含渠道用不了）落任务重试并马上告警，响应带 notice（见 SyncRemote）
	SyncRemote(ctx, existing, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerAdmin, Actor: adminTaskActor(c)})

	return &resp, code.Success
}
