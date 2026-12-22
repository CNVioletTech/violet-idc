package channel_service

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

// ==================== 统计口径 ====================
//
// 统计对象：绑了这个码的租户，排除内部/测试账号（tenants.is_internal=1）和代理商
// （resellers 已通过 / 已停用）。排除按**查询那一刻**的标记算：事后把某个租户标成
// 内部账号，它会从历史统计里一起消失。已注销的租户照算——那是真实发生过的流水。
//
// 计入的订单：已支付（status 1，含部分退款）或已退款（status 3），支付时间不早于绑定时间，
// 且「实付」> 0。订单类型不限（新购 / 续费 / 升配都算）。
//
// 单笔订单的实付（Net）：
//
//	Net = (paid_amount − 赠送余额抵扣) × (1 − 已完成退款 / paid_amount)，不小于 0
//
//   - paid_amount 是订单已付总额（余额 + 网关，组合支付两段都在里面）；
//   - 赠送余额抵扣 = 这张单在赠送账户（voucher/gift）上的扣款，平台送的钱不算流水；
//     现金余额、授信都算（授信是应收款，客户迟早要还）；
//   - 退款按比例冲减——与推广返佣按退款比例冲回佣金同一口径。全额退款的订单 Net=0，不计入。
//
// totals 按人群：区间内（按绑定日）绑码的那批租户，订单 / 金额算到查询那一刻，不限支付日。
// daily  按事件日：bound 按绑定日；orders / amount 按支付日，覆盖所有绑过这个码的租户
// （不限绑定日）。退款冲减到原订单的支付日，所以过去某天的金额之后可能变小。
//
// 日期一律按北京时间（UTC+8，无夏令时，用固定时区免得依赖系统时区库）。
// 金额是记账本位币（currency 字段），两位小数的字符串。

// Beijing 统计用的时区。
var Beijing = time.FixedZone("Asia/Shanghai", 8*3600)

// MaxRangeDays 单次查询最多 90 天（含首尾）。
const MaxRangeDays = 90

// Totals 人群口径汇总。
type Totals struct {
	Bound       int64  `json:"bound"`
	PaidTenants int64  `json:"paid_tenants"`
	Orders      int64  `json:"orders"`
	Amount      string `json:"amount"`
}

// Day 按日明细。
type Day struct {
	Date   string `json:"date"`
	Bound  int64  `json:"bound"`
	Orders int64  `json:"orders"`
	Amount string `json:"amount"`
}

// Stats 一个渠道码在一个日期区间内的统计。
type Stats struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	From     string `json:"from"`
	To       string `json:"to"`
	Timezone string `json:"timezone"`
	Currency string `json:"currency"`
	Totals   Totals `json:"totals"`
	Daily    []Day  `json:"daily"`
}

type bindingRow struct {
	TenantID int64
	BoundAt  time.Time
}

type orderRow struct {
	TenantID int64
	PaidAt   time.Time
	Net      decimal.Decimal
}

