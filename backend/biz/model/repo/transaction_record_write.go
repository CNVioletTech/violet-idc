// transaction_records（交易流水）的统一写入口。
// 本文件由人工维护，代码生成时不会被覆盖。

package repo

import (
	"context"

	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5/pgconn"
)

// transaction_records.type 取值。
//
// 管理端「交易流水」页按这套字符串筛选，数值枚举 → 字符串的映射在
// payment_service/init.go 的 transactionTypeName；两边必须同步增删。
const (
	TxRecordTypePayment    = "payment"    // 租户支付订单
	TxRecordTypeRefund     = "refund"     // 退款给租户
	TxRecordTypeRecharge   = "recharge"   // 租户充值入账
	TxRecordTypeDeduct     = "deduct"     // 系统扣费
	TxRecordTypeAdjust     = "adjust"     // 管理员调账
	TxRecordTypeWithdraw   = "withdraw"   // 租户提现
	TxRecordTypeCommission = "commission" // 推广佣金结算 / 冲回
)

// transaction_records.related_type 取值
//
// 库列注释里那份（order/invoice/refund/service_instance）是过时的，以本组常量为准，
// 见 docs/finance-ledger.md §3.3。
const (
	TxRelatedOrder        = "order"
	TxRelatedInvoice      = "invoice" // 账单支付（PayInvoice，产品决策 #9 方案 A）
	TxRelatedRefund       = "refund"
	TxRelatedAssetAccount = "asset_account"
	TxRelatedCommission   = "commission"
	TxRelatedManual       = "manual"
	TxRelatedUsage        = "usage"   // 按量计费扣费（billing_engine/metered_billing）
	TxRelatedRenewal      = "renewal" // 周期续费扣费（billing_engine/billing_cycle_check）
	// TxRelatedRealName 在线实名核验服务费（realname_service/fee.go）。
	// 超出插件配置的免费次数后，每次发起渠道核验向租户收取的成本费；
	// related_id 恒为 0(NULL)——收费发生在核验单建立之前，追溯靠 description 里的 outer_order_no。
	TxRelatedRealName = "realname"
)

// TxRecord 一条交易流水。
//
// ===== amount 的符号约定（全系统唯一一份，改这里之前先看完）=====
//
// 一律用**平台现金视角**：正数 = 平台收到钱，负数 = 平台付出钱。
// 这与管理端「交易流水」页的着色（收款绿 / 付出红）和列注释
// 「正数收入，负数支出」一致。
//
//	payment    +  租户支付订单，平台收款
//	recharge   +  租户充值，平台收款
//	refund     -  退款打回给租户，平台出款
//	withdraw   -  租户提现，平台出款
//	commission -  佣金结算给推广人（冲回时为 +）
//	adjust     -  管理员给租户加余额（等于平台赠予额度）；扣款为 +
//	deduct     +  系统按量扣费，平台确认收入
//
// 注意不要按"租户余额增减"来定符号 —— 那会让退款(+)和支付(-)与
// 现有数据、前端配色全部对不上。
//
// ===== 什么时候写 =====
//
// 只记录**已经真实发生**的资金变动。待审批、待支付这类意向不写：
// 退款申请写一条、退款完成再写一条，按 type 汇总就会翻倍
// （一笔 20 元退款显示成退了 40）。
type TxRecord struct {
	TenantId       int64
	Type           string // 见 TxRecordTypeXxx
	Amount         string // 已带符号；用 NegAmount 取负
	PaymentId      int64  // 0 视为 NULL
	AssetAccountId int64  // 0 视为 NULL
	RelatedType    string // 空串视为 NULL
	RelatedId      int64  // 0 视为 NULL
	Description    string
	OperatorId     int64 // 0 视为 NULL（用户自助 / 系统任务）
}

// TxExecutor 同时被 pgx.Tx 和 *pgxpool.Pool 满足，
// 让流水写入既能挂在业务事务里，也能独立执行。
type TxExecutor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// NegAmount 返回 amount 的相反数（2 位小数）。
// 不能用 "-"+amount 拼字符串：入参本身带负号时会拼出 "--12.00"。
func NegAmount(amount string) string {
	return money.Sub("0", amount)
}

// InsertTxRecord 写入一条交易流水。
//
// 调用方通常处在业务事务内，写失败应当让整笔业务回滚：
// 流水缺失会直接导致管理端对账看不到这笔钱。
func InsertTxRecord(ctx context.Context, db TxExecutor, r *TxRecord) error {
	_, err := db.Exec(ctx, `
		INSERT INTO transaction_records
			(tenant_id, type, amount, payment_id, asset_account_id,
			 related_type, related_id, description, operator_id, created_at)
		VALUES ($1, $2, $3::numeric,
		        NULLIF($4::bigint, 0), NULLIF($5::bigint, 0),
		        NULLIF($6::text, ''), NULLIF($7::bigint, 0),
		        $8, NULLIF($9::bigint, 0), NOW())`,
		r.TenantId, r.Type, money.Normalize(r.Amount),
		r.PaymentId, r.AssetAccountId,
		r.RelatedType, r.RelatedId, r.Description, r.OperatorId)
	return err
}
