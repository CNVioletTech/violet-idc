package repo

import (
	"context"
	"fmt"

	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 余额付的钱退回哪个账户（pay-07）。赠送余额不能提现，退进现金账户就成了能提现的钱，所以要原路退。

// RefundExtraBalanceUnsure refunds.extra 的键：查不到当初扣的是赠送还是现金，先整笔退到了赠送这类不能提现的余额，要管理员核对。
const RefundExtraBalanceUnsure = "balance_unsure"

// balanceRefund 一笔退回余额的退款。
type balanceRefund struct {
	tenantID   int64
	relType    string // 原单据：order 订单 / invoice 账单
	relID      int64
	paymentID  int64
	paymentNo  string
	paymentAmt string
	amount     string // 这次退多少
	refundID   int64
	refundNo   string
	operatorID int64
}

// payShare 付这张支付单时从一个账户扣了多少。
type payShare struct {
	accountID int64
	cash      bool
	amount    decimal.Decimal
	refunded  decimal.Decimal // 这张支付单以前的退款里，已经退给这个账户的
}

// refundToOriginalAccounts 把余额支付的退款按当初扣款的账户原路退回，保住赠送、现金的区分。
// 分几次退的，按「累计该退多少」减去已经退过的算，每次不差比例、退完一分不差。
//
// 查不到当初怎么扣的（老数据，扣款流水没有或对不上）：客户从来只有现金账户，就是现金付的，退现金；
// 有赠送这类账户的，分不清就先整笔退到那里（不能提现），unsure 回 true，由调用方提示管理员核对后调账。
func refundToOriginalAccounts(ctx context.Context, tx pgx.Tx, r balanceRefund) (unsure bool, err error) {
	// 先把客户的账户按付款扣钱的顺序（priority, id）锁好：下面是先给赠送的加、后给现金的加，和付款的顺序不一定一样，
	// 边加边锁会和同时发生的付款互相卡住。
	if _, err := tx.Exec(ctx, `SELECT 1 FROM asset_accounts WHERE tenant_id = $1 ORDER BY priority ASC, id ASC FOR UPDATE`, r.tenantID); err != nil {
		return false, fmt.Errorf("lock asset accounts of tenant %d: %w", r.tenantID, err)
	}
	shares, err := loadPayShares(ctx, tx, r)
	if err != nil {
		return false, err
	}
	desc := fmt.Sprintf("退款原路退回: refund_no=%s", r.refundNo)
	if len(shares) == 0 {
		acct, cash, err := refundFallbackAccount(ctx, tx, r.tenantID)
		if err != nil {
			return false, err
		}
		hlog.CtxWarnf(ctx, "[ALERT] refund %d: %s %d 的支付单 %s 查不到当初从哪个余额账户扣的，整笔退到账户 %d（现金=%v）",
			r.refundID, r.relType, r.relID, r.paymentNo, acct, cash)
		if acct == 0 {
			return false, creditRefundToCash(ctx, tx, r.tenantID, r.amount, r.refundID, r.refundNo, r.operatorID)
		}
		return !cash, creditRefundAccount(ctx, tx, acct, r.amount, r.refundID, r.refundNo, r.operatorID, desc)
	}

	paid, before := decimal.Zero, decimal.Zero
	for _, s := range shares {
		paid, before = paid.Add(s.amount), before.Add(s.refunded)
	}
	left := money.Parse(r.amount)
	upTo := before.Add(left) // 退完这次，一共该退出去这么多
	for i, s := range shares {
		portion := left // 最后一个账户（现金）收尾，合计一分不差
		if i < len(shares)-1 {
			want := money.Parse(money.Format4(upTo.Mul(s.amount).Div(paid))).Sub(s.refunded)
			portion = decimal.Min(decimal.Max(want, decimal.Zero), left)
		}
		if !portion.IsPositive() {
			continue
		}
		left = left.Sub(portion)
		if err := creditRefundAccount(ctx, tx, s.accountID, money.Format4(portion), r.refundID, r.refundNo, r.operatorID, desc); err != nil {
			return false, err
		}
	}
	return false, nil
}

// loadPayShares 付这张支付单时各账户扣了多少，不能提现的排前面、现金排最后（分摊的零头、以前退错的差额，都先紧着
// 不能提现的补，不多给现金）。对不上回空。
//
//   - 扣款流水的说明带着支付单号的，就认这张支付单自己的扣款。同一张订单里冻结过又退回的、别的支付单扣的，都不算；
//   - 说明里没有支付单号的（账单付款、更早的流水）：按原单据的净扣款算——扣的减去退回的，去掉别的支付单的。
//     合计少于支付单金额就是对不上。
func loadPayShares(ctx context.Context, tx pgx.Tx, r balanceRefund) ([]payShare, error) {
	own := `t.type = 'debit' AND t.description IN ('order pay ' || $4::text, 'order pay (hold) ' || $4::text, 'order pay (credit) ' || $4::text)`
	net := `t.type IN ('debit', 'credit') AND NOT EXISTS (SELECT 1 FROM payments o WHERE o.related_type = $1 AND o.related_id = $2 AND o.id <> $3
	          AND right(t.description, length(o.payment_no)) = o.payment_no)`
	for _, cond := range []string{own, net} {
		rows, err := tx.Query(ctx, `
			SELECT d.account_id, a.type = 'cash', d.amount::text,
			       COALESCE((SELECT SUM(c.amount) FROM asset_transactions c
			                  WHERE c.account_id = d.account_id AND c.type = 'credit' AND c.related_type = 'refund'
			                    AND c.related_id IN (SELECT id FROM refunds WHERE payment_id = $3)), 0)::text
			  FROM (SELECT t.account_id, SUM(CASE WHEN t.type = 'debit' THEN t.amount ELSE -t.amount END) AS amount
			          FROM asset_transactions t WHERE t.related_type = $1 AND t.related_id = $2 AND $4::text IS NOT NULL AND `+cond+`
			         GROUP BY t.account_id) d
			  JOIN asset_accounts a ON a.id = d.account_id
			 WHERE d.amount > 0
			 ORDER BY a.type = 'cash', d.account_id`, r.relType, r.relID, r.paymentID, r.paymentNo)
		if err != nil {
			return nil, fmt.Errorf("load original debits for %s %d: %w", r.relType, r.relID, err)
		}
		var out []payShare
		total := decimal.Zero
		for rows.Next() {
			var s payShare
			var amt, refunded string
			if err := rows.Scan(&s.accountID, &s.cash, &amt, &refunded); err != nil {
				rows.Close()
				return nil, fmt.Errorf("scan original debit: %w", err)
			}
			s.amount, s.refunded = money.Parse(amt), money.Parse(refunded)
			total = total.Add(s.amount)
			out = append(out, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("load original debits for %s %d: %w", r.relType, r.relID, err)
		}
		if len(out) > 0 && (cond == own || !total.LessThan(money.Parse(r.paymentAmt))) {
			return out, nil
		}
	}
	return nil, nil
}

// refundFallbackAccount 查不到当初怎么扣的，整笔退到哪个账户：有赠送这类不能提现的账户就用它，否则现金账户；一个都没有回 0。
func refundFallbackAccount(ctx context.Context, tx pgx.Tx, tenantID int64) (id int64, cash bool, err error) {
	err = tx.QueryRow(ctx, `SELECT id, type = 'cash' FROM asset_accounts WHERE tenant_id = $1
		ORDER BY type = 'cash', status = 1 DESC, priority, id LIMIT 1`, tenantID).Scan(&id, &cash)
	if err == pgx.ErrNoRows {
		return 0, true, nil
	}
	return id, cash, err
}
