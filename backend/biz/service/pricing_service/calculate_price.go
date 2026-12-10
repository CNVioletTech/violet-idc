package pricing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/pkg/currency"
	"context"
	"fmt"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

// specs 入参规模上限，见 CalculatePrice 里收集 specs 处的说明。
const (
	maxSpecEntries  = 64
	maxSpecValueLen = 64
)

// CalculatePrice 价格计算：根据商品 ID + 规格选择 + 周期计算总价。
//
// 算法：
//  1. 找到商品下 status=1 中 priority 最高的计价方案。
//  2. 加载方案下全部计价项，再批量加载每个计价项的阶梯。
//  3. 遍历入参 specs：定位 spec_code 匹配的计价项；
//     - price_type=fixed     → 直接累加 unit_price
//     - price_type=per_unit  → unit_price * quantity
//     - price_type=tiered    → 在 tiers 中找到 quantity 落入区间的阶梯，按该阶梯计价
//  4. 总价 = Σ subtotal × cycle_count，再乘以周期折扣。
//
// 方案定位统一走 ResolvePlan：试算和下单必须落在**同一张方案**上，否则用户
// 看到的价和实际成交价来自两套逻辑。此前这里自己 FindActivePlanByProduct
// （priority 最高的一张，不看周期也不看计费方式），而 create_order 走的是
// ResolvePlan —— 商品 1 上「按量付费」试算报的是 prepaid 月付方案 99 元/月，
// 下单落的却是 postpaid 小时方案 0.50 元/时。非法周期在这里也一并拒绝
// （返回 InvalidBillingCycle），不再静默按不打折放行。
func (s *PricingService) CalculatePrice(ctx context.Context, c *app.RequestContext, req *pricing.CalculatePriceReq) (*pricing.CalculatePriceResp, int) {
	resp := &pricing.CalculatePriceResp{
		OriginalPrice:  "0.00",
		DiscountAmount: "0.00",
		FinalPrice:     "0.00",
		Currency:       currency.Base(),
		Details:        []*pricing.PriceDetailItem{},
	}
	if req == nil || req.GetProductId() <= 0 {
		return resp, code.PricingCalcFailed
	}
	resolved, rc := s.ResolvePlan(ctx, req.GetProductId(), req.GetBillingCycle(), req.GetBillingType())
	if rc != code.PricingSuccess {
		return resp, rc
	}
	// 选购页试算带了线路（第三步一期）：把线路的上游参数注入同名规格（魔方 V10 的 line_id），
	// 按线路拆开的带宽档才算得对；不改定价。没带 route_id 的调用（含升级、续费等内部调用）什么都不做。
	// 线路按调用方身份走和客户自己下单同一个判定：看不到的（访客只看得到「不限」）和不属于这个商品的一样回 73131，
	// 停用、停止新购、可用区暂不能买也照下单拦，都不给价。管理端令牌在这里按访客算（代客下单弹窗试算见对接说明 3.2）。
	if req.GetRouteId() > 0 {
		specs := map[string]any{}
		if req.GetSpecs() != nil {
			specs = req.GetSpecs().AsMap()
		}
		var tid int64
		if c != nil {
			tid = middleware.TenantIDFromRequest(c)
		}
		viewer := route_policy.Viewer{TenantID: tid, LoggedIn: tid > 0}
		if rc := route_policy.PricingInject(ctx, req.GetProductId(), req.GetRouteId(), specs, viewer); rc != code.Success {
			return resp, rc
		}
		st, err := structpb.NewStruct(specs)
		if err != nil {
			return resp, code.PricingCalcFailed
		}
		req.Specs = st
	}
	return s.CalculateWithPlan(ctx, c, req, resolved)
}

