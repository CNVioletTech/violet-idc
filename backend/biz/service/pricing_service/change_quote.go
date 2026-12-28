package pricing_service

// 变配怎么算钱。下单（service_instance_service 的升配 / 降配）和两个预览接口都用这里的，预览价就是实收价。

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/billingcycle"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/specrule"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

// ChangeQuote 一次变配的报价，金额都是本位币。
type ChangeQuote struct {
	// Specs 改完以后机器上的整份规格：计价按它算，订单快照、写回机器、发给上游也都用它，是同一份。
	Specs *structpb.Struct
	// Dropped 机器上现有、改完以后不再生效的规格，写回机器时要去掉（见 specrules.Change）
	Dropped []string
	Price   decimal.Decimal // 改完以后的单周期价，口径和新购的单价一样（带开通费的也含在里面）
	// SetupFee Price 里因为这次新加规格而多出来的一次性开通费：升配补差价时只收一次，不按剩余期数乘
	SetupFee       decimal.Decimal
	MemberDiscount string
}

// QuoteChange 实例改成 submitted 这些规格以后的单周期价（submitted 就地整理成真正生效的改动）。
//
// 计价必须按**合并后**的整份规格：submitted 只带客户这次改动的那几项，拿半份规格去算，算出来的是一台
// 只有内存、没有 CPU 和磁盘的机器的价钱——升配被「新价低于旧价」挡掉或漏收，降配后的续费价被系统性做低。
//
// 方案用外币标价的，和新购一样当场折成本位币（service_instances.current_price、续费单、升配单都是本位币），
// 没有可用汇率时返回 ExchangeRateMissing。
func (s *PricingService) QuoteChange(ctx context.Context, c *app.RequestContext, si *entity.ServiceInstance, submitted *structpb.Struct) (*ChangeQuote, int) {
	return s.quoteChange(ctx, c, si, submitted, false)
}

// QuoteDowngrade 降配的报价。和 QuoteChange 只差一处：机器上有认不出的旧取值、要按现价加减算的，给过特价、涨过价的机器
// 一减就低得离谱（490 减 480 只剩 10 元），所以降完不低于改后规格的目录价，也不高于现价。
func (s *PricingService) QuoteDowngrade(ctx context.Context, c *app.RequestContext, si *entity.ServiceInstance, submitted *structpb.Struct) (*ChangeQuote, int) {
	return s.quoteChange(ctx, c, si, submitted, true)
}

