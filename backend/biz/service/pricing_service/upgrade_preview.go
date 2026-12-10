package pricing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// UpgradePreview 升配价差预览 (架构 §5.3)
func (s *PricingService) UpgradePreview(ctx context.Context, c *app.RequestContext, req *pricing.UpgradePreviewReq) (*pricing.UpgradePreviewResp, int) {
	resp := &pricing.UpgradePreviewResp{Currency: currency.Base()}

	// 租户隔离：预览接口只吃一个 service_instance_id，不按租户过滤就能枚举别人的实例，
	// 把对方的实例价格、计费周期、到期时间读出来。找不到租户等同于实例不存在。
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.ServiceInstanceNotFound
	}

	// 加载服务实例
	var productID int64
	var oldPriceStr string
	var billingCycle string
	var cycleEnd time.Time
	var cycleStart time.Time
	var curSpecs string
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT product_id, current_price::numeric::text, COALESCE(billing_cycle, 'monthly'),
		 COALESCE(current_cycle_start, purchased_at, created_at),
		 COALESCE(current_cycle_end, expires_at), COALESCE(specs, '{}'::jsonb)::text
		 FROM service_instances WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		req.ServiceInstanceId, tid)
	if err := row.Scan(&productID, &oldPriceStr, &billingCycle, &cycleStart, &cycleEnd, &curSpecs); err != nil {
		return resp, code.ServiceInstanceNotFound
	}
	// 线路（第三步一期）：与升级下单同一个判定（route_policy.ChangeGate）——实例所在线路关了「升级」拦下；
	// 由线路决定的规格不许改；没归线路的老实例改这些规格 = 换线路，按新购口径判定目标线路。降级不走这个接口。
	gate := route_policy.ChangeInput{InstanceID: req.ServiceInstanceId, ProductID: productID, TenantID: tid, Upgrade: true}
	_ = sonic.UnmarshalString(curSpecs, &gate.Current)
	if req.NewSpecs != nil {
		gate.Want = req.NewSpecs.AsMap()
	}
	if f := route_policy.ChangeGate(ctx, gate); f != nil {
		if f.Detail != "" {
			errdetail.Set(ctx, f.Detail)
		}
		return resp, f.Code
	}
	oldPrice := money.Parse(oldPriceStr)

	// 新规格全周期价格：必须带实例自身周期，否则周期折扣不作用于新价、差价虚高。
	// billing_type 留 0（不指定）：方案定位交给 ResolvePlan 按实例自己的周期挑。
	// 写死 prepaid 会让 postpaid/hourly 实例的升配预览定位不到方案而直接报错。
	calcReq := &pricing.CalculatePriceReq{
		ProductId: productID,
		Specs:     req.NewSpecs,
	}
	// 用规范表（billing_cycle.go）而不是 billingCycleStrToInt：后者把
	// biennially/triennially 映成 5/6，那两个编号在下单侧根本落不了库
	// （order_item.billing_cycle 只写得出 4 档 + hourly），拿它们去换
	// 0.80/0.75 的折扣就是白送。认不出的周期按 0 处理 = 不打折。
	// 走 Loose 版本：service_instances.billing_cycle 里有 half_yearly/1y 这类历史写法。
	instCycle := CycleCodeLoose(billingCycle)
	calcReq.BillingCycle = &instCycle
	q := int32(1)
	calcReq.Quantity = &q
	calcResp, c2 := s.CalculatePrice(ctx, c, calcReq)
	if c2 != code.PricingSuccess {
		return resp, c2
	}
	newTotal := money.Parse(calcResp.FinalPrice)

	// 剩余比例 = (cycleEnd - now) / (cycleEnd - cycleStart)，按秒计，钳到 [0,1]
	now := time.Now()
	totalDur := int64(cycleEnd.Sub(cycleStart).Seconds())
	leftDur := int64(cycleEnd.Sub(now).Seconds())
	if totalDur <= 0 {
		totalDur = 1
	}
	if leftDur < 0 {
		leftDur = 0
	}
	if leftDur > totalDur {
		leftDur = totalDur
	}
	frac := decimal.NewFromInt(leftDur).Div(decimal.NewFromInt(totalDur))

	resp.OldPeriodTotal = money.Format(oldPrice)
	resp.NewPeriodTotal = money.Format(newTotal)
	resp.RemainingValue = money.Format(oldPrice.Mul(frac))
	// 差价按剩余周期比例补：diff = (新单周期价 − 旧单周期价) × 剩余比例，
	// 与 service_instance_service.proratedUpgradeDiff 口径一致。
	diff := newTotal.Sub(oldPrice).Mul(frac)
	if diff.IsNegative() {
		diff = decimal.Zero // 升配差价不应为负
	}
	resp.Difference = money.Format(diff)
	return resp, code.PricingSuccess
}
