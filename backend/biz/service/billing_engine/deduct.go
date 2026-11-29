package billing_engine

import (
	"context"
	"fmt"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// errInsufficientBalance 余额不足（调用方据此进入欠费流程）
var errInsufficientBalance = fmt.Errorf("insufficient balance")

// deductFromAccounts 在事务内按优先级从租户资产账户扣款并写流水。
//
// 扣费优先级与 billing_aggregate_repo.PayInvoice 一致：priority ASC
// （gift_balance > cash_balance > credit，architecture §6.8 + §4.4）。
// 总余额不足时返回 errInsufficientBalance，不做部分扣款。
func deductFromAccounts(ctx context.Context, tx pgx.Tx, tenantID int64, amount decimal.Decimal, relatedType string, relatedID int64, desc string) error {
	if !amount.IsPositive() {
		return nil
	}

	rows, err := tx.Query(ctx,
		`SELECT id, balance::numeric::text FROM asset_accounts
		 WHERE tenant_id = $1 AND status = 1
		 ORDER BY priority ASC, id ASC FOR UPDATE`, tenantID)
	if err != nil {
		return err
	}
	type acc struct {
		id      int64
		balance decimal.Decimal
	}
	var (
		accs  []acc
		total = decimal.Zero
	)
	for rows.Next() {
		var (
			a          acc
			balanceStr string
		)
		if err := rows.Scan(&a.id, &balanceStr); err != nil {
			rows.Close()
			return err
		}
		a.balance = money.Parse(balanceStr)
		total = total.Add(a.balance)
		accs = append(accs, a)
	}
	rows.Close()

	if total.LessThan(amount) {
		return errInsufficientBalance
	}

	remaining := amount
	// 扣费可能跨多个账户（gift → cash → credit），但对平台而言这是**一次**资金事件，
	// 所以 transaction_records 只写一条汇总；asset_account_id 记第一个被扣的账户，
	// 逐账户明细由 asset_transactions 承载。
	var firstAccountID int64
	for _, a := range accs {
		if !remaining.IsPositive() {
			break
		}
		take := a.balance
		if take.GreaterThan(remaining) {
			take = remaining
		}
		if !take.IsPositive() {
			continue
		}
		balAfter := a.balance.Sub(take)
		if firstAccountID == 0 {
			firstAccountID = a.id
		}
		if _, err := tx.Exec(ctx,
			`UPDATE asset_accounts
			 SET balance = $1, total_consumed = COALESCE(total_consumed, 0) + $2, updated_at = NOW()
			 WHERE id = $3`,
			money.Format4(balAfter), money.Format4(take), a.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO asset_transactions
			   (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, created_at)
			 VALUES ($1, 'debit', $2, $3, $4, $5, $6, $7, NOW())`,
			a.id, money.Format4(take), money.Format4(a.balance), money.Format4(balAfter),
			relatedType, relatedID, desc); err != nil {
			return err
		}
		remaining = remaining.Sub(take)
	}
	if remaining.IsPositive() {
		return errInsufficientBalance
	}

	// 交易流水：按量扣费此前只写 asset_transactions，TR 的 'deduct' 类型定义了却
	// 没有任何写入方 —— 平台这部分收入在管理端「交易流水」页和对账里凭空消失
	// （finance-ledger §5 缺口 2）。平台现金视角：扣费是平台确认收入，记正数。
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId: tenantID,
		Type:     repo.TxRecordTypeDeduct,
		// 与 asset_transactions 同精度（4 位）：小时价天生是 4 位量级
		// （月封顶 100 元 ÷ 720h ≈ 0.1389），TR 记 2 位、余额实扣 4 位，
		// 差额方向固定，make reconcile 的收入口径与余额链会长期对不上。
		Amount:         money.Format4(amount),
		AssetAccountId: firstAccountID,
		RelatedType:    relatedType,
		RelatedId:      relatedID,
		Description:    desc,
	}); err != nil {
		return err
	}
	return nil
}

// tenantBalance 查询租户可用总余额
func tenantBalance(ctx context.Context, tenantID int64) decimal.Decimal {
	var s string
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(balance::numeric),0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, tenantID)
	if err := row.Scan(&s); err != nil {
		return decimal.Zero
	}
	return money.Parse(s)
}
