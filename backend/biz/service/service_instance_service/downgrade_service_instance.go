package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/pkg/code"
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

	// 落库的 pending_specs 仍然只存本次变更的那几个键（ApplyPendingSpecs 是
	// `specs || pending_specs` 的 jsonb 合并，存全量反而会把 provisioner 回写的
	// 接入信息一起当成规格）；但**计价**必须按合并后的完整规格来。
	specsMap := req.Specs.AsMap()
	// 计价用的完整规格：req.Specs 只带用户改动的那几个 spec_code，下周期实际跑的是
	// 「旧规格 ∪ 新规格」。拿半份规格计价 = 一台只剩内存、没有 CPU 和磁盘的机器的价钱，
	// 算出来远低于真实值，降配后的续费价被系统性做低 —— 每个周期都在漏收。
	// 升配路径（UpgradeServiceInstance）早就这么做了，这里补齐。
	mergedSpecs, merr := mergeInstanceSpecs(existing.Specs, req.Specs)
	if merr != nil {
		hlog.CtxWarnf(ctx, "downgrade: merge specs failed, id=%v: %v", req.Id, merr)
		return resp, code.InvalidSpecs
	}
	// 下周期价：与降配预览（pricing_service.DowngradePreview）同一算法同一参数，
	// 保证用户预览看到的价就是下周期实扣的价。算不出时留空 = 价格不变（保守），
	// 只记告警不阻断降配。
	newPrice := ""
	q := int32(1)
	// 必须带上实例自身的计费周期：周期折扣（年付 0.85 等）作用在下周期价上，
	// 不带就是拿"月付价"当年付实例的下周期价 —— 降配之后续费金额凭空翻几倍。
	// 周期口径与 pricing_service.DowngradePreview 一致，预览价就是下周期实扣价。
	// billing_type 留 0（不指定）：与 DowngradePreview / 上面的 ResolvePlan 一致，
	// 写死 prepaid=1 会让 postpaid/hourly 实例定位不到方案而算不出价（静默保持原价）。
	if calcResp, c2 := pricing_service.Get().CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    existing.ProductId,
		Specs:        mergedSpecs,
		Quantity:     &q,
		BillingCycle: &instCycle,
	}); c2 == code.PricingSuccess {
		newPrice = money.Normalize(calcResp.FinalPrice)
	} else {
		hlog.CtxWarnf(ctx, "downgrade: compute next-cycle price failed for si=%d (code=%d), keep current price", req.Id, c2)
	}
	if !s.service_instanceRepo.DowngradeServiceInstance(ctx, req.Id, specsMap, newPrice) {
		hlog.CtxErrorf(ctx, "downgrade ServiceInstance failed, id=%v", req.Id)
		return resp, code.ServiceInstanceUpdateFailed
	}
	// 归档降配快照（下周期生效，不产生费用）
	snapshotChange(ctx, existing, "downgrade", money.Normalize(existing.CurrentPrice), "0.00", req.Specs)

	return resp, code.Success
}