// CalculateWithPlan 在**给定方案**上计价。
//
// 下单/购物车路径已经为了落库 billing_type/billing_cycle 调过一次 ResolvePlan，
// 直接把结论传进来，既省一次查询，也杜绝「定位方案时是 A、计价时是 B」。
//
// 周期折扣取 resolved.CycleCode（方案自己声明的周期）而不是 req.BillingCycle：
// 用户没选周期（0）时方案自己的周期才是真实计费周期。
func (s *PricingService) CalculateWithPlan(ctx context.Context, c *app.RequestContext,
	req *pricing.CalculatePriceReq, resolved *PlanResolution) (*pricing.CalculatePriceResp, int) {
	resp := &pricing.CalculatePriceResp{
		OriginalPrice:  "0.00",
		DiscountAmount: "0.00",
		FinalPrice:     "0.00",
		Currency:       currency.Base(),
		Details:        []*pricing.PriceDetailItem{},
	}
	if req == nil || req.GetProductId() <= 0 || resolved == nil || resolved.Plan == nil {
		return resp, code.PricingCalcFailed
	}

	if !isKnownCycle(resolved.CycleCode) {
		hlog.CtxWarnf(ctx, "CalculatePrice: 非法计费周期 %d product_id=%v", resolved.CycleCode, req.GetProductId())
		return resp, code.InvalidBillingCycle
	}

	plan := resolved.Plan
	if plan.Currency != "" {
		resp.Currency = plan.Currency
	}

	items := s.pricingRepo.ListItemsByPlan(ctx, plan.Id)
	if len(items) == 0 {
		// 仅基础价格
		base := money.Parse(plan.BasePrice)
		cycleCount := cycleCountOf(req)
		original := base.Mul(decimal.NewFromInt(int64(cycleCount)))
		// 不乘周期折扣：base_price 已经是该周期的成交价（见 billing_cycle.go knownCycles）
		final := applyIdentityDiscount(ctx, c, req.GetProductId(), original, resp)
		resp.OriginalPrice = formatAmt(original)
		resp.DiscountAmount = formatAmt(original.Sub(final))
		resp.FinalPrice = formatAmt(final)
		return resp, code.PricingSuccess
	}

	// 索引计价项
	itemByCode := make(map[string]*entity.PricingItem, len(items))
	itemIDs := make([]int64, 0, len(items))
	for i := range items {
		itemByCode[items[i].SpecCode] = &items[i]
		itemIDs = append(itemIDs, items[i].Id)
	}
	tiersByItem := s.pricingRepo.ListTiersByItems(ctx, itemIDs)

	// 收集请求规格 (spec_code → quantity 字符串)。
	//
	// 本接口是 JWTAuthOptional（匿名可达），specs 是完全由调用方控制的自由
	// map：键数不设限、值原样 Sprintf 成字符串再进 money.Parse。所以这里两道闸：
	//   - 条目数上限：别让一个请求带上万条规格把计价循环撑成 CPU 消耗器；
	//   - 单值长度上限：超长字面量直接丢弃（money.Parse 自己也会挡，
	//     但没必要把 KB 级字符串一路带到 resp.Details 里回显）。
	// 量级本身（1e999999999 之类）由 money.Parse 的量级闸负责。
	specs := make(map[string]string)
	if req.GetSpecs() != nil {
		for k, v := range req.GetSpecs().AsMap() {
			if len(specs) >= maxSpecEntries {
				hlog.CtxWarnf(ctx, "pricing: specs 条目数超过 %d，超出部分已忽略 product=%d",
					maxSpecEntries, req.GetProductId())
				break
			}
			qs := fmt.Sprintf("%v", v)
			if len(k) > maxSpecValueLen || len(qs) > maxSpecValueLen {
				hlog.CtxWarnf(ctx, "pricing: specs 字段过长已忽略 product=%d", req.GetProductId())
				continue
			}
			specs[k] = qs
		}
	}
	// 显示条件不满足的规格不参与计价（与下单时 ValidatePurchaseSpecs 同一裁决）
	if len(specs) > 0 {
		sel := make(map[string]any, len(specs))
		for k, v := range specs {
			sel[k] = v
		}
		for code := range specrules.InactiveCodes(ctx, req.GetProductId(), sel) {
			delete(specs, code)
		}
	}

	// 累加价格
	original := decimal.Zero
	// setup_fee 是一次性开通费：必须与周期性价格分开累加，最后按周期数外乘时不参与，
	// 否则会被 ×cycleCount（买 N 个周期就重复收 N 次）。
	setupFee := decimal.Zero
	for code, qtyStr := range specs {
		it, ok := itemByCode[code]
		if !ok {
			continue
		}
		qty := money.Parse(qtyStr)
		if !qty.IsPositive() {
			qty = decimal.NewFromInt(int64(it.MinQuantity))
		}
		unitPrice := money.Parse(it.UnitPrice)

		var subtotal decimal.Decimal
		switch it.PriceType {
		case "fixed":
			subtotal = unitPrice
		case "per_unit":
			subtotal = unitPrice.Mul(qty)
		case "tiered":
			subtotal = calcTiered(tiersByItem[it.Id], qty, unitPrice)
		default:
			subtotal = unitPrice.Mul(qty)
		}

		// setup_fee 一次性累加到单独的 setupFee，不进周期性小计（见下方外乘周期数处）
		setupFee = setupFee.Add(money.Parse(it.SetupFee))

		original = original.Add(subtotal)
		resp.Details = append(resp.Details, &pricing.PriceDetailItem{
			SpecCode:  it.SpecCode,
			SpecName:  it.SpecValue,
			UnitPrice: it.UnitPrice,
			Quantity:  qtyStr,
			Subtotal:  formatAmt(subtotal),
		})
	}

	// 加上方案的基础价格
	original = original.Add(money.Parse(plan.BasePrice))

	// 规格选项加价系数（spec_options.price_factor）。
	//
	// 这个字段以前**引擎根本不读**：运营在后台把 Windows 填成 3.0，界面上看着生效了，
	// 实际对价格零影响 —— 属于静默失效型资损。
	//
	// 作用对象是「规格小计 + 基础价」这个整体，不是选项自己那一项：select 型规格
	// （os / 镜像这类）通常在 pricing_items 里没有单价，乘它自己等于乘 0。
	// Windows 授权费随整机规格走，乘整机价才是这个字段的本意。
	// 位置在周期折扣之前：先按配置定价，再谈折扣。
	//
	// 取数是一条 join 查询，不随规格模板数量增长（逐模板查会在计价里变成 N+1，
	// 而计价是每条购物车行都要调一次的）。
	if factors := s.specRepo.FindPriceFactorsByProduct(ctx, req.GetProductId()); len(factors) > 0 {
		byCodeValue := make(map[string]string, len(factors))
		for _, f := range factors {
			byCodeValue[f.SpecCode+"\x00"+f.Value] = f.PriceFactor
		}
		for code, val := range specs {
			raw, ok := byCodeValue[code+"\x00"+val]
			if !ok {
				continue
			}
			factor := money.Parse(raw)
			// 0 或负数系数一律忽略：把整单算成 0 元或负数远比"系数没生效"严重。
			if !factor.IsPositive() || factor.Equal(decimal.NewFromInt(1)) {
				continue
			}
			original = original.Mul(factor)
			resp.Details = append(resp.Details, &pricing.PriceDetailItem{
				SpecCode:  code,
				SpecName:  val + " 加价系数",
				UnitPrice: raw,
				Quantity:  "1",
				Subtotal:  formatAmt(original),
			})
		}
	}

	// 周期数（买几个周期，默认 1）
	cycleCount := cycleCountOf(req)
	original = original.Mul(decimal.NewFromInt(int64(cycleCount)))
	// 一次性开通费在周期外乘之后加入，只收一次，不随周期数放大。
	original = original.Add(setupFee)

	// 不乘周期折扣：方案 base_price 即该周期成交价（见 billing_cycle.go knownCycles）。
	// 身份折扣（会员等级；B1 后代理优先）
	final := applyIdentityDiscount(ctx, c, req.GetProductId(), original, resp)

	resp.OriginalPrice = formatAmt(original)
	resp.DiscountAmount = formatAmt(original.Sub(final))
	resp.FinalPrice = formatAmt(final)
	return resp, code.PricingSuccess
}

