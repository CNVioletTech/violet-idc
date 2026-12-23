package billing_engine

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// usageGroup 一个实例待计费的用量聚合
type usageGroup struct {
	serviceInstanceID int64
	tenantID          int64
	productID         int64
	metrics           []usageMetric
}

type usageMetric struct {
	metricName string
	quantity   decimal.Decimal
	unit       string
	recordIDs  []int64
}

// collectUnbilledUsage 聚合截至 before 的未计费用量（按实例+指标 SUM）。
// 用量聚合在此处按查询完成（见包注释），不改写原始记录。
func collectUnbilledUsage(ctx context.Context, before time.Time) []*usageGroup {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT ur.service_instance_id, si.tenant_id, si.product_id, ur.metric_name,
		       COALESCE(SUM(ur.metric_value::numeric),0)::text,
		       COALESCE(MAX(ur.unit), ''),
		       ARRAY_AGG(ur.id)
		FROM usage_records ur
		JOIN service_instances si ON si.id = ur.service_instance_id
		WHERE ur.billed = false AND ur.billing_period_end <= $1
		  AND si.deleted_at IS NULL
		GROUP BY ur.service_instance_id, si.tenant_id, si.product_id, ur.metric_name
		ORDER BY ur.service_instance_id`, before)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing engine: collect unbilled usage failed: %v", err)
		return nil
	}
	defer rows.Close()

	byInstance := map[int64]*usageGroup{}
	var order []int64
	for rows.Next() {
		var (
			siID, tenantID, productID int64
			metric, qtyStr, unit      string
			ids                       []int64
		)
		if err := rows.Scan(&siID, &tenantID, &productID, &metric, &qtyStr, &unit, &ids); err != nil {
			hlog.CtxErrorf(ctx, "billing engine: scan usage group failed: %v", err)
			continue
		}
		g, ok := byInstance[siID]
		if !ok {
			g = &usageGroup{serviceInstanceID: siID, tenantID: tenantID, productID: productID}
			byInstance[siID] = g
			order = append(order, siID)
		}
		g.metrics = append(g.metrics, usageMetric{
			metricName: metric,
			quantity:   money.Parse(qtyStr),
			unit:       unit,
			recordIDs:  ids,
		})
	}

	groups := make([]*usageGroup, 0, len(order))
	for _, id := range order {
		groups = append(groups, byInstance[id])
	}
	return groups
}

// runMeteredBilling 按量实时扣费 (architecture §5.5，仅 realtime 模式)：
// 聚合未计费用量 → 计价 → 事务内扣资产账户 + 写流水 + 置 billed=true；
// 余额不足 → 实例进入欠费流程 (billing_status=overdue)。
func runMeteredBilling(ctx context.Context, cfg *config.BillingConfig) {
	groups := collectUnbilledUsage(ctx, time.Now())
	for _, g := range groups {
		total := decimal.Zero
		var allIDs []int64
		for _, m := range g.metrics {
			amount, _ := priceMetric(ctx, g.productID, m.metricName, m.quantity)
			total = total.Add(amount)
			allIDs = append(allIDs, m.recordIDs...)
		}
		if len(allIDs) == 0 {
			continue
		}

		err := withTx(ctx, func(tx pgx.Tx) error {
			if total.IsPositive() {
				desc := fmt.Sprintf("metered billing service_instance %d", g.serviceInstanceID)
				if err := deductFromAccounts(ctx, tx, g.tenantID, total, repo.TxRelatedUsage, g.serviceInstanceID, desc); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(ctx,
				`UPDATE usage_records SET billed = true WHERE id = ANY($1) AND billed = false`, allIDs)
			if err != nil {
				return err
			}
			if int(tag.RowsAffected()) != len(allIDs) {
				// 已被并发运行扣费（advisory lock 之外的兜底）：回滚，避免重复扣费
				return fmt.Errorf("usage records already billed concurrently (want %d, marked %d)",
					len(allIDs), tag.RowsAffected())
			}
			return nil
		})
		switch {
		case err == nil:
			// realtime 模式无账单，扣费成功即代表该实例已结清 → 清除欠费状态，
			// 否则充值后即便扣费成功，实例仍被 overdue 状态机推进到暂停/终止。
			clearInstanceOverdue(ctx, g.tenantID, g.serviceInstanceID)
			if total.IsPositive() {
				hlog.CtxInfof(ctx, "metered_billing: si=%d tenant=%d charged=%s records=%d",
					g.serviceInstanceID, g.tenantID, money.Format(total), len(allIDs))
			}
		case err == errInsufficientBalance:
			hlog.CtxWarnf(ctx, "metered_billing: si=%d tenant=%d insufficient balance (need=%s), enter overdue",
				g.serviceInstanceID, g.tenantID, money.Format(total))
			markInstanceOverdue(ctx, g.serviceInstanceID)
		default:
			hlog.CtxErrorf(ctx, "metered_billing: si=%d failed: %v", g.serviceInstanceID, err)
		}
	}
}

// withTx 简单事务包装：fn 返回错误则回滚
func withTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// clearInstanceOverdue 单实例欠费恢复（realtime 按量计费扣费成功、按小时计费补扣追平以后调用）。
//
// 前置条件与 RestoreTenantInstances 完全一致：**该租户已无待付/逾期账单**。
// 原来这里无条件恢复，于是 METERED_MODE=realtime 下只要再上报一条哪怕 0 元的用量，
// 被逾期账单停掉的实例下一轮就被拉回 running，欠费状态机被抹掉、宽限期重新计时。
// 幂等，只动 overdue/grace_period 的实例。
func clearInstanceOverdue(ctx context.Context, tenantID, serviceInstanceID int64) {
	var remaining int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM invoices WHERE tenant_id = $1 AND status IN (0, 2)`,
		tenantID).Scan(&remaining); err != nil || remaining > 0 {
		return
	}
	resumed, err := restoreOverdueInstances(ctx, `si.id = $1`, serviceInstanceID)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing engine: clear overdue si=%d failed: %v", serviceInstanceID, err)
		return
	}
	// 从欠费暂停拉回运行中的，上游也要解除暂停（与 RestoreTenantInstances 同一口径）
	unsuspendResumed(ctx, resumed)
}

