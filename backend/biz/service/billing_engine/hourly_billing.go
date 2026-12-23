// 小时计费（月价封顶）：billing_type='postpaid' 且 billing_cycle='hourly' 的实例
// 每小时从余额扣一次小时价，当自然月累计扣费达到月封顶（monthly_cap）后，
// 该月剩余小时不再扣费——「按小时用、按月价封顶」（Virtualizor/VirtFusion 同款模型）。
//
// 形态约定：
//   - 商品建一个 billing_type=postpaid、billing_cycle=hourly 的计价方案，
//     base_price 为小时价；月封顶配置在该方案 extra.monthly_cap（元字符串，
//     空/0 = 不封顶）。开通订单收首小时费用（quantity=1），此后由本任务接管。
//   - 扣费游标用 next_billing_at：每成功扣一小时推进 1h；漏跑（停机重启等）
//     会按小时逐个补扣，单实例单次最多补 MaxCatchUpHours 小时，防失控。
//   - 余额不足 → markHourlyOverdue，进入既有欠费状态机（宽限→停机→终止）。
//   - 钱补上了欠费要清（exec-10）：补扣到追平现在为止才清，只补上一部分的不清；欠费停机的见 settleHourlySuspended。
//   - 月累计记在实例 extra.hourly_spent = {"2026-08": "123.45"}，只保留当月键。
package billing_engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// maxCatchUpHours 单实例单次任务最多补扣的小时数。
const maxCatchUpHours = 72

// hourlyInst 一台按小时计费的机器这一刻的扣费状态。
type hourlyInst struct {
	id, tenantID int64
	status       int16
	overdue      bool      // 欠着费（overdue / grace_period）
	suspendCode  string    // 暂停原因（extra.suspension.code），没有标记是空串
	suspendedAt  time.Time // 暂停的时刻，没暂停是零值
	price        string
	nextAt       time.Time // 下一个该扣的小时
	spentRaw     string
	cap          string
}