// TieredSubtotal 阶梯项在 qty 处的价（calcTiered 的导出版）：目录起价要与询价同一口径。
func TieredSubtotal(tiers []entity.PricingTier, qty, fallbackUnitPrice decimal.Decimal) decimal.Decimal {
	return calcTiered(tiers, qty, fallbackUnitPrice)
}

// calcTiered 阶梯计价：tiers 已按 tier_start ASC 排序。
//
// 在第一个 [tier_start, tier_end) 区间包含 qty 的阶梯里，
// 按该阶梯的 unit_price * qty + flat_fee 计算。
// 若没有命中任何阶梯，回退到 fallbackUnitPrice * qty。
func calcTiered(tiers []entity.PricingTier, qty, fallbackUnitPrice decimal.Decimal) decimal.Decimal {
	for i := range tiers {
		t := &tiers[i]
		start := money.Parse(t.TierStart)
		var end *decimal.Decimal
		if t.TierEnd != nil {
			e := money.Parse(*t.TierEnd)
			end = &e
		}
		// 命中：start <= qty 且 (无上界 或 qty < end)
		if qty.LessThan(start) {
			continue
		}
		if end != nil && qty.GreaterThanOrEqual(*end) {
			continue
		}
		unit := money.Parse(t.UnitPrice)
		flat := money.Parse(t.FlatFee)
		return unit.Mul(qty).Add(flat)
	}
	return fallbackUnitPrice.Mul(qty)
}

