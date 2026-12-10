package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminRenewServiceInstance 管理端手动续费
// TODO: integrate with pricing_service/order_service
func (s *ServiceInstanceService) AdminRenewServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminRenewServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for renew, id=%v", req.Id)
		return &resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 {
		return &resp, code.ServiceInstanceTerminated
	}

	periods := int32(1)
	if req.Periods != nil && *req.Periods > 0 {
		periods = *req.Periods
	}

	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}

	cycle := adminRenewCycle(req.BillingCycle, string(existing.BillingCycle))
	ok := s.service_instanceRepo.AdminRenewServiceInstance(ctx, req.Id, cycle, periods, reason)
	if !ok {
		hlog.CtxErrorf(ctx, "admin renew ServiceInstance failed, id=%v", req.Id)
		return &resp, code.RenewFailed
	}

	// 到期实例已被 billing_cycle_check 停机，续费把 status 改回 1 之后
	// 还要通知远端解封，否则控制台显示运行中、机器仍停着。
	if existing.Status == repo.ServiceInstanceStatusExpired {
		SyncRemoteByID(ctx, req.Id, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerAdmin, Actor: adminTaskActor(c)})
	}
	// 转售上游那一份也按同样的周期和期数续上：不管是线下收了钱还是送时长，上游不续，到期照样停机。
	// 会花上游余额；不需要续费同步的渠道直接算做完。失败落任务重试，响应带 notice。
	SyncRemoteByID(ctx, req.Id, SyncRequest{Verb: VerbRenew, Trigger: TriggerAdmin, BillingCycle: cycle,
		Periods: int(periods), PrevExpires: time.Time(existing.ExpiresAt), Actor: adminTaskActor(c)})

	return &resp, code.Success
}

// adminRenewCycle 决定管理端手工续费实际延长哪一种周期。
//
// 管理端协议里 billing_cycle 是整型（1月 2季 3半年 4年），表达不了
// hourly / biennially / triennially 三档。原来整型直接喂给 repo，这三档
// 全部落到 default 按「月」延期：给两年期实例续 1 期只延了 1 个月。
// 所以对整型表达不出来的周期，一律回退到实例自身的 billing_cycle；
// 其余四档仍尊重管理员显式选择（"再给他加 3 个月"这类运营操作）。
func adminRenewCycle(reqCycle int32, instanceCycle string) string {
	switch instanceCycle {
	case "hourly", "biennially", "triennially":
		return instanceCycle
	}
	switch reqCycle {
	case 2:
		return "quarterly"
	case 3:
		return "semi_annually"
	case 4:
		return "annually"
	case 1:
		return "monthly"
	}
	// 未指定：跟随实例自身周期，空值时按月（与 repo.addCycle 的 default 一致）
	if instanceCycle != "" {
		return instanceCycle
	}
	return "monthly"
}