func (s *PricingService) quoteChange(ctx context.Context, c *app.RequestContext, si *entity.ServiceInstance, submitted *structpb.Struct, down bool) (*ChangeQuote, int) {
	// 必须带实例自己的计费周期，否则周期折扣（如年付 0.85）不作用于新价。用 Loose 版本：
	// service_instances.billing_cycle 里有 half_yearly / 1y 这类历史写法；认不出的按 0 处理 = 不打折。
	// billing_type 传 0：计费方式由方案决定，写死 prepaid 会让 postpaid / hourly 实例定位不到方案。
	resolved, rc := s.ResolvePlan(ctx, si.ProductId, CycleCodeLoose(string(si.BillingCycle)), 0)
	if rc != code.PricingSuccess {
		return nil, rc
	}
	planID := int64(0)
	if resolved.Plan != nil {
		planID = resolved.Plan.Id
	}
	current, _ := any(si.Specs).(map[string]any)
	if submitted == nil {
		submitted = &structpb.Struct{}
	}
	ch, rc := specrules.ArrangeChange(ctx, si.ProductId, planID, current, submitted)
	if rc != code.Success {
		return nil, rc
	}
	// 机器现在这份规格按价目表该是多少钱；keepStale 见下
	listPrice := func(keepStale, readOld bool) (decimal.Decimal, []string, int) {
		was, rc := specrules.ArrangeChange(ctx, si.ProductId, planID, current, &structpb.Struct{})
		if rc != code.Success {
			return decimal.Zero, nil, rc
		}
		if keepStale {
			was.KeepStale(current)
		}
		price, unread, _, rc := s.priceChange(ctx, c, si, resolved, calcOpts{change: was, readOld: readOld})
		return price, unread, rc
	}
	byDiff := false
	if len(ch.Stale) > 0 {
		// 机器上有显示条件早就不满足的收费规格：从来没收过它的钱的（以前留下来的）去掉。要两样都对得上：现价里没有它，
		// 而且从下单到现在没人动过这个商品的规格——动过的，条件可能是买完以后才加的，价钱对得上也可能是调价以后碰巧。
		// 客户在为它付钱、或者说不准的，留着，价钱按差额算
		less, _, rc := listPrice(false, false)
		if rc != code.PricingSuccess {
			return nil, rc
		}
		if money.Cmp(money.Format(less), si.CurrentPrice) != 0 || !specsUntouchedSincePurchase(ctx, si.Id) {
			ch.KeepStale(current)
			byDiff = true
		}
	}
	q := &ChangeQuote{Dropped: ch.Dropped}
	var err error
	if q.Specs, err = structpb.NewStruct(ch.Specs); err != nil {
		hlog.CtxWarnf(ctx, "quote change: merge specs failed, si=%d: %v", si.Id, err)
		return nil, code.InvalidSpecs
	}
	price, unread, member, rc := s.priceChange(ctx, c, si, resolved, calcOpts{change: ch})
	if rc != code.PricingSuccess {
		return nil, rc
	}
	q.Price, q.MemberDiscount = price, member

	added := map[string]bool{}
	for k := range ch.Specs {
		if specrule.Str(current[k]) == "" {
			added[k] = true
		}
	}
	if len(added) > 0 {
		less, _, _, rc := s.priceChange(ctx, c, si, resolved, calcOpts{change: ch, noSetup: added})
		if rc != code.PricingSuccess {
			return nil, rc
		}
		q.SetupFee = price.Sub(less)
	}
	if len(unread) == 0 && !byDiff {
		return q, code.PricingSuccess
	}

	// 机器上有没动过、又认不出来的旧取值：那一项值多少钱算不出来，但它前后没变。所以按「现价 + 这次改动前后的差」算，
	// 不能直接用整份的报价——那里面这一项是按最小数量算的，单价会平白变低，升配也会被当成降价挡掉
	// 改前改后都把读得出数的旧取值（「2核」）按那个数算：没动的那几项前后抵消，改掉的那一项（「32G」→ 64）要减的是 32 不是最小数量
	before, blank, rc := listPrice(byDiff, true)
	if rc != code.PricingSuccess {
		return nil, rc
	}
	for _, k := range blank {
		if !ch.Kept[k] { // 正在改的这一项读不出原来是多少：减去的只能是最小数量，会多收，不报价
			hlog.CtxWarnf(ctx, "quote change: si=%d 要改的 %s 原来是 %q，读不出数，不报价", si.Id, k, specrule.Str(current[k]))
			errdetail.Set(ctx, "这台机器上有旧规格，算不出改完以后的价格，请联系客服处理")
			return nil, code.PricingCalcFailed
		}
	}
	// 改后规格的目录价，和没有旧取值的同样一台一个价
	list, _, _, rc := s.priceChange(ctx, c, si, resolved, calcOpts{change: ch, readOld: true})
	if rc != code.PricingSuccess {
		return nil, rc
	}
	now := money.Parse(si.CurrentPrice)
	q.Price = now.Add(list).Sub(before)
	if down {
		if list.LessThan(now) {
			q.Price = decimal.Min(decimal.Max(q.Price, list), now)
		} else {
			q.Price = list // 目录价本来就不低于现价：和没有旧取值的机器一样，按目录价
		}
	}
	if !q.Price.IsPositive() {
		hlog.CtxWarnf(ctx, "quote change: si=%d 机器上的 %v 是旧取值，按现价 %s 加减算出来是 %s，不报价", si.Id, unread, si.CurrentPrice, q.Price)
		errdetail.Set(ctx, "这台机器上有旧规格，算不出改完以后的价格，请联系客服处理")
		return nil, code.PricingCalcFailed
	}
	return q, code.PricingSuccess
}

