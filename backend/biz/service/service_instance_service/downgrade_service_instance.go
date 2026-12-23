package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DowngradeServiceInstance 用户端降配（architecture §5.3：不退差、下周期生效）：
// 无需支付，写入 pending_specs（由周期任务在下周期切换）+ 归档 pending 快照。
// 响应与续费/升配同为 ChangeOrderResp，order_id=0 表示无需支付。
func (s *ServiceInstanceService) DowngradeServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.DowngradeServiceInstanceReq) (*service_instance.ChangeOrderResp, int) {
	resp := &service_instance.ChangeOrderResp{}

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for downgrade, id=%v", req.Id)
		return resp, code.ServiceInstanceNotFound
	}
	if existing.Status == repo.ServiceInstanceStatusTerminated {
		return resp, code.ServiceInstanceTerminated
	}
	if existing.Status != 1 { // not active
		return resp, code.DowngradeNotAllowed
	}
	if req.Specs == nil {
		return resp, code.InvalidSpecs
	}
	if tid, ok := requireTenant(c); !ok || tid != existing.TenantId {
		return resp, code.ServiceInstanceNotFound
	}
	// 上一次约的降配还没生效、但已经按降配后的价提前续过费：再改约会把「哪一段按什么价付过」弄丢，等它生效以后再约
	if p := renewal_policy.PendingOf(any(existing.Extra)); !p.PaidFrom.IsZero() {
		errdetail.Set(ctx, "已经按降配后的价格续过费，降配会在 "+p.PaidFrom.Local().Format("2006-01-02 15:04")+" 生效，之后才能再次降配")
		return resp, code.DowngradeNotAllowed
	}
	// 线路（第三步一期）：降级不看「升级」开关，但由线路决定的规格同样不许改
	if rc := routeChangeGate(ctx, existing, req.Specs, false); rc != code.Success {
		return resp, rc
	}
	// 先定位本次要用的计价方案：白名单（pricing_items 挂在方案上）和下周期计价
	// 必须落在**同一张方案**上，否则会出现"按 A 方案校验规格、按 B 方案算价"。
	instCycle := pricing_service.CycleCodeLoose(string(existing.BillingCycle))
	resolved, planCode := pricing_service.Get().ResolvePlan(ctx, existing.ProductId, instCycle, 0)
	if planCode != code.PricingSuccess {
		hlog.CtxWarnf(ctx, "downgrade: resolve pricing plan failed, id=%v cycle=%d code=%d", req.Id, instCycle, planCode)
		return resp, planCode
	}

	// specs 白名单：只允许该方案定义的 spec_code，且拒绝 *_limit 配额键（C-02）
	if vc := validateChangeSpecs(ctx, existing.ProductId, resolved.Plan, existing.Specs, req.Specs); vc != code.Success {
		return resp, vc
	}

	// 降配以后的单价：与降配预览（pricing_service.DowngradePreview）同一算法。
	// 算不出来就不约：约上了、到时候配置降了价钱没降，等于按高配收低配的钱。
	quote, qc := pricing_service.Get().QuoteDowngrade(ctx, c, existing, req.Specs)
	if qc != code.PricingSuccess {
		hlog.CtxWarnf(ctx, "downgrade rejected: compute next-cycle price failed for si=%d (code=%d)", req.Id, qc)
		errdetail.Set(ctx, "算不出降配以后的价格，这次没有约上")
		return resp, qc
	}
	// 落库的 pending_specs 仍然只存本次变更的那几个键（ApplyPendingSpecs 是
	// `specs || pending_specs` 的 jsonb 合并，存全量反而会把 provisioner 回写的
	// 接入信息一起当成规格）；但**计价**是按合并后的完整规格来的。
	if !s.service_instanceRepo.DowngradeServiceInstance(ctx, req.Id, req.Specs.AsMap(), money.Format(quote.Price), quote.Dropped...) {
		hlog.CtxErrorf(ctx, "downgrade ServiceInstance failed, id=%v", req.Id)
		return resp, code.ServiceInstanceUpdateFailed
	}
	// 归档降配快照（下周期生效，不产生费用）
	snapshotChange(ctx, existing, "downgrade", money.Normalize(existing.CurrentPrice), "0.00", req.Specs)

	return resp, code.Success
}