// markInstanceOverdue 实例进入欠费状态；首次记录 overdue_since 供状态机推进。
// 起因记 usage（R2c，见 repo.OverdueCauseSetSQL）：付了续费单不清，扣上了（且租户没有没付的账单）才清。
func markInstanceOverdue(ctx context.Context, serviceInstanceID int64) {
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET billing_status = 'overdue',
		    extra = `+repo.OverdueCauseSetSQL(`jsonb_set(COALESCE(extra, '{}'::jsonb), '{overdue_since}',
		                      COALESCE(extra->'overdue_since', to_jsonb(NOW())))`, repo.OverdueCauseUsage)+`,
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, serviceInstanceID)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing engine: mark overdue si=%d failed: %v", serviceInstanceID, err)
	}
}

// markHourlyOverdue 按小时扣不上：同 markInstanceOverdue，另外要求这台还在运行、扣费游标还停在没扣上的那个小时。
// 两次运行撞在一起、余额只够扣一次时，输的那次扣不上，但这个小时其实已经被另一次扣掉了，不能标欠费。
func markHourlyOverdue(ctx context.Context, serviceInstanceID int64, hour time.Time) {
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET billing_status = 'overdue',
		    extra = `+repo.OverdueCauseSetSQL(`jsonb_set(COALESCE(extra, '{}'::jsonb), '{overdue_since}',
		                      COALESCE(extra->'overdue_since', to_jsonb(NOW())))`, repo.OverdueCauseUsage)+`,
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND status = 1
		  AND COALESCE(next_billing_at, purchased_at, $2::timestamptz) = $2::timestamptz`, serviceInstanceID, hour)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing engine: mark overdue si=%d failed: %v", serviceInstanceID, err)
	}
}