// specsUntouchedSincePurchase 从这台机器下单到现在，商品的规格模板没有动过。没有购买订单的（迁移来的）、查不到的都算动过。
func specsUntouchedSincePurchase(ctx context.Context, siID int64) (ok bool) {
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT MIN(o.created_at) FROM order_items oi JOIN orders o ON o.id = oi.order_id
		                  WHERE oi.service_instance_id = si.id AND oi.type = 'new')
		                > (SELECT MAX(t.updated_at) FROM spec_templates t WHERE t.product_id = si.product_id), false)
		  FROM service_instances si WHERE si.id = $1`, siID).Scan(&ok); err != nil {
		hlog.CtxWarnf(ctx, "quote change: si=%d 查规格模板改没改过失败，当改过: %v", siID, err)
		return false
	}
	return ok
}

// priceChange 整理好的规格 opts.change 的单周期价（本位币）。unread 是认不出来的旧取值。
func (s *PricingService) priceChange(ctx context.Context, c *app.RequestContext, si *entity.ServiceInstance, resolved *PlanResolution,
	opts calcOpts) (price decimal.Decimal, unread []string, memberDiscount string, rc int) {
	specs, err := structpb.NewStruct(opts.change.Specs)
	if err != nil {
		hlog.CtxWarnf(ctx, "quote change: si=%d 规格转不成报价入参: %v", si.Id, err)
		return decimal.Zero, nil, "", code.InvalidSpecs
	}
	qty, cycle := int32(1), resolved.CycleCode
	resp, unread, rc := s.calculate(ctx, c, &pricing.CalculatePriceReq{ProductId: si.ProductId, Specs: specs, BillingCycle: &cycle, Quantity: &qty},
		resolved, opts)
	if rc != code.PricingSuccess {
		return decimal.Zero, nil, "", rc
	}
	base, _, err := currency.ToBase(ctx, globals.DB.Pool, resp.FinalPrice, resp.Currency)
	if err != nil {
		hlog.CtxErrorf(ctx, "quote change: si=%d 币种 %s 无可用汇率: %v", si.Id, resp.Currency, err)
		return decimal.Zero, nil, "", code.ExchangeRateMissing
	}
	return money.Parse(base), unread, resp.MemberDiscount, code.PricingSuccess
}

// SelfUpgradeMaxYears 到期日还剩这么多年以上的机器，客户不能自助升配：差价按剩下的期数补，几十年的机器会算出一个
// 没人会付的天文数字，这种机器多半是赠送、内部用或迁移来的，由客服在后台处理。
const SelfUpgradeMaxYears = 10

// UpgradeDiff 升配要补多少：从现在到到期日，每一期都补「新旧单周期价之差」，不满一期的按比例。
// newPrice 是升配后的单周期价，其中 setupFee 是这次新加规格的一次性开通费，只收一次、不乘期数。
// remaining 是这段时间里客户已经付过的旧配置的钱，只给预览展示。
//
//   - 按到期日算，不按 current_cycle_start / current_cycle_end：手动续费只往后推到期日、不推进那两列，
//     它们不代表客户付到了哪天。
//   - 多期预付打过折的，那几期按原来那张单的折扣补（见 prepaidStretches）。
//   - 约了降配又提前续过费的，原到期日以后真按降配价付的那几期，从降配价补起；按方案的续费价付的（续费价不分配置）、
//     看不出按什么价付的，和没约降配的客户一样，从现价补起。
//   - 预付费的机器已经到期：回 UpgradeNeedsRenew，先续费再升配（没有剩余时间，算不出差价）。
//   - 一次性、免费这类周期的，和没有到期日的，只补一期差价：到期日对它们不代表付过几期钱。
//   - 按量付费（后付、按小时）最多补当前这一期，以后按新价出账。
//   - 其余的到期日还剩 SelfUpgradeMaxYears 年以上、又有差价要按期补的：回 UpgradeNeedsSupport，不自助升配。
func UpgradeDiff(ctx context.Context, q postgres.Querier, si *entity.ServiceInstance, newPrice, setupFee decimal.Decimal, now time.Time) (diff, remaining decimal.Decimal, rc int) {
	oldPrice := money.Parse(si.CurrentPrice)
	expires := time.Time(si.ExpiresAt)
	cycle := string(si.BillingCycle)
	one := decimal.NewFromInt(1)

	var atOld, atPending decimal.Decimal // 从现价补起的、从降配价补起的，各剩几期（多期折扣已经折进去）
	far := false
	pending := renewal_policy.PendingOf(any(si.Extra))
	switch {
	case NeedsRenew(si, now):
		return decimal.Zero, decimal.Zero, code.UpgradeNeedsRenew
	case expires.IsZero(), si.BillingType == "one_time", billingcycle.OneOff(cycle):
		atOld = one
	case payAsYouGo(si):
		atOld = decimal.Min(billingcycle.Left(now, expires, cycle), one)
	default:
		far = expires.After(now.AddDate(SelfUpgradeMaxYears, 0, 0))
		stretches, err := prepaidStretches(ctx, q, si, pending)
		if err != nil {
			hlog.CtxErrorf(ctx, "upgrade diff: si=%d 查续费记录失败: %v", si.Id, err)
			return decimal.Zero, decimal.Zero, code.SystemError
		}
		left, late := periodsLeft(si, now), decimal.Zero
		if pending.Price != "" && !pending.PaidFrom.IsZero() {
			late = decimal.Min(left, billingcycle.Bought(pending.PaidFrom, expires, cycle))
		}
		atOld, atPending = weigh(stretches, late, left)
	}
	pendingPrice := money.Parse(pending.Price)
	remaining = oldPrice.Mul(atOld).Add(pendingPrice.Mul(atPending))
	perCycle := newPrice.Sub(setupFee)
	diff = perCycle.Sub(oldPrice).Mul(atOld).Add(perCycle.Sub(pendingPrice).Mul(atPending)).Round(2)
	if diff.IsNegative() {
		diff = decimal.Zero
	}
	if far && diff.IsPositive() {
		return decimal.Zero, decimal.Zero, code.UpgradeNeedsSupport
	}
	diff = diff.Add(setupFee)
	return diff, remaining, code.Success
}

// NeedsRenew 预付费的机器过了到期日：付过钱的时间已经用完，要先续费才能升配。
// 状态不一定已经是「已过期」（到期任务每分钟跑一次；自动续费扣不上的在宽限期里仍是运行中）。
func NeedsRenew(si *entity.ServiceInstance, now time.Time) bool {
	expires := time.Time(si.ExpiresAt)
	return !expires.IsZero() && !expires.After(now) && !payAsYouGo(si)
}

// payAsYouGo 按量付费（后付、按小时）：到期日只是下一个出账点，不是「买到哪天」。
func payAsYouGo(si *entity.ServiceInstance) bool {
	return si.BillingType == "postpaid" || billingcycle.Normalize(string(si.BillingCycle)) == "hourly"
}

// periodsLeft 预付费的机器从现在到到期日还剩几期。
//
// 平常从到期日往回数。当前周期那两列还对得上到期日的（只买过一次、或一直自动续费），按「剩的时间 ÷ 那段时间」算，
// 和一直以来的算法一样；对不上的（手动续过费，那两列停在以前），不会多过从那时起一共买下的期数——
// 月底买的机器往回数会多出一两天（见 billingcycle.Bought）。
func periodsLeft(si *entity.ServiceInstance, now time.Time) decimal.Decimal {
	expires, cycle := time.Time(si.ExpiresAt), string(si.BillingCycle)
	left := billingcycle.Left(now, expires, cycle)
	start := time.Time{}
	for _, t := range []time.Time{time.Time(si.CurrentCycleStart), time.Time(si.PurchasedAt), time.Time(si.CreatedAt)} {
		if !t.IsZero() {
			start = t
			break
		}
	}
	if start.IsZero() || !start.Before(expires) {
		return left
	}
	bought := billingcycle.Bought(start, expires, cycle)
	if time.Time(si.CurrentCycleEnd).Equal(expires) && !now.Before(start) {
		return bought.Mul(decimal.NewFromInt(int64(expires.Sub(now)))).Div(decimal.NewFromInt(int64(expires.Sub(start))))
	}
	return decimal.Min(left, bought)
}

// stretch 一次付费买下的几期，以及当时打的折。
type stretch struct {
	periods   int32
	rate      decimal.Decimal
	downgrade bool // 单价是约好的降配后的价
}

// prepaidStretches 这台机器历次续费各买了几期、打了几折，新的在前。没列进来的（最初购买、后台延期、
// 迁移来的）都没有多期折扣。手动续费的折扣记在明细的 pricing_snapshot.discount；以前的单没记，
// 按期数查同一张折扣表。券、会员价、后台改价是那一次的优惠，不算进升配的差价。
//
// 单价是哪来的，记在明细的 pricing_snapshot.price_from（renewal_policy.Source）。没记的（以前的单、自动续费）看实收的单价
// 是不是约好的降配后的价 pending.Price；这个价碰巧和方案的续费价一样的，分不清，不当降配价。
func prepaidStretches(ctx context.Context, q postgres.Querier, si *entity.ServiceInstance, pending renewal_policy.Pending) ([]stretch, error) {
	ambiguous := false
	if !pending.PaidFrom.IsZero() {
		r := renewal_policy.ResolvePerCycleIn(ctx, q, renewal_policy.Input{ProductID: si.ProductId, BillingType: si.BillingType,
			BillingCycle: string(si.BillingCycle), CurrentPrice: si.CurrentPrice})
		ambiguous = r.FromRenewalPrice && money.Cmp(r.PerCycle, pending.Price) == 0
	}
	rows, err := q.Query(ctx, `
		SELECT * FROM (
			SELECT oi.quantity::int AS periods, COALESCE(oi.pricing_snapshot->>'discount', '') AS rate,
			       COALESCE(oi.pricing_snapshot->>'price_from', '') AS src, oi.unit_price::numeric::text AS price, COALESCE(o.paid_at, o.created_at) AS at
			  FROM order_items oi JOIN orders o ON o.id = oi.order_id
			 WHERE oi.service_instance_id = $1 AND oi.type = 'renew' AND o.status = 1 AND COALESCE(o.extra->>'imported', '') <> 'true'
			UNION ALL
			SELECT 1, '1', '', ABS(amount)::text, created_at FROM transaction_records WHERE related_type = 'renewal' AND related_id = $1
		) t ORDER BY at DESC LIMIT 500`, si.Id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stretch
	for rows.Next() {
		var (
			st               stretch
			rate, src, price string
			at               time.Time
		)
		if err := rows.Scan(&st.periods, &rate, &src, &price, &at); err != nil {
			return nil, err
		}
		st.downgrade = src == renewal_policy.FromDowngrade ||
			(src == "" && !ambiguous && pending.Price != "" && money.Cmp(price, pending.Price) == 0)
		if st.rate = money.Parse(rate); !st.rate.IsPositive() || st.rate.GreaterThan(decimal.NewFromInt(1)) {
			st.rate = PeriodsDiscount(st.periods)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// weigh 从到期日往回数 left 期，折算成几期全价的钱，分成从现价补起的和从降配价补起的。后者只在最后 late 期里有
// （降配生效以后的），而且当时真按降配价付的才算。续费记录覆盖不到的部分没有折扣，从现价补起。
func weigh(list []stretch, late, left decimal.Decimal) (atOld, atPending decimal.Decimal) {
	pos := decimal.Zero
	for _, st := range list {
		if !pos.LessThan(left) {
			return atOld, atPending
		}
		end := decimal.Min(pos.Add(decimal.NewFromInt(int64(st.periods))), left)
		low := decimal.Zero
		if st.downgrade {
			low = decimal.Max(decimal.Min(end, late).Sub(pos), decimal.Zero)
		}
		atPending = atPending.Add(low.Mul(st.rate))
		atOld = atOld.Add(end.Sub(pos).Sub(low).Mul(st.rate))
		pos = end
	}
	return atOld.Add(left.Sub(pos)), atPending
}
