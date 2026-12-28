// Package renewal_policy 是「续费单周期价」的**唯一**判定入口。
//
// 为什么单独一个包：续费价有三个消费方，分属三个互不 import 的包 ——
// service_instance_service.RenewServiceInstance（用户手工续费下单）、
// pricing_service.RenewalPreview（续费试算）、
// billing_engine.runBillingCycleCheck（auto_renew 自动扣费续费）。
// 三处原先各自读 service_instances.current_price，
// 而 pricing_plans.renewal_price 有列、契约无出口、引擎也不读（12 条方案 0 条有值），
// 「首年优惠价 + 续费恢复原价」这个 IDC 标准玩法根本落不了地。
// 只补配置通道而不接计价，就是又一个静默失效。
//
// 语义（product-decisions.md §6）：
//   - 方案配了 renewal_price（> 0）→ 续费按 renewal_price 算。它是整张方案的续费价，不分配置，约没约降配都一样；
//   - 没配 / 为空 / <= 0 → 客户约了下周期降配的，续的是降配以后的周期，按降配后的价算；没约的沿用实例现价 current_price。
//
// 返回的都是本位币：方案用外币标价的，renewal_price 按当时的汇率折算（现价、降配后的价存的本来就是本位币）。
//
// 本包只依赖 globals 和 pkg 下的 money / currency，不依赖任何 service，不会成环。
package renewal_policy

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Input 一次续费单周期价判定的输入。
type Input struct {
	ProductID int64 // 实例所属商品
	// BillingType / BillingCycle 取实例自己的取值（current_price 正是按这一对定价的），
	// 空串表示不参与匹配。
	BillingType  string
	BillingCycle string
	// CurrentPrice 实例现价，作为回退值。
	CurrentPrice string
	// PendingPrice 约好下周期降配的，降配后的单周期价（PendingOf）；空串 = 没约。
	PendingPrice string
}

// Result 判定结果。
type Result struct {
	PerCycle string // 续费单周期价
	// FromRenewalPrice 为 true 表示取自 pricing_plans.renewal_price；
	// false 表示回退到了实例现价。日志/对账用来解释价格来源。
	FromRenewalPrice bool
	PlanID           int64 // 命中的计价方案（FromRenewalPrice 为 false 时为 0）
	// Source 单价是哪来的（From* 之一）。续费单记在明细的 pricing_snapshot.price_from：之后升配补差价，
	// 按降配价付过的那几期和按别的价付过的，补法不一样（pricing_service.UpgradeDiff）
	Source string
}

// 续费单价的来源。
const (
	FromCurrent     = "current_price" // 实例现价
	FromDowngrade   = "downgrade"     // 约好的降配后的价
	FromRenewalPlan = "renewal_price" // 方案的续费价
)

// ResolvePerCycle 解析续费单周期价。
//
// 匹配规则与 order_service.findActivePricingPlan 同构：同商品、启用中、未删除，
// 按 priority 降序取第一条；billing_type / billing_cycle 非空时参与过滤。
// 任何一步查不到都安全回退到现价（约了降配的是降配后的价）—— 续费是钱路径，宁可按老价格收，
// 也不能因为查询失败把价格算成 0。
//
// 从连接池取连接。在事务里（或占着一条连接时）用 ResolvePerCycleIn。
func ResolvePerCycle(ctx context.Context, in Input) Result {
	if globals.DB == nil || globals.DB.Pool == nil {
		return fallbackOf(in)
	}
	return ResolvePerCycleIn(ctx, globals.DB.Pool, in)
}

// fallbackOf 查不到续费价时用的价：现价；约了降配的是降配后的价。
func fallbackOf(in Input) Result {
	if in.PendingPrice != "" {
		return Result{PerCycle: money.Normalize(in.PendingPrice), Source: FromDowngrade}
	}
	return Result{PerCycle: money.Normalize(in.CurrentPrice), Source: FromCurrent}
}

// ResolvePerCycleIn 同 ResolvePerCycle，用调用方手里的连接查。
func ResolvePerCycleIn(ctx context.Context, q postgres.Querier, in Input) Result {
	fallback := fallbackOf(in)
	if in.ProductID <= 0 {
		return fallback
	}

	var (
		planID        int64
		priceStr, ccy string
	)
	err := q.QueryRow(ctx, `
		SELECT id, renewal_price::numeric::text, COALESCE(currency, '')
		FROM pricing_plans
		WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL
		  AND renewal_price IS NOT NULL AND renewal_price > 0
		  AND ($2 = '' OR billing_type = $2)
		  AND ($3 = '' OR COALESCE(billing_cycle, '') = $3)
		ORDER BY priority DESC, id DESC
		LIMIT 1`, in.ProductID, in.BillingType, in.BillingCycle).Scan(&planID, &priceStr, &ccy)
	if err != nil {
		// pgx.ErrNoRows 是常态（0 条方案配了续费价），不打日志刷屏；
		// 其余错误也一律回退，只在 Debug 级留痕。
		hlog.CtxDebugf(ctx, "renewal_policy: product=%d 无可用续费价，沿用现价 %s (%v)",
			in.ProductID, fallback.PerCycle, err)
		return fallback
	}

	price, _, err := currency.ToBase(ctx, q, priceStr, ccy)
	if err != nil {
		hlog.CtxErrorf(ctx, "renewal_policy: product=%d 方案 %d 的续费价是 %s，没有可用汇率，沿用现价 %s: %v",
			in.ProductID, planID, ccy, fallback.PerCycle, err)
		return fallback
	}
	if !money.IsPositive(price) {
		return fallback
	}
	return Result{PerCycle: price, FromRenewalPrice: true, PlanID: planID, Source: FromRenewalPlan}
}
