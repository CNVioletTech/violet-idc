package repo

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// TenantMonthConsumption 租户本月消费（客户首页与后台客户详情共用这一个口径）。
//
// 取 transaction_records（租户级资金事件账，见 docs/finance-ledger.md）本月的
// payment（订单 / 账单支付，余额与网关、线下收款都算）+ deduct（按量扣费、实名核验费）正数合计，
// 不扣退款——退款另在收支明细里列。月份按数据库会话时区（DSN 里的 timezone）截。
//
// 不用 asset_transactions：那张表只记余额变动，网关付的订单不在里面；而且 adjust 是有符号的
// 调账（管理员加款记正数），按 debit+adjust 求和会把后台加的余额算成客户的消费。
// 返回 numeric 文本，调用方自己 money.Normalize。
func TenantMonthConsumption(ctx context.Context, tenantID int64) string {
	if globals.DB == nil || globals.DB.Pool == nil || tenantID <= 0 {
		return "0"
	}
	var s string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount), 0)::text FROM transaction_records
		 WHERE tenant_id = $1 AND type IN ($2, $3) AND amount > 0
		   AND created_at >= date_trunc('month', NOW())`,
		tenantID, TxRecordTypePayment, TxRecordTypeDeduct).Scan(&s); err != nil {
		hlog.CtxWarnf(ctx, "tenant %d month consumption: %v", tenantID, err)
		return "0"
	}
	return s
}
