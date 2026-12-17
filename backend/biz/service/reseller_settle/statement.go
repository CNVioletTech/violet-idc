// Package reseller_settle 代理商月结对账单。
//
// 只对结算模式为 credit 的代理商出账单：预付模式先充值后进货，
// 余额扣完就下不了单，本来就不欠钱，没有对账的必要。
//
// 账单不产生新的记账事实——金额一律从 asset_transactions 汇总。
// 授信扣款走的就是那套流水（见 order_service.overdraftCash），
// 另起一套账的话对账时两边一定对不上。
package reseller_settle

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GenerateForPeriod 为 now 所在月的**上一个**自然月生成对账单。
//
// 幂等：(tenant_id, period) 上有唯一索引，重跑只更新不新增。
// 已结清（status=2）的账单不再覆盖——那是已经收过钱的凭据。
func GenerateForPeriod(ctx context.Context, now time.Time) (int, error) {
	end := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return generate(ctx, end.AddDate(0, -1, 0), end)
}

// GenerateForMonth 为指定账期（如 "2026-08"）生成对账单。
// 供运营补跑历史账期用——定时任务失败、或者账期内的数据做过订正时。
func GenerateForMonth(ctx context.Context, period string) (int, error) {
	start, err := time.ParseInLocation("2006-01", period, time.Local)
	if err != nil {
		return 0, fmt.Errorf("账期格式应为 2006-01: %w", err)
	}
	return generate(ctx, start, start.AddDate(0, 1, 0))
}

func generate(ctx context.Context, start, end time.Time) (int, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, nil
	}
	period := start.Format("2006-01")

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT r.tenant_id FROM resellers r
		WHERE r.status = 2 AND r.settle_mode = 'credit'`)
	if err != nil {
		return 0, err
	}
	tenants := []int64{}
	for rows.Next() {
		var tid int64
		if err := rows.Scan(&tid); err == nil {
			tenants = append(tenants, tid)
		}
	}
	rows.Close()

	n := 0
	for _, tid := range tenants {
		if err := generateOne(ctx, tid, period, start, end); err != nil {
			hlog.CtxWarnf(ctx, "[SETTLE] 生成对账单失败 tenant=%d period=%s: %v", tid, period, err)
			continue
		}
		n++
	}
	return n, nil
}

// balanceAt 取某时点该租户全部现金账户的余额合计：每个账户在 at 之前的
// **最后一条** asset_transactions 的 balance_after 之和。
//
// 不能读 asset_accounts.balance —— 那是「现在」的余额，与账期无关：
// 补跑多个历史账期时每张账单的 payable_amount 都会等于今天的欠款，
// 同一笔债被开成 N 张待收账单；代理商还款后补跑历史账期又会变成 0 欠款。
func balanceAt(ctx context.Context, tenantID int64, at time.Time) (string, error) {
	var s string
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(x.balance_after), 0)::text FROM (
			SELECT DISTINCT ON (t.account_id) t.balance_after
			FROM asset_transactions t
			JOIN asset_accounts a ON a.id = t.account_id AND a.tenant_id = $1 AND a.type = 'cash'
			WHERE t.created_at < $2
			ORDER BY t.account_id, t.created_at DESC, t.id DESC
		) x`, tenantID, at).Scan(&s)
	return s, err
}

func generateOne(ctx context.Context, tenantID int64, period string, start, end time.Time) error {
	// 期内发生额：只看现金账户，赠送余额不参与结算。
	//
	// 方向一律按 balance_before/balance_after 判，不按 type FILTER：
	//   - adjust（管理员调账）与 commission（佣金结算/冲回）同样改了余额，
	//     按 type 白名单会把它们整个漏掉，反推出的期初余额就是错的；
	//   - 充值退款扣减写的 debit 用的是**负数** amount（finance-ledger §3.2），
	//     直接 SUM(amount) 会把消费额冲小。
	// 提现（related_type='withdraw'）虽然减余额，但不是消费，单独排除在消费额之外。
	var consumed, recharged string
	var orderCount int32
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT
		  COALESCE(SUM(t.balance_before - t.balance_after)
		           FILTER (WHERE t.balance_after < t.balance_before
		                     AND COALESCE(t.related_type, '') <> 'withdraw'), 0)::text,
		  COALESCE(SUM(t.balance_after - t.balance_before)
		           FILTER (WHERE t.balance_after > t.balance_before), 0)::text,
		  COUNT(*) FILTER (WHERE t.balance_after < t.balance_before AND t.related_type = 'order')
		FROM asset_transactions t
		JOIN asset_accounts a ON a.id = t.account_id AND a.tenant_id = $1 AND a.type = 'cash'
		WHERE t.created_at >= $2 AND t.created_at < $3`,
		tenantID, start, end).Scan(&consumed, &recharged, &orderCount); err != nil {
		return err
	}

	// 期初/期末余额都取账期端点时刻的余额快照（流水最后一条 balance_after），
	// 不再用「当前余额反推期初」——账期参数必须同时作用于发生额和余额。
	opening, err := balanceAt(ctx, tenantID, start)
	if err != nil {
		return err
	}
	closing, err := balanceAt(ctx, tenantID, end)
	if err != nil {
		return err
	}

	// 应结金额：期末为负即欠款，取绝对值；不欠则为 0
	payable := "0.00"
	if money.Cmp(closing, "0") < 0 {
		payable = money.Sub("0", closing)
	}

	statementNo := fmt.Sprintf("ST%s%06d", start.Format("200601"), tenantID)
	_, err = globals.DB.Pool.Exec(ctx, `
		INSERT INTO reseller_statements
		  (statement_no, tenant_id, period, period_start, period_end,
		   opening_balance, consumed_amount, recharged_amount, closing_balance,
		   payable_amount, order_count, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6::numeric, $7::numeric, $8::numeric, $9::numeric,
		        $10::numeric, $11, 1, NOW(), NOW())
		ON CONFLICT (tenant_id, period) DO UPDATE SET
		  opening_balance  = EXCLUDED.opening_balance,
		  consumed_amount  = EXCLUDED.consumed_amount,
		  recharged_amount = EXCLUDED.recharged_amount,
		  closing_balance  = EXCLUDED.closing_balance,
		  payable_amount   = EXCLUDED.payable_amount,
		  order_count      = EXCLUDED.order_count,
		  updated_at       = NOW()
		WHERE reseller_statements.status <> 2`,
		statementNo, tenantID, period, start, end,
		opening, consumed, recharged, closing, payable, orderCount)
	return err
}

// MarkSettled 标记账单已结清（代理商付款到账后由管理端调用）。
//
// 不在这里改余额：还款走正常的充值流程写 asset_transactions，
// 账单只是那笔充值的凭据，两者分开才对得上账。
func MarkSettled(ctx context.Context, id int64) error {
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE reseller_statements
		SET status = 2, settled_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND status = 1`, id)
	return err
}
