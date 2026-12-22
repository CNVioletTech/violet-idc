package service_instance_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"
	"context"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// upstreamSuspendReason 后台暂停、下游对接系统请求暂停时发给上游渠道的暂停原因（renew-03）。
// 以前把管理员内部备注原样发过去：转售渠道开了「暂停透传」时，上游的管理员、上游给我们开的面板都看得到，
// 备注里常写着客户的投诉、风控判断。和渠道没收到原因时的默认值（zjmf / mofang_finance 的 orDefault）同一句。
const upstreamSuspendReason = "代理商暂停"

// upstreamTerminateReason 后台退订、客户（含开放接口的下游对接系统）退订时发给上游渠道的退订原因（2.6.3.1 C8）。
// 管理员、客户填的原因原文只写本地（终止原因），不发给上游：转售渠道把它放进上游的退款 / 退订申请里，
// 上游的管理员看得到（智简魔方的 suspend_reason、HTTP 驱动的 reason）。
const upstreamTerminateReason = "代理商退订"

// upstreamReasonOf 执行暂停 / 退订任务时发给上游的原因：后台、客户触发的一律用固定文案。任务里存的原因照旧是
// 落任务时的那一份；升级前落下的任务里存的还是内部备注 / 客户填的原文（renew-03、C8 以前），执行时在这里换掉。
// 到期、欠费、流量这些系统触发的原因本来就是固定的代码，照旧。
func upstreamReasonOf(t *entity.ProvisionTask) string {
	switch requestString(t, "trigger") {
	case TriggerAdmin, TriggerCustomer:
		switch t.Verb {
		case entity.TaskVerbSuspend:
			return upstreamSuspendReason
		case entity.TaskVerbTerminate:
			return upstreamTerminateReason
		}
	}
	return requestString(t, "reason")
}

// AdminSuspendServiceInstance 管理端暂停服务实例
//
// 两份原因分开存：reason 是管理员内部备注（去首尾空白后照旧写进 admin_notes，只在管理端看到；全是空白当没传）；customer_reason 是后台暂停弹窗里
// 「给客户看的说明」（选填，最多 200 字），记进 extra.suspension（见 pkg/suspendreason），不填客户看到通用文案
// 「管理员已暂停这台实例，请联系客服」。客户端、开放接口的实例返回里是 suspend_reason。
func (s *ServiceInstanceService) AdminSuspendServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminActionServiceInstanceReq) (*service_instance.CommonResp, int) {
	customer := strings.TrimSpace(req.GetCustomerReason())
	if utf8.RuneCountInString(customer) > suspendreason.MaxTextLen {
		return &service_instance.CommonResp{}, code.InvalidRequest
	}
	// 内部备注去首尾空白；全是空白当没传（以前只判 != ""，填几个空格也会把原来的管理员备注冲掉）
	return s.suspendInstance(ctx, c, req.Id, strings.TrimSpace(req.GetReason()), suspendreason.CodeAdmin, customer)
}

// SuspendForDownstream 下游对接系统（魔方兼容接口：主机暂停、财务 provision suspend）请求暂停。
// 和管理端暂停走同一条路径；note 照旧写进管理员内部备注，客户看到的是「你的对接系统请求暂停了这台实例」，
// 对接系统带了原因就接在后面（那是下游自己系统里的原因，下游就是这个客户自己）。
func (s *ServiceInstanceService) SuspendForDownstream(ctx context.Context, c *app.RequestContext, id int64, note, downstreamReason string) (*service_instance.CommonResp, int) {
	text := ""
	if r := strings.TrimSpace(downstreamReason); r != "" {
		text = suspendreason.TextDownstream + "：" + r
	}
	return s.suspendInstance(ctx, c, id, note, suspendreason.CodeDownstream, text)
}

func (s *ServiceInstanceService) suspendInstance(ctx context.Context, c *app.RequestContext, id int64, note, reasonCode, customerText string) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for suspend, id=%v", id)
		return &resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 { // terminated
		return &resp, code.ServiceInstanceTerminated
	}
	if existing.Status == 2 { // already suspended
		return &resp, code.ServiceInstanceSuspended
	}

	ok := s.service_instanceRepo.AdminSuspendServiceInstance(ctx, id, note, suspendreason.JSON(reasonCode, customerText))
	if !ok {
		hlog.CtxErrorf(ctx, "suspend ServiceInstance failed, id=%v", id)
		return &resp, code.SuspendFailed
	}

	// 上游同步停机：本地已暂停不回滚；失败（含渠道用不了）落任务重试，响应带 notice（见 SyncRemote）。
	// 发给上游的原因是固定文案，内部备注只留在本地（renew-03，见 upstreamSuspendReason）
	SyncRemote(ctx, existing, SyncRequest{Verb: VerbSuspend, Trigger: TriggerAdmin, Reason: upstreamSuspendReason, Actor: adminTaskActor(c)})

	return &resp, code.Success
}
