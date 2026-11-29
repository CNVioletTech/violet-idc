// 提现单仓储（人工维护）
//
// 补齐 docs/finance-ledger.md §5 记载的结构性缺口：此前只有「申请（冻结）」一步，
// 没有放款/驳回/解冻的任何代码路径，钱卡死在 frozen_amount 里而 TR 已记平台出款。
//
// 资金口径（三个状态，改这里前先读 entity/withdrawal.entity.go 顶部注释与 finance-ledger）：
//
//	申请   status=0  balance -= amt, frozen_amount += amt; AT debit(正); TR withdraw(负)
//	放款   status=1  frozen_amount -= amt;                  不写 AT(余额未变); 不重复写 TR
//	驳回   status=2  frozen_amount -= amt, balance += amt;  AT credit(正); TR withdraw(正) 冲销
//
// 驳回写一条正数 withdraw TR 冲销申请时那条负数，净额归零——被驳回的提现对平台
// 不产生资金变动，三表对账（docs/finance_reconcile.sql）保持平衡。

package repo

import (
	"context"
	"errors"
	"fmt"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 提现单状态
const (
	WithdrawalStatusPending  int16 = 0 // 待审核
	WithdrawalStatusPaid     int16 = 1 // 已放款
	WithdrawalStatusRejected int16 = 2 // 已驳回
)

// 简易状态码（与 pkg/code/asset.go 数值保持同步以避免循环导入，
// 同 payment_repo 的 repoCodeXxx 约定）
const (
	repoCodeWithdrawNotFound         = 60640
	repoCodeWithdrawAlreadyProcessed = 60641
	repoCodeWithdrawApproveFailed    = 60642
	repoCodeWithdrawRejectFailed     = 60643
)

var (
	errWithdrawalNotFound  = errors.New("withdrawal not found")
	errWithdrawalProcessed = errors.New("withdrawal already processed")
)

// CreateWithdrawalTx 在调用方事务内创建提现单（与冻结余额同事务）。
func CreateWithdrawalTx(ctx context.Context, tx pgx.Tx, w *entity.Withdrawal) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO withdrawals (tenant_id, withdraw_no, asset_account_id, amount, method,
		                         account_holder, account_no, status, remark, created_at, updated_at)
		VALUES ($1, $2, $3, $4::numeric, $5, $6, $7, $8, $9, NOW(), NOW())
		RETURNING id`,
		w.TenantId, w.WithdrawNo, w.AssetAccountId, w.Amount, w.Method,
		nullIfEmptyText(string(w.AccountHolder)), nullIfEmptyText(string(w.AccountNo)),
		WithdrawalStatusPending, nullIfEmptyText(string(w.Remark)),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert withdrawal: %w", err)
	}
	return id, nil
}

func nullIfEmptyText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// AdminApproveWithdrawal 管理端确认放款：只解冻 frozen_amount，余额不再变动
// （申请时已扣），因此不写 AT；TR 在申请时已记一条负数，此处不重复写。
// payoutRef 为银行/渠道回执号，便于对账追溯。
func AdminApproveWithdrawal(ctx context.Context, id, operatorID int64, payoutRef, note string) int {
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		w, err := lockWithdrawal(ctx, tx, id)
		if err != nil {
			return err
		}
		// 解冻：钱真正付出去了，frozen_amount 减少，balance 保持不变
		tag, err := tx.Exec(ctx, `
			UPDATE asset_accounts
			SET frozen_amount = frozen_amount - $1::numeric, updated_at = NOW()
			WHERE id = $2 AND frozen_amount >= $1::numeric`, w.amount, w.accountID)
		if err != nil {
			return fmt.Errorf("unfreeze on payout: %w", err)
		}
		if tag.RowsAffected() != 1 {
			// 冻结额不足以覆盖本单：数据异常，拒绝放款而不是把 frozen 扣成负数
			return fmt.Errorf("frozen_amount insufficient for withdrawal %d", id)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE withdrawals
			SET status = $2, approved_by = $3, approved_at = NOW(),
			    payout_ref = $4, review_note = $5, updated_at = NOW()
			WHERE id = $1 AND status = $6`,
			id, WithdrawalStatusPaid, nullableInt64(operatorID),
			nullIfEmptyText(payoutRef), nullIfEmptyText(note), WithdrawalStatusPending); err != nil {
			return fmt.Errorf("update withdrawal to paid: %w", err)
		}
		return nil
	})
	return mapWithdrawalErr(err, repoCodeWithdrawApproveFailed)
}

