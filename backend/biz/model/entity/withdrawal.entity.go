// 提现单实体（人工维护，非 protoc-gen-entity 生成）
//
// 补齐 docs/finance-ledger.md §5 记载的结构性缺口：此前全系统没有 withdrawals 表，
// 用户提现只有「申请（冻结余额 + 写 TR/AT）」一步，没有任何放款确认 / 驳回退回 /
// 解冻的代码路径 —— 钱卡死在 asset_accounts.frozen_amount 里，而 transaction_records
// 已记「平台出款」，财务对账会认为钱已付出，实际一分未出。
//
// 资金口径（与 finance-ledger 对齐，改这张表相关代码前必读）：
//   - 申请：balance -= amt、frozen_amount += amt；AT 记 debit(正数扣减额)；
//     TR 记 withdraw(负数，平台出款视角)。此时 status=0。
//   - 放款(approve)：frozen_amount -= amt。balance 不再变（申请时已扣），
//     不写 AT（余额无变化），不重复写 TR（申请时已记）。status=1。
//   - 驳回(reject)：frozen_amount -= amt、balance += amt（原路退回）；
//     AT 记 credit(正数退回额)；TR 记 withdraw(**正数**) 冲销申请时那条负数，
//     净额归零 —— 被驳回的提现对平台不产生资金变动。status=2。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// Withdrawal 提现单
type Withdrawal struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 提现单号
	WithdrawNo string `db:"withdraw_no" json:"withdraw_no" orm:"withdraw_no"`
	// 资产账户ID（提现扣款账户，仅 cash）
	AssetAccountId int64 `db:"asset_account_id" json:"asset_account_id" orm:"asset_account_id"`
	// 提现金额
	Amount string `db:"amount" json:"amount" orm:"amount"`
	// 提现方式（bank/alipay/wechat 等）
	Method string `db:"method" json:"method" orm:"method"`
	// 收款户名 【可空】
	AccountHolder zeronull.Text `db:"account_holder" json:"account_holder,omitempty" orm:"account_holder"`
	// 收款账号 【可空】
	AccountNo zeronull.Text `db:"account_no" json:"account_no,omitempty" orm:"account_no"`
	// 状态: 0待审核 1已放款 2已驳回
	Status int16 `db:"status" json:"status" orm:"status"`
	// 用户备注 【可空】
	Remark zeronull.Text `db:"remark" json:"remark,omitempty" orm:"remark"`
	// 审批人ID 【可空】
	ApprovedBy zeronull.Int8 `db:"approved_by" json:"approved_by,omitempty" orm:"approved_by"`
	// 审批时间 【可空】
	ApprovedAt types.ZeroNullJsonTime `db:"approved_at" json:"approved_at,omitempty" orm:"approved_at"`
	// 审批/驳回说明 【可空】
	ReviewNote zeronull.Text `db:"review_note" json:"review_note,omitempty" orm:"review_note"`
	// 外部放款流水号（银行/支付渠道回执） 【可空】
	PayoutRef zeronull.Text `db:"payout_ref" json:"payout_ref,omitempty" orm:"payout_ref"`
	// 扩展信息 【可空】
	Extra types.ANY `db:"extra" json:"extra,omitempty" orm:"extra"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for Withdrawal
func (*Withdrawal) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "withdrawals",
		Schema:  "public",
		Comment: "提现单",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "withdraw_no", Type: "varchar(64)", Comment: "提现单号", NotNull: true},
			{Name: "asset_account_id", Type: "bigint", Comment: "资产账户ID", NotNull: true},
			{Name: "amount", Type: "numeric(16,4)", Comment: "提现金额", NotNull: true},
			{Name: "method", Type: "varchar(32)", Comment: "提现方式", NotNull: true},
			{Name: "account_holder", Type: "varchar(128)", Comment: "收款户名", NotNull: false},
			{Name: "account_no", Type: "varchar(128)", Comment: "收款账号", NotNull: false},
			{Name: "status", Type: "smallint", Comment: "状态: 0待审核 1已放款 2已驳回", NotNull: true, Default: "0"},
			{Name: "remark", Type: "text", Comment: "用户备注", NotNull: false},
			{Name: "approved_by", Type: "bigint", Comment: "审批人ID", NotNull: false},
			{Name: "approved_at", Type: "timestamptz", Comment: "审批时间", NotNull: false},
			{Name: "review_note", Type: "text", Comment: "审批/驳回说明", NotNull: false},
			{Name: "payout_ref", Type: "varchar(128)", Comment: "外部放款流水号", NotNull: false},
			{Name: "extra", Type: "jsonb", Comment: "扩展信息", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_withdrawals_withdraw_no", Columns: []string{"withdraw_no"}, Unique: true, Method: "btree"},
			{Name: "idx_withdrawals_tenant_id", Columns: []string{"tenant_id"}, Unique: false, Method: "btree"},
			{Name: "idx_withdrawals_status", Columns: []string{"status"}, Unique: false, Method: "btree"},
			{Name: "idx_withdrawals_account_id", Columns: []string{"asset_account_id"}, Unique: false, Method: "btree"},
		},
		ForeignKeys: []migrate.ForeignKeyMeta{
			{Column: "tenant_id", ForeignTable: "tenants", ForeignColumn: "id", OnDelete: "NO ACTION", OnUpdate: "NO ACTION"},
			{Column: "asset_account_id", ForeignTable: "asset_accounts", ForeignColumn: "id", OnDelete: "NO ACTION", OnUpdate: "NO ACTION"},
		},
	}
}
