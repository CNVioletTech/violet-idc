package service_instance_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// UpgradeServiceInstance 用户端升配（两步式，architecture §5.3）：
// 差价 =（新单周期价 − 旧单周期价）× 到到期日还剩几期（pricing_service.UpgradeDiff）；
//   - 差价 > 0：创建 type=upgrade 待支付订单，支付成功后 provisioning 应用新规格
//   - 差价 = 0：无需支付，立即应用新规格
func (s *ServiceInstanceService) UpgradeServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.UpgradeServiceInstanceReq) (*service_instance.ChangeOrderResp, int) {
	resp := &service_instance.ChangeOrderResp{}

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for upgrade, id=%v", req.Id)
		return resp, code.ServiceInstanceNotFound
	}
	if existing.Status == repo.ServiceInstanceStatusTerminated {
		return resp, code.ServiceInstanceTerminated
	}
	if existing.Status == repo.ServiceInstanceStatusExpired {
		return resp, code.UpgradeNeedsRenew
	}
	if existing.Status != 1 { // not active
		return resp, code.UpgradeNotAllowed
	}
	if req.Specs == nil {
		return resp, code.InvalidSpecs
	}
	if tid, ok := requireTenant(c); !ok || tid != existing.TenantId {
		return resp, code.ServiceInstanceNotFound
	}
	// 线路（第三步一期）：线路关了「升级」拦下；由线路决定的规格不许改
	if rc := routeChangeGate(ctx, existing, req.Specs, true); rc != code.Success {
		return resp, rc
	}
	// 先定位本次要用的计价方案：白名单（pricing_items 挂在方案上）和下面的计价
	// 必须落在**同一张方案**上，否则会出现"按 A 方案校验规格、按 B 方案收钱"。
	// billing_type 传 0：实例自己的计费方式由方案决定，不接受推断。
	instCycle := pricing_service.CycleCodeLoose(string(existing.BillingCycle))
	resolved, planCode := pricing_service.Get().ResolvePlan(ctx, existing.ProductId, instCycle, 0)
	if planCode != code.PricingSuccess {
		hlog.CtxWarnf(ctx, "upgrade: resolve pricing plan failed, id=%v cycle=%d code=%d", req.Id, instCycle, planCode)
		return resp, planCode
	}

	// specs 白名单：只允许该方案定义的 spec_code，且拒绝 *_limit 配额键（C-02）
	if vc := validateChangeSpecs(ctx, existing.ProductId, resolved.Plan, existing.Specs, req.Specs); vc != code.Success {
		return resp, vc
	}

	// 计价、落库、快照都用合并后的整份规格（见 QuoteChange）
	quote, calcCode := pricing_service.Get().QuoteChange(ctx, c, existing, req.Specs)
	if calcCode != code.PricingSuccess {
		return resp, calcCode
	}

	// 升配必须是"升"：新单周期价不得低于旧价，否则用户可以走升配通道把配置改小
	// 且立即生效（降配按约定是下周期生效、不退差）。新加规格的一次性开通费不算进来比。
	if quote.Price.Sub(quote.SetupFee).LessThan(money.Parse(existing.CurrentPrice)) {
		hlog.CtxWarnf(ctx, "upgrade rejected: new price %s (setup %s) < current %s, id=%v",
			money.Format(quote.Price), money.Format(quote.SetupFee), existing.CurrentPrice, req.Id)
		return resp, code.UpgradeSpecsInvalid
	}

	// 差价：从现在到到期日，每一期补「新旧单周期价之差」；已经到期的先续费（见 UpgradeDiff）
	diff, _, rc := pricing_service.UpgradeDiff(ctx, globals.DB.Pool, existing, quote.Price, quote.SetupFee, time.Now())
	if rc != code.Success {
		return resp, rc
	}

	// 差价为 0（换成同价的配置）：免支付，立即生效。和付款后生效的升配走同一条路，上游同样要收到变配
	if !diff.IsPositive() {
		if err := applyUpgrade(ctx, s.service_instanceRepo, req.Id, 0, quote.Specs.AsMap(), quote.Dropped, money.Format(quote.Price), "0.00"); err != nil {
			hlog.CtxErrorf(ctx, "upgrade ServiceInstance failed, id=%v: %v", req.Id, err)
			return resp, code.ServiceInstanceUpdateFailed
		}
		return resp, code.Success
	}

	couponCode := ""
	if req.CouponCode != nil {
		couponCode = *req.CouponCode
	}
	ord, bizCode := createChangeOrder(ctx, existing, &changeOrderParams{
		orderType:      "upgrade",
		quantity:       1,
		unitPrice:      money.Format(quote.Price), // provisioning 以此更新 current_price
		amount:         money.Format(diff),
		billingCycle:   string(existing.BillingCycle),
		specs:          quote.Specs,
		dropped:        quote.Dropped,
		couponCode:     couponCode,
		memberDiscount: quote.MemberDiscount,
	})
	if bizCode != code.Success {
		hlog.CtxErrorf(ctx, "upgrade ServiceInstance create order failed, id=%v code=%d", req.Id, bizCode)
		return resp, bizCode
	}

	resp.OrderId = ord.Id
	resp.OrderNo = ord.OrderNo
	resp.PayableAmount = ord.PayableAmount
	return resp, code.Success
}