// AdminRejectWithdrawal 管理端驳回：解冻并把钱原路退回余额，
// 同时写 AT(credit) 与一条正数 withdraw TR 冲销申请时的负数（净额归零）。
func AdminRejectWithdrawal(ctx context.Context, id, operatorID int64, note string) int {
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		w, err := lockWithdrawal(ctx, tx, id)
		if err != nil {
			return err
		}
		// 解冻并退回余额；balance_before/after 取自 RETURNING，与实际改动严格一致
		var before, after string
		if err := tx.QueryRow(ctx, `
			UPDATE asset_accounts
			SET balance = balance + $1::numeric,
			    frozen_amount = frozen_amount - $1::numeric,
			    updated_at = NOW()
			WHERE id = $2 AND frozen_amount >= $1::numeric
			RETURNING (balance - $1::numeric)::text, balance::text`,
			w.amount, w.accountID).Scan(&before, &after); err != nil {
			if err == pgx.ErrNoRows {
				return fmt.Errorf("frozen_amount insufficient for withdrawal %d", id)
			}
			return fmt.Errorf("unfreeze on reject: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO asset_transactions
			  (account_id, type, amount, balance_before, balance_after,
			   related_type, related_id, description, operator_id, created_at)
			VALUES ($1, 'credit', $2::numeric, $3::numeric, $4::numeric, 'withdraw', $5, $6, $7, NOW())`,
			w.accountID, w.amount, before, after, id,
			fmt.Sprintf("提现驳回退回 %s", w.no), nullableInt64(operatorID)); err != nil {
			return fmt.Errorf("insert reject credit transaction: %w", err)
		}
		// 冲销 TR：申请时记了 -amount（平台出款），驳回记 +amount，净额归零
		if err := InsertTxRecord(ctx, tx, &TxRecord{
			TenantId:       w.tenantID,
			Type:           TxRecordTypeWithdraw,
			Amount:         money.Normalize(w.amount),
			AssetAccountId: w.accountID,
			RelatedType:    TxRelatedAssetAccount,
			RelatedId:      w.accountID,
			Description:    fmt.Sprintf("提现驳回冲销 %s: %s", w.no, note),
			OperatorId:     operatorID,
		}); err != nil {
			return fmt.Errorf("insert tr_withdraw_reversal: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE withdrawals
			SET status = $2, approved_by = $3, approved_at = NOW(),
			    review_note = $4, updated_at = NOW()
			WHERE id = $1 AND status = $5`,
			id, WithdrawalStatusRejected, nullableInt64(operatorID),
			nullIfEmptyText(note), WithdrawalStatusPending); err != nil {
			return fmt.Errorf("update withdrawal to rejected: %w", err)
		}
		return nil
	})
	return mapWithdrawalErr(err, repoCodeWithdrawRejectFailed)
}

type lockedWithdrawal struct {
	tenantID  int64
	accountID int64
	amount    string
	no        string
}

