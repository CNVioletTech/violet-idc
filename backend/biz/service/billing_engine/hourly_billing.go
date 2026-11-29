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
//   - 余额不足 → markInstanceOverdue，进入既有欠费状态机（宽限→停机→终止）。
//   - 月累计记在实例 extra.hourly_spent = {"2026-08": "123.45"}，只保留当月键。
package billing_engine

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// maxCatchUpHours 单实例单次任务最多补扣的小时数。
const maxCatchUpHours = 72

// runHourlyBilling 每小时任务入口。
func runHourlyBilling(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.tenant_id, si.product_id,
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
		  AND si.status = 1 AND si.deleted_at IS NULL
		  AND COALESCE(si.next_billing_at, si.purchased_at, NOW()) <= $1
		ORDER BY si.id`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "hourly_billing: query instances failed: %v", err)
		return
	}
	type inst struct {
		id, tenantID, productID int64
		price                   string
		nextAt                  time.Time
		spentRaw                string
		cap                     string
	}
	var list []inst
	for rows.Next() {
		var e inst
		if err := rows.Scan(&e.id, &e.tenantID, &e.productID, &e.price, &e.nextAt, &e.spentRaw, &e.cap); err == nil {
			list = append(list, e)
		}
	}
	rows.Close()

	for _, e := range list {
		billOneHourly(ctx, e.id, e.tenantID, e.price, e.cap, e.spentRaw, e.nextAt, now)
	}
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

// billOneHourly 按小时补扣单实例直到追上 now（受 maxCatchUpHours 与月封顶约束）。
func billOneHourly(ctx context.Context, siID, tenantID int64, priceStr, capStr, spentRaw string, nextAt, now time.Time) {
	price := money.Parse(priceStr)
	if !price.IsPositive() {
		// 免费/未配价：只推进游标，不扣费
		_, _ = globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances SET next_billing_at = $2, updated_at = NOW()
			WHERE id = $1`, siID, now.Add(time.Hour))
		return
	}
	capAmt := money.Parse(capStr) // 0/非法 = 不封顶

	spent := map[string]string{}
	_ = sonic.Unmarshal([]byte(spentRaw), &spent)

	hours := 0
	for !nextAt.After(now) && hours < maxCatchUpHours {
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
				desc := fmt.Sprintf("hourly billing si=%d @%s", siID, nextAt.Format("2006-01-02 15:00"))
				if err := deductFromAccounts(ctx, tx, tenantID, charge, repo.TxRelatedUsage, siID, desc); err != nil {
					return err
				}
			}
			// 只保留当月累计键，防 extra 无限膨胀
			_, err := tx.Exec(ctx, `
				UPDATE service_instances
				SET next_billing_at = $2,
				    current_cycle_start = $3, current_cycle_end = $2,
				    extra = COALESCE(extra, '{}'::jsonb) ||
				            jsonb_build_object('hourly_spent', jsonb_build_object($4::text, $5::text)),
				    updated_at = NOW()
				WHERE id = $1 AND deleted_at IS NULL`, siID, newNext, nextAt, monthKey, newSpent)
			return err
		})
		if err == errInsufficientBalance {
			hlog.CtxWarnf(ctx, "hourly_billing: si=%d tenant=%d insufficient balance, enter overdue", siID, tenantID)
			markInstanceOverdue(ctx, siID)
			return
		}
		if err != nil {
			hlog.CtxErrorf(ctx, "hourly_billing: si=%d charge failed: %v", siID, err)
			return
		}
		spent = map[string]string{monthKey: newSpent}
		nextAt = newNext
		hours++
	}
	if hours > 0 {
		hlog.CtxInfof(ctx, "hourly_billing: si=%d charged %d hour(s), month spent=%v", siID, hours, spent)
	}
}
