// 手写实体（无 proto 源）：代理商月结对账单。
//
// 预付模式（prepaid）的代理商先充值后进货，余额扣完就下不了单，不需要对账单。
// 授信模式（credit）的代理商是先拿货后付钱：余额可以透支到信用额度，
// 每月出一张账单结清。这张表就是那张账单。
//
// 账单只是「把某段时间的消费汇总出来」，它不产生新的记账事实——
// 金额一律从 asset_transactions 汇总，不另起一套账。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ResellerStatement 代理商月结对账单
type ResellerStatement struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 对账单号
	StatementNo string `db:"statement_no" json:"statement_no" orm:"statement_no"`
	// 租户ID（代理商）
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 账期，格式 2026-08
	Period string `db:"period" json:"period" orm:"period"`
	// 账期起（含）
	PeriodStart types.JsonTime `db:"period_start" json:"period_start" orm:"period_start"`
	// 账期止（不含）
	PeriodEnd types.JsonTime `db:"period_end" json:"period_end" orm:"period_end"`
	// 期初余额
	OpeningBalance string `db:"opening_balance" json:"opening_balance" orm:"opening_balance"`
	// 本期消费（进货金额）
	ConsumedAmount string `db:"consumed_amount" json:"consumed_amount" orm:"consumed_amount"`
	// 本期充值/还款
	RechargedAmount string `db:"recharged_amount" json:"recharged_amount" orm:"recharged_amount"`
	// 期末余额（负数表示欠款）
	ClosingBalance string `db:"closing_balance" json:"closing_balance" orm:"closing_balance"`
	// 应结金额（期末为负时的欠款绝对值；不欠则为 0）
	PayableAmount string `db:"payable_amount" json:"payable_amount" orm:"payable_amount"`
	// 订单笔数
	OrderCount int32 `db:"order_count" json:"order_count" orm:"order_count"`
	// 状态: 1待结算 2已结清
	Status int16 `db:"status" json:"status" orm:"status"`
	// 结清时间
	SettledAt types.ZeroNullJsonTime `db:"settled_at" json:"settled_at" orm:"settled_at"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ResellerStatement
func (*ResellerStatement) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "reseller_statements",
		Schema:  "public",
		Comment: "代理商月结对账单",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "statement_no", Type: "varchar(32)", Comment: "对账单号", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "period", Type: "varchar(16)", Comment: "账期", NotNull: true},
			{Name: "period_start", Type: "timestamptz", Comment: "账期起", NotNull: true},
			{Name: "period_end", Type: "timestamptz", Comment: "账期止", NotNull: true},
			{Name: "opening_balance", Type: "numeric(14,4)", Comment: "期初余额", NotNull: true, Default: "0"},
			{Name: "consumed_amount", Type: "numeric(14,4)", Comment: "本期消费", NotNull: true, Default: "0"},
			{Name: "recharged_amount", Type: "numeric(14,4)", Comment: "本期充值", NotNull: true, Default: "0"},
			{Name: "closing_balance", Type: "numeric(14,4)", Comment: "期末余额", NotNull: true, Default: "0"},
			{Name: "payable_amount", Type: "numeric(14,2)", Comment: "应结金额", NotNull: true, Default: "0"},
			{Name: "order_count", Type: "integer", Comment: "订单笔数", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1待结算 2已结清", NotNull: true, Default: "1"},
			{Name: "settled_at", Type: "timestamptz", Comment: "结清时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 同一租户同一账期只能有一张：生成任务重跑不该产出第二张
			{Name: "uk_reseller_statements_period", Columns: []string{"tenant_id", "period"}, Unique: true, Method: "btree"},
			{Name: "idx_reseller_statements_status", Columns: []string{"status"}, Unique: false, Method: "btree"},
		},
	}
}