// ParseRange 解析 from/to（YYYY-MM-DD，北京时间）。两个都不传 = 最近 30 天（含今天）；
// 只传一个时另一个按 30 天补齐。ok=false：格式不对、from 晚于 to、或超过 90 天。
func ParseRange(fromStr, toStr string, now time.Time) (time.Time, time.Time, bool) {
	today := dayStart(now.In(Beijing))
	var from, to time.Time
	var err error
	switch {
	case fromStr == "" && toStr == "":
		to = today
		from = to.AddDate(0, 0, -29)
	case fromStr == "":
		if to, err = time.ParseInLocation("2006-01-02", toStr, Beijing); err != nil {
			return time.Time{}, time.Time{}, false
		}
		from = to.AddDate(0, 0, -29)
	case toStr == "":
		if from, err = time.ParseInLocation("2006-01-02", fromStr, Beijing); err != nil {
			return time.Time{}, time.Time{}, false
		}
		to = from.AddDate(0, 0, 29)
		if to.After(today) {
			to = today
		}
	default:
		if from, err = time.ParseInLocation("2006-01-02", fromStr, Beijing); err != nil {
			return time.Time{}, time.Time{}, false
		}
		if to, err = time.ParseInLocation("2006-01-02", toStr, Beijing); err != nil {
			return time.Time{}, time.Time{}, false
		}
	}
	if from.After(to) {
		return time.Time{}, time.Time{}, false
	}
	if days := daysBetween(from, to) + 1; days > MaxRangeDays {
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// daysBetween 两个北京时间零点之间差几天（固定时区，没有 23/25 小时的日子）。
func daysBetween(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) }

func dayKey(t time.Time) string { return t.In(Beijing).Format("2006-01-02") }

// aggregate 统计口径的唯一实现（纯函数，测试直接喂数据）。
// from/to 是北京时间零点；orders 里只需有绑码租户的订单，Net<=0 的会被忽略。
func aggregate(bindings []bindingRow, orders []orderRow, from, to time.Time) (Totals, []Day) {
	fromKey, toKey := dayKey(from), dayKey(to)
	inRange := func(k string) bool { return k >= fromKey && k <= toKey }

	n := daysBetween(from, to) + 1
	daily := make([]Day, n)
	idx := make(map[string]int, n)
	amounts := make([]decimal.Decimal, n)
	for i := 0; i < n; i++ {
		k := dayKey(from.AddDate(0, 0, i))
		daily[i] = Day{Date: k}
		idx[k] = i
	}

	boundAt := make(map[int64]time.Time, len(bindings))
	cohort := map[int64]bool{}
	for _, b := range bindings {
		boundAt[b.TenantID] = b.BoundAt
		k := dayKey(b.BoundAt)
		if inRange(k) {
			cohort[b.TenantID] = true
			daily[idx[k]].Bound++
		}
	}

	var tot Totals
	totAmount := decimal.Zero
	paid := map[int64]bool{}
	for _, o := range orders {
		ba, ok := boundAt[o.TenantID]
		if !ok || o.PaidAt.Before(ba) || !o.Net.IsPositive() {
			continue
		}
		if cohort[o.TenantID] {
			tot.Orders++
			totAmount = totAmount.Add(o.Net)
			paid[o.TenantID] = true
		}
		if i, ok := idx[dayKey(o.PaidAt)]; ok {
			daily[i].Orders++
			amounts[i] = amounts[i].Add(o.Net)
		}
	}
	tot.Bound = int64(len(cohort))
	tot.PaidTenants = int64(len(paid))
	tot.Amount = money.Format(totAmount)
	for i := range daily {
		daily[i].Amount = money.Format(amounts[i])
	}
	return tot, daily
}

// orderNet 单笔订单的实付，口径见文件头。
func orderNet(paid, gift, refunded decimal.Decimal) decimal.Decimal {
	if !paid.IsPositive() {
		return decimal.Zero
	}
	real := paid.Sub(gift)
	if !real.IsPositive() {
		return decimal.Zero
	}
	keep := decimal.NewFromInt(1).Sub(refunded.Div(paid))
	if !keep.IsPositive() {
		return decimal.Zero
	}
	if keep.GreaterThan(decimal.NewFromInt(1)) {
		keep = decimal.NewFromInt(1)
	}
	return real.Mul(keep).Round(2)
}

// ComputeStats 一个渠道码在 [from, to] 的统计。
func ComputeStats(ctx context.Context, ch *Code, from, to time.Time) (*Stats, error) {
	bindings, orders, err := load(ctx, ch.ID)
	if err != nil {
		return nil, err
	}
	tot, daily := aggregate(bindings, orders, from, to)
	return &Stats{
		Code: ch.Code, Name: ch.Name,
		From: dayKey(from), To: dayKey(to),
		Timezone: "Asia/Shanghai", Currency: currency.Base(),
		Totals: tot, Daily: daily,
	}, nil
}

// AllTime 不限日期的汇总（后台渠道码列表的看板列用）。
func AllTime(ctx context.Context, channelID int64) (Totals, error) {
	bindings, orders, err := load(ctx, channelID)
	if err != nil {
		return Totals{}, err
	}
	return aggregateAll(bindings, orders)
}

// aggregateAll 不限日期的汇总：全部有效绑定 + 它们绑码之后的计入订单。
func aggregateAll(bindings []bindingRow, orders []orderRow) (Totals, error) {
	var tot Totals
	amount := decimal.Zero
	boundAt := make(map[int64]time.Time, len(bindings))
	for _, b := range bindings {
		boundAt[b.TenantID] = b.BoundAt
	}
	paid := map[int64]bool{}
	for _, o := range orders {
		ba, ok := boundAt[o.TenantID]
		if !ok || o.PaidAt.Before(ba) || !o.Net.IsPositive() {
			continue
		}
		tot.Orders++
		amount = amount.Add(o.Net)
		paid[o.TenantID] = true
	}
	tot.Bound = int64(len(bindings))
	tot.PaidTenants = int64(len(paid))
	tot.Amount = money.Format(amount)
	return tot, nil
}

// load 取渠道码的有效绑定（已排除内部/测试账号、代理商）和这些租户的已支付订单。
func load(ctx context.Context, channelID int64) ([]bindingRow, []orderRow, error) {
	if !dbReady() {
		return nil, nil, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT b.tenant_id, b.created_at
		  FROM channel_bindings b
		  JOIN tenants t ON t.id = b.tenant_id
		 WHERE b.channel_code_id = $1
		   AND t.is_internal = 0
		   AND NOT EXISTS (SELECT 1 FROM resellers r WHERE r.tenant_id = b.tenant_id AND r.status IN (2, 4))`,
		channelID)
	if err != nil {
		return nil, nil, err
	}
	var bindings []bindingRow
	var ids []int64
	for rows.Next() {
		var b bindingRow
		if err := rows.Scan(&b.TenantID, &b.BoundAt); err != nil {
			rows.Close()
			return nil, nil, err
		}
		bindings = append(bindings, b)
		ids = append(ids, b.TenantID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		return bindings, nil, nil
	}

	// paid_amount 为 0 而订单已支付的（早期版本 / 迁移进来的老单没写 paid_amount），回落应付额。
	//
	// 赠送抵扣取净额（扣款 − 退回）：组合支付网关建单失败时 abortCombinedPay 会把扣掉的
	// 赠送余额以 related_type='order' 的 credit 退回，订单仍待支付；客户重试成功会再扣一次。
	// 只加 debit 的话同一笔赠送被算两遍。退款退回余额写的是 related_type='refund'，不在这里。
	//
	// 退款经支付单关联订单：线上建退款单（PaymentRepo.CreateRefund）只写 payment_id、
	// 不写 refunds.order_id，按 order_id 找永远是 0。两种关联都认，一张退款单只算一次。
	// 退的是「没算进订单」的那笔（重复收款等，payments.extra 带 duplicate_of）不算订单退款：那笔钱本来就不在
	// paid_amount 里，再减就把订单冲没了（2.6.3.1 第四轮复核 四-P2-3；口径同 payment_service/auto_refund.go）。
	orows, err := globals.DB.Pool.Query(ctx, `
		SELECT o.tenant_id, o.paid_at,
		       (CASE WHEN COALESCE(o.paid_amount, 0) > 0 THEN o.paid_amount ELSE o.payable_amount END)::text,
		       GREATEST(COALESCE((SELECT SUM(CASE WHEN at.type = 'debit' THEN at.amount
		                                          WHEN at.type = 'credit' THEN -at.amount
		                                          ELSE 0 END)
		                            FROM asset_transactions at
		                            JOIN asset_accounts aa ON aa.id = at.account_id
		                           WHERE at.related_type = 'order' AND at.related_id = o.id
		                             AND aa.type IN ('voucher', 'gift')), 0), 0)::text,
		       COALESCE((SELECT SUM(rf.amount) FROM refunds rf
		                   LEFT JOIN payments p ON p.id = rf.payment_id
		                  WHERE rf.status = 3
		                    AND (rf.order_id = o.id OR (p.related_type = 'order' AND p.related_id = o.id))
		                    AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of')), 0)::text
		  FROM orders o
		 WHERE o.tenant_id = ANY($1) AND o.status IN (1, 3) AND o.paid_at IS NOT NULL`, ids)
	if err != nil {
		return nil, nil, err
	}
	defer orows.Close()
	var orders []orderRow
	for orows.Next() {
		var (
			o                     orderRow
			paid, gift, refundedS string
		)
		if err := orows.Scan(&o.TenantID, &o.PaidAt, &paid, &gift, &refundedS); err != nil {
			return nil, nil, err
		}
		o.Net = orderNet(money.Parse(paid), money.Parse(gift), money.Parse(refundedS))
		orders = append(orders, o)
	}
	return bindings, orders, orows.Err()
}
