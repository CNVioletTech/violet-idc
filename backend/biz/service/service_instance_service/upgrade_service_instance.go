package service_instance_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

// UpgradeServiceInstance 用户端升配（两步式，architecture §5.3）：
// 差价 = 新规格全周期价 - 旧配置本周期剩余价值；
//   - 差价 > 0：创建 type=upgrade 待支付订单，支付成功后 provisioning 应用新规格
//   - 差价 = 0：无需支付，立即应用新规格并写快照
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

	// 计价必须按**合并后**的完整规格来。
	//
	// req.Specs 只带用户这次改动的那几个 spec_code（前端就是这么提交的），
	// 而落库那一步是 jsonb 合并（repo.UpgradeServiceInstance），最终实例上跑的是
	// 「旧规格 ∪ 新规格」。拿半份规格去 CalculatePrice，算出来的是一台只有
	// 内存、没有 CPU 和磁盘的机器的价钱 —— 用户把内存从 2G 升到 4G，
	// 新价反而远低于旧价，于是要么被下面的"升配必须是升"挡掉（功能坏了），
	// 要么差价算成 0 直接免费生效（漏收钱）。
	//
	// 合并后的规格同样用于落库和快照：让"按什么算的价"和"实际存了什么"永远是同一份，
	// 否则对账时无从判断当时到底按哪套规格收的钱。
	mergedSpecs, merr := mergeInstanceSpecs(existing.Specs, req.Specs)
	if merr != nil {
		hlog.CtxWarnf(ctx, "upgrade: merge specs failed, id=%v: %v", req.Id, merr)
		return resp, code.InvalidSpecs
	}

	// 新规格单周期价（走定价引擎）。必须带上实例自身的计费周期，否则周期折扣
	// （如年付 0.85）不会作用于新价，升配差价被虚高多收。
	qty := int32(1)
	calcResp, calcCode := pricing_service.Get().CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    existing.ProductId,
		Specs:        mergedSpecs,
		Quantity:     &qty,
		BillingCycle: &instCycle,
	})
	if calcCode != code.PricingSuccess {
		return resp, calcCode
	}
	newTotal := money.Parse(calcResp.FinalPrice)

	// 升配必须是"升"：新单周期价不得低于旧价，否则用户可以走升配通道把配置改小
	// 且立即生效（降配按约定是下周期生效、不退差）。
	if newTotal.LessThan(money.Parse(existing.CurrentPrice)) {
		hlog.CtxWarnf(ctx, "upgrade rejected: new price %s < current %s, id=%v", money.Format(newTotal), existing.CurrentPrice, req.Id)
		return resp, code.UpgradeSpecsInvalid
	}

	// 差价按剩余周期比例补：只对本周期剩余时间补「新旧单周期价之差」，
	// 不再整周期收新价（到期日不变，下个周期起按新价续费）。
	diff := proratedUpgradeDiff(existing, newTotal)

	// 差价为 0：免支付，立即生效 + 快照
	if !diff.IsPositive() {
		specsMap := mergedSpecs.AsMap()
		if !s.service_instanceRepo.UpgradeServiceInstance(ctx, req.Id, specsMap, money.Format(newTotal)) {
			hlog.CtxErrorf(ctx, "upgrade ServiceInstance failed, id=%v", req.Id)
			return resp, code.ServiceInstanceUpdateFailed
		}
		snapshotChange(ctx, existing, "upgrade", money.Format(newTotal), "0.00", mergedSpecs)
		return resp, code.Success
	}

	couponCode := ""
	if req.CouponCode != nil {
		couponCode = *req.CouponCode
	}
	ord, bizCode := createChangeOrder(ctx, existing, &changeOrderParams{
		orderType:      "upgrade",
		quantity:       1,
		unitPrice:      money.Format(newTotal), // provisioning 以此更新 current_price
		amount:         money.Format(diff),
		billingCycle:   string(existing.BillingCycle),
		specs:          mergedSpecs,
		couponCode:     couponCode,
		memberDiscount: calcResp.GetMemberDiscount(),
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

// mergeInstanceSpecs 把用户提交的变更规格叠加到实例当前规格之上，返回完整的一份。
//
// 顺序是「先铺当前规格、再用提交值覆盖」：提交里出现过的键以提交值为准，
// 没出现的键沿用实例现状。当前规格取不到（老数据 / 类型不是 map）时退化成
// 只用提交值 —— 那种情况下也没有更好的信息可用，至少不能把变配整个卡死。
func mergeInstanceSpecs(cur any, submitted *structpb.Struct) (*structpb.Struct, error) {
	merged := map[string]any{}
	if m, ok := any(cur).(map[string]any); ok {
		for k, v := range m {
			merged[k] = v
		}
	}
	for k, v := range submitted.AsMap() {
		merged[k] = v
	}
	return structpb.NewStruct(merged)
}

// upgradeCycleWindow 定位实例"当前计费周期"的起止，用于升配按比例折算。
//
// current_cycle_start / current_cycle_end 只有走过自动续费的实例才有值：
// 本机库里 97 台预付费实例有 89 台这两列是 NULL（新购路径写了，但历史数据 +
// 多数流转路径没维护）。直接读这两列 → 零值 → 剩余比例兜底成 1 → 升配按整周期
// 收满价，而 pricing_service.UpgradePreview 那边有 COALESCE 兜底、给用户看的是
// 按剩余比例折算后的价。预览 5 块、实扣 50 块，就是这个差异造成的。
//
// 兜底口径与 UpgradePreview 的 SQL 逐项对齐：
//
//	start = COALESCE(current_cycle_start, purchased_at, created_at)
//	end   = COALESCE(current_cycle_end, expires_at)
func upgradeCycleWindow(existing *entity.ServiceInstance) (start, end time.Time) {
	for _, t := range []time.Time{
		time.Time(existing.CurrentCycleStart),
		time.Time(existing.PurchasedAt),
		time.Time(existing.CreatedAt),
	} {
		if !t.IsZero() {
			start = t
			break
		}
	}
	for _, t := range []time.Time{
		time.Time(existing.CurrentCycleEnd),
		time.Time(existing.ExpiresAt),
	} {
		if !t.IsZero() {
			end = t
			break
		}
	}
	return start, end
}

// proratedUpgradeDiff 计算升配应补差价（按剩余周期比例）：
//
//	diff = (新单周期价 − 旧单周期价) × 本周期剩余比例
//
// 只对本周期尚未使用的部分补「新旧价差」，到期日不变、下周期起按新价续费。
// 完全定位不到周期（连 expires_at 都没有，如 one_time）时按整周期价差兜底（frac=1），
// 保守不漏收。差价为负（降价性质的"升配"）钳为 0。
// 与 pricing_service.UpgradePreview 同口径：预览价就是实扣价。
func proratedUpgradeDiff(existing *entity.ServiceInstance, newPerCycle decimal.Decimal) decimal.Decimal {
	oldPerCycle := money.Parse(existing.CurrentPrice)
	frac := decimal.NewFromInt(1)
	cycleStart, cycleEnd := upgradeCycleWindow(existing)
	if !cycleStart.IsZero() && !cycleEnd.IsZero() {
		totalSec := int64(cycleEnd.Sub(cycleStart).Seconds())
		leftSec := int64(time.Until(cycleEnd).Seconds())
		if totalSec > 0 {
			// 钳到 [0, total]，与 UpgradePreview 的 clamp 一致
			if leftSec < 0 {
				leftSec = 0
			}
			if leftSec > totalSec {
				leftSec = totalSec
			}
			frac = decimal.NewFromInt(leftSec).Div(decimal.NewFromInt(totalSec))
		}
	}
	diff := newPerCycle.Sub(oldPerCycle).Mul(frac)
	if diff.IsNegative() {
		return decimal.Zero
	}
	return diff
}
