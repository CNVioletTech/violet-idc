// 手写实体（无 proto 源）：迁移来的只读历史（账单 / 余额流水 / 支付流水）。
//
// 这些不进 transaction_records / asset_transactions——那两张表是本平台的资金账，
// 三表对账（docs/finance-ledger.md）以它们为准；旧系统的历史只作查询与导出，
// 客户详情「历史记录」页签读这里。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// LegacyRecord entity
type LegacyRecord struct {
	Id           int64          `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId     int64          `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	SourceSystem string         `db:"source_system" json:"source_system" orm:"source_system"`
	Kind         string         `db:"kind" json:"kind" orm:"kind"`
	SourceId     int64          `db:"source_id" json:"source_id" orm:"source_id"`
	OccurredAt   types.JsonTime `db:"occurred_at" json:"occurred_at" orm:"occurred_at"`
	Amount       string         `db:"amount" json:"amount" orm:"amount"`
	Title        string         `db:"title" json:"title" orm:"title"`
	Status       string         `db:"status" json:"status" orm:"status"`
	Payload      types.ANY      `db:"payload" json:"payload,omitempty" orm:"payload"`
	CreatedAt    types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

func (*LegacyRecord) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "legacy_records", Schema: "public", Comment: "迁移来的只读历史记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "source_system", Type: "varchar(32)", Comment: "来源系统", NotNull: true},
			{Name: "kind", Type: "varchar(32)", Comment: "invoice/credit/transaction", NotNull: true},
			{Name: "source_id", Type: "bigint", Comment: "来源ID", NotNull: true},
			{Name: "occurred_at", Type: "timestamptz", Comment: "发生时间", NotNull: true, Default: "now()"},
			{Name: "amount", Type: "numeric(18,2)", Comment: "金额", NotNull: true, Default: "0"},
			{Name: "title", Type: "varchar(200)", Comment: "摘要", NotNull: true, Default: "''"},
			{Name: "status", Type: "varchar(32)", Comment: "来源状态", NotNull: true, Default: "''"},
			{Name: "payload", Type: "jsonb", Comment: "原始记录", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "created_at", Type: "timestamptz", Comment: "导入时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uq_legacy_records_source", Columns: []string{"source_system", "kind", "source_id"}, Unique: true, Method: "btree"},
			{Name: "idx_legacy_records_tenant", Columns: []string{"tenant_id", "occurred_at"}, Method: "btree"},
		},
	}
}