// cycleCountOf 取"买几个周期"，默认 1。
//
// **不再额外乘周期长度**（年付 ×12 之类）。已核实本库 base_price 的语义是
// 「每周期价」而不是「月基价」：pricing_plans 里 billing_cycle='annually' 的
// 方案 base_price 就是整年的价（如 plan 121 = 1200.00，对应约 100 元/月），
// billing_cycle='hourly' 的是每小时价（plan 33 = 0.50），
// billing_cycle 为空的隐式月付方案存的是月价。再乘 12 就是同一笔钱收两遍。
// 周期本身不再有额外折扣系数（base_price 即该周期成交价，见 knownCycles 注释）。
//
// 于是 quantity 只有一个含义：买几个周期（12 个月 = Quantity 12 的月付方案，
// 或 Quantity 1 的年付方案）。setup_fee 在外乘之后单独加，只收一次。
func cycleCountOf(req *pricing.CalculatePriceReq) int32 {
	n := req.GetQuantity()
	if n <= 0 {
		return 1
	}
	return n
}

func formatAmt(v decimal.Decimal) string {
	if v.IsNegative() {
		v = decimal.Zero
	}
	return money.Format(v)
}

// PriceWithRuleHints 询价结果 + 违反的组合规则提示。询价不拦（官网起价、变配预览也走这里，
// 默认配置恰好违反规则时不能直接报错），违反的规则一句话一条放在 rule_violations 里；
// 下单、结算、变配照拦。CalculatePriceResp 是 hz 生成的 proto 结构，嵌进来补字段，JSON 平铺不变。
type PriceWithRuleHints struct {
	*pricing.CalculatePriceResp
	RuleViolations []string `json:"rule_violations,omitempty"`
}

// WithRuleHints 询价成功时补上组合规则提示；失败或没有违反时原样返回。
func WithRuleHints(ctx context.Context, req *pricing.CalculatePriceReq, resp *pricing.CalculatePriceResp, bizCode int) any {
	if resp == nil || bizCode != code.PricingSuccess || req.GetSpecs() == nil {
		return resp
	}
	vs := specrules.Violations(ctx, req.GetProductId(), req.GetSpecs().AsMap())
	if len(vs) == 0 {
		return resp
	}
	return &PriceWithRuleHints{CalculatePriceResp: resp, RuleViolations: vs}
}