// lockWithdrawal 锁定提现单并校验其仍处于待审核状态（幂等闸门：
// 并发/重复审批只有一个能通过，其余拿到 errWithdrawalProcessed）。
func lockWithdrawal(ctx context.Context, tx pgx.Tx, id int64) (*lockedWithdrawal, error) {
	var (
		w      lockedWithdrawal
		status int16
	)
	if err := tx.QueryRow(ctx, `
		SELECT tenant_id, asset_account_id, amount::numeric::text, withdraw_no, status
		FROM withdrawals WHERE id = $1 FOR UPDATE`, id).
		Scan(&w.tenantID, &w.accountID, &w.amount, &w.no, &status); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errWithdrawalNotFound
		}
		return nil, fmt.Errorf("lock withdrawal: %w", err)
	}
	if status != WithdrawalStatusPending {
		return nil, errWithdrawalProcessed
	}
	return &w, nil
}

func mapWithdrawalErr(err error, failCode int) int {
	switch {
	case err == nil:
		return repoCodeSuccess
	case errors.Is(err, errWithdrawalNotFound):
		return repoCodeWithdrawNotFound
	case errors.Is(err, errWithdrawalProcessed):
		return repoCodeWithdrawAlreadyProcessed
	default:
		return failCode
	}
}

// ListWithdrawalReq 提现单列表查询条件
type ListWithdrawalReq struct {
	TenantId  *int64
	Status    *int16
	StartTime *string
	EndTime   *string
	Page      int32
	Limit     int32
}

// ListWithdrawalResp 提现单列表结果
type ListWithdrawalResp struct {
	List  []entity.Withdrawal
	Count int64
}

// ListWithdrawal 分页查询提现单（管理端/用户端共用，用户端由调用方强制传 TenantId）
func ListWithdrawal(ctx context.Context, req *ListWithdrawalReq) *ListWithdrawalResp {
	empty := &ListWithdrawalResp{List: []entity.Withdrawal{}, Count: 0}
	if req == nil {
		return empty
	}
	where := "WHERE 1=1"
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where += fmt.Sprintf(" AND %s $%d", cond, len(args))
	}
	if req.TenantId != nil {
		add("tenant_id =", *req.TenantId)
	}
	if req.Status != nil {
		add("status =", *req.Status)
	}
	if req.StartTime != nil && *req.StartTime != "" {
		add("created_at >=", *req.StartTime)
	}
	if req.EndTime != nil && *req.EndTime != "" {
		add("created_at <=", *req.EndTime)
	}

	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM withdrawals "+where, args...).Scan(&total); err != nil {
		return empty
	}
	page, limit := normalizePage(req.Page, req.Limit)
	rows, err := globals.DB.Pool.Query(ctx,
		fmt.Sprintf(`SELECT id, tenant_id, withdraw_no, asset_account_id, amount::numeric::text,
		        method, COALESCE(account_holder,''), COALESCE(account_no,''), status,
		        COALESCE(remark,''), COALESCE(approved_by,0), COALESCE(review_note,''),
		        COALESCE(payout_ref,''), created_at, updated_at
		 FROM withdrawals %s ORDER BY id DESC LIMIT %d OFFSET %d`,
			where, limit, int64(page-1)*int64(limit)), args...)
	if err != nil {
		return &ListWithdrawalResp{List: []entity.Withdrawal{}, Count: total}
	}
	defer rows.Close()

	list := []entity.Withdrawal{}
	for rows.Next() {
		var (
			w                                    entity.Withdrawal
			holder, accountNo, remark, note, ref string
			approvedBy                           int64
		)
		if err := rows.Scan(&w.Id, &w.TenantId, &w.WithdrawNo, &w.AssetAccountId, &w.Amount,
			&w.Method, &holder, &accountNo, &w.Status, &remark, &approvedBy, &note, &ref,
			&w.CreatedAt, &w.UpdatedAt); err != nil {
			continue
		}
		w.AccountHolder, w.AccountNo, w.Remark = zeronull.Text(holder), zeronull.Text(accountNo), zeronull.Text(remark)
		w.ReviewNote, w.PayoutRef = zeronull.Text(note), zeronull.Text(ref)
		w.ApprovedBy = zeronull.Int8(approvedBy)
		list = append(list, w)
	}
	return &ListWithdrawalResp{List: list, Count: total}
}