// loadHourly 读按小时计费的机器。cond 拼在 WHERE 后面（别名 si，参数从 $1 起）。
func loadHourly(ctx context.Context, cond string, args ...any) ([]hourlyInst, error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.tenant_id, si.status,
		       COALESCE(si.billing_status, 'normal') IN ('overdue', 'grace_period'),
		       COALESCE(si.extra->'`+suspendreason.ExtraKey+`'->>'code', ''),
		       si.suspended_at,
		       si.current_price::numeric::text,
		       COALESCE(si.next_billing_at, si.purchased_at, NOW()),
		       COALESCE(si.extra->'hourly_spent', '{}'::jsonb)::text,
		       COALESCE(pp.extra->>'monthly_cap', '')
		FROM service_instances si
		-- LATERAL + LIMIT 1：同一商品完全可以有多条启用的 postpaid+hourly 方案
		-- （pricing_plans 的 product_id/billing_type 索引都不是唯一的），普通 LEFT JOIN
		-- 会让同一实例在结果集里出现 N 次，billOneHourly 被调 N 次且第 2..N 次拿的是
		-- 同一份快照（nextAt/spentRaw 都是旧值），相同的小时被重扣、hourly_spent 被
		-- 覆盖回低值、月封顶累计一并丢失。advisory lock 挡不住——这是单次运行内部的重复。
		LEFT JOIN LATERAL (
			SELECT p.extra
			FROM pricing_plans p
			WHERE p.product_id = si.product_id AND p.billing_type = 'postpaid'
			  AND p.billing_cycle = 'hourly' AND p.status = 1 AND p.deleted_at IS NULL
			ORDER BY p.priority DESC, p.id ASC
			LIMIT 1
		) pp ON true
		WHERE si.billing_type = 'postpaid' AND si.billing_cycle = 'hourly'
		  AND si.deleted_at IS NULL AND `+cond+`
		ORDER BY si.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []hourlyInst
	for rows.Next() {
		var (
			e  hourlyInst
			at *time.Time
		)
		if err := rows.Scan(&e.id, &e.tenantID, &e.status, &e.overdue, &e.suspendCode, &at,
			&e.price, &e.nextAt, &e.spentRaw, &e.cap); err != nil {
			return nil, err
		}
		if at != nil {
			e.suspendedAt = *at
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// runHourlyBilling 每小时任务入口。
func runHourlyBilling(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	list, err := loadHourly(ctx, `si.status = 1 AND COALESCE(si.next_billing_at, si.purchased_at, NOW()) <= $1`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "hourly_billing: query instances failed: %v", err)
		return
	}
	for _, e := range list {
		billHourlyToNow(ctx, e, now)
	}
	settleHourlySuspended(ctx, now)
}

// billHourlyToNow 运行中的一台补扣到现在；追平了、又欠着费的，欠费一起清（exec-10）。
//
// 以前扣上了也不清：有一小时没扣上标了欠费，客户当天就充值、之后每小时都在扣钱，宽限期满照样停机、保留期满删机。
// 只有追平了才清：只补上一部分（一轮最多补 maxCatchUpHours 小时、或者钱只够补几小时）就清的话，真欠费的一直不停机。
// 清欠费的前提和按量计费同一个：租户没有待付 / 逾期账单（见 clearInstanceOverdue）。
func billHourlyToNow(ctx context.Context, e hourlyInst, now time.Time) {
	if billOneHourly(ctx, e, now, maxCatchUpHours) && e.overdue {
		clearInstanceOverdue(ctx, e.tenantID, e.id)
	}
}

// settleOverdueHourly 欠着费的按小时机器，钱够了就马上补扣（每分钟的计费周期流转里调，exec-10）：
// 客户充值以后不用等到下一个整点才清欠费、恢复运行，也免得刚充完值就赶上 06:00 的欠费检查被停一次。
// 余额还不够付下一个小时的不去试：不然每分钟都打一条「余额不足」的日志。
func settleOverdueHourly(ctx context.Context, now time.Time) {
	list, err := loadHourly(ctx, `si.status = 1 AND si.billing_status IN ('overdue', 'grace_period')
		AND COALESCE(si.next_billing_at, si.purchased_at, NOW()) <= $1`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "hourly_billing: query overdue instances failed: %v", err)
		return
	}
	for _, e := range list {
		if next, _ := hourlyOwed(e, e.nextAt.Add(time.Hour)); tenantBalance(ctx, e.tenantID).LessThan(next) {
			continue
		}
		billHourlyToNow(ctx, e, now)
	}
	settleHourlySuspended(ctx, now)
}

// settleHourlySuspended 欠费的、已经停着的按小时机器：客户充值以后补扣停机以前用掉的小时，清欠费、恢复运行（exec-10）。
//
// 按小时的机器自己不出账单，也不能手动续费，以前停机以后再充值没有任何入口能恢复，只能等保留期满被终止。
//   - 只收停机那一刻以前用掉的小时；停机那几天没在跑，不收（恢复时把下一次扣费时间挪到现在，见 restoreOverdueOnce）；
//   - 余额要够付欠的小时、再加恢复以后的第一个小时才动手，不够的一分不扣：扣掉一半、机器还停着，客户更说不清；
//   - 恢复不恢复由 clearInstanceOverdue 定：租户还有没付的账单的先不恢复；管理员、流量、下游停的只清欠费、照旧停着。
func settleHourlySuspended(ctx context.Context, now time.Time) {
	list, err := loadHourly(ctx, `si.status = 2 AND si.suspended_at IS NOT NULL
		AND si.billing_status IN ('overdue', 'grace_period')`)
	if err != nil {
		hlog.CtxErrorf(ctx, "hourly_billing: query suspended instances failed: %v", err)
		return
	}
	for _, e := range list {
		owed, spent := hourlyOwed(e, e.suspendedAt)
		first := hourlyCharge(money.Parse(e.price), money.Parse(e.cap), money.Parse(spent[now.Format("2006-01")]))
		if tenantBalance(ctx, e.tenantID).LessThan(owed.Add(first)) {
			continue
		}
		if billOneHourly(ctx, e, e.suspendedAt.Add(-time.Microsecond), 0) {
			clearInstanceOverdue(ctx, e.tenantID, e.id)
		}
	}
}

// hourlyOwed 从下一个该扣的小时到 until（不含）一共该扣多少，和 billOneHourly 逐小时扣的同一个算法（含月封顶）；
// 另返回扣完以后的月累计。
func hourlyOwed(e hourlyInst, until time.Time) (decimal.Decimal, map[string]string) {
	price, capAmt := money.Parse(e.price), money.Parse(e.cap)
	total := decimal.Zero
	spent := map[string]string{}
	_ = sonic.Unmarshal([]byte(e.spentRaw), &spent)
	if !price.IsPositive() {
		return total, spent
	}
	for at := e.nextAt; at.Before(until); at = at.Add(time.Hour) {
		month := at.Format("2006-01")
		charge := money.Parse(money.Format4(hourlyCharge(price, capAmt, money.Parse(spent[month]))))
		spent = map[string]string{month: money.Format4(money.Parse(spent[month]).Add(charge))}
		total = total.Add(charge)
	}
	return total, spent
}

// hourlyCharge 本小时应扣金额：无封顶=全价；已达封顶=0；差额不足一小时=只收到封顶线。
func hourlyCharge(price, cap, monthSpent decimal.Decimal) decimal.Decimal {
	if !cap.IsPositive() {
		return price
	}
	remain := cap.Sub(monthSpent)
	if !remain.IsPositive() {
		return decimal.Zero
	}
	if remain.LessThan(price) {
		return remain
	}
	return price
}

// errHourlyMoved 这一小时已经被另一次运行扣过，或者这台刚换了状态（停机 / 终止）：这一笔连同扣款一起回滚。
var errHourlyMoved = errors.New("hourly_billing: billed or changed meanwhile")

// billOneHourly 按小时补扣单实例，直到下一个该扣的小时晚于 until；maxHours > 0 时最多补这么多小时（另受月封顶约束）。
// 返回有没有追平（下一个该扣的小时已经晚于 until）。
//
// 整点的小时计费和每分钟的补扣（settleOverdueHourly）可能撞在一起，一人拿一份旧快照：写回时要求扣费游标还是自己
// 读到的那个，对不上的连同扣款一起回滚，同一个小时不会扣两次。
func billOneHourly(ctx context.Context, e hourlyInst, until time.Time, maxHours int) bool {
	price := money.Parse(e.price)
	if !price.IsPositive() {
		// 免费/未配价：只推进游标，不扣费
		if e.status == 1 {
			_, _ = globals.DB.Pool.Exec(ctx, `
				UPDATE service_instances SET next_billing_at = $2, updated_at = NOW()
				WHERE id = $1`, e.id, until.Add(time.Hour))
		}
		return true
	}
	capAmt := money.Parse(e.cap) // 0/非法 = 不封顶

	spent := map[string]string{}
	_ = sonic.Unmarshal([]byte(e.spentRaw), &spent)

	hours, nextAt := 0, e.nextAt
	for !nextAt.After(until) && (maxHours <= 0 || hours < maxHours) {
		monthKey := nextAt.Format("2006-01")
		monthSpent := money.Parse(spent[monthKey])

		// 扣费金额先量化到 4 位（资产流水精度），累计值再按同一精度累加：
		// 累计值每小时截到 2 位会逐时漂移（价 0.1389 时 720 小时后累计记 100.80、
		// 实扣 100.00，封顶提前触发）。
		charge := money.Parse(money.Format4(hourlyCharge(price, capAmt, monthSpent)))

		newSpent := money.Format4(monthSpent.Add(charge))
		newNext := nextAt.Add(time.Hour)
		err := withTx(ctx, func(tx pgx.Tx) error {
			if charge.IsPositive() {
				desc := fmt.Sprintf("hourly billing si=%d @%s", e.id, nextAt.Format("2006-01-02 15:00"))
				if err := deductFromAccounts(ctx, tx, e.tenantID, charge, repo.TxRelatedUsage, e.id, desc); err != nil {
					return err
				}
			}
			// 只保留当月累计键，防 extra 无限膨胀
			tag, err := tx.Exec(ctx, `
				UPDATE service_instances
				SET next_billing_at = $2,
				    current_cycle_start = $3, current_cycle_end = $2,
				    extra = COALESCE(extra, '{}'::jsonb) ||
				            jsonb_build_object('hourly_spent', jsonb_build_object($4::text, $5::text)),
				    updated_at = NOW()
				WHERE id = $1 AND deleted_at IS NULL AND status = $6
				  AND COALESCE(next_billing_at, purchased_at, $3::timestamptz) = $3::timestamptz`,
				e.id, newNext, nextAt, monthKey, newSpent, e.status)
			if err == nil && tag.RowsAffected() == 0 {
				return errHourlyMoved
			}
			return err
		})
		switch {
		case errors.Is(err, errHourlyMoved):
			hlog.CtxInfof(ctx, "hourly_billing: si=%d @%s 已被另一次运行扣过、或状态刚变过，这一轮不再扣", e.id, nextAt.Format("2006-01-02 15:00"))
			return false
		case err == errInsufficientBalance:
			if e.status == 1 {
				hlog.CtxWarnf(ctx, "hourly_billing: si=%d tenant=%d insufficient balance, enter overdue", e.id, e.tenantID)
				markHourlyOverdue(ctx, e.id, nextAt)
			}
			return false
		case err != nil:
			hlog.CtxErrorf(ctx, "hourly_billing: si=%d charge failed: %v", e.id, err)
			return false
		}
		spent = map[string]string{monthKey: newSpent}
		nextAt = newNext
		hours++
	}
	if hours > 0 {
		hlog.CtxInfof(ctx, "hourly_billing: si=%d charged %d hour(s), month spent=%v", e.id, hours, spent)
	}
	return nextAt.After(until)
}
