// 手写实体（无 proto 源）：风控黑名单。
// kind: ip / email / phone；value 精确匹配（ip 支持前缀段，如 1.2.3.）。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// RiskBlacklist entity
type RiskBlacklist struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 类型: ip / email / phone
	Kind string `db:"kind" json:"kind" orm:"kind"`
	// 值（ip 支持前缀段）
	Value string `db:"value" json:"value" orm:"value"`
	// 备注 【可空】
	Note zeronull.Text `db:"note" json:"note,omitempty" orm:"note"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for RiskBlacklist
func (*RiskBlacklist) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "risk_blacklists",
		Schema:  "public",
		Comment: "风控黑名单",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "kind", Type: "varchar(16)", Comment: "类型", NotNull: true},
			{Name: "value", Type: "varchar(128)", Comment: "值", NotNull: true},
			{Name: "note", Type: "varchar(255)", Comment: "备注", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_risk_blacklists_kind_value", Columns: []string{"kind", "value"}, Unique: true, Method: "btree"},
		},
	}
}

// RiskEvent entity 风控事件留痕（注册/下单等，供同 IP 频控与审计）
type RiskEvent struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 事件: register / order
	Kind string `db:"kind" json:"kind" orm:"kind"`
	// 来源 IP
	Ip string `db:"ip" json:"ip" orm:"ip"`
	// 关联用户 【可空】
	UserId zeronull.Int8 `db:"user_id" json:"user_id,omitempty" orm:"user_id"`
	// 是否被拦截
	Blocked bool `db:"blocked" json:"blocked" orm:"blocked"`
	// 拦截原因 【可空】
	Reason zeronull.Text `db:"reason" json:"reason,omitempty" orm:"reason"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for RiskEvent
func (*RiskEvent) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "risk_events",
		Schema:  "public",
		Comment: "风控事件",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "kind", Type: "varchar(16)", Comment: "事件", NotNull: true},
			{Name: "ip", Type: "varchar(64)", Comment: "来源 IP", NotNull: true, Default: "''"},
			{Name: "user_id", Type: "bigint", Comment: "关联用户", NotNull: false},
			{Name: "blocked", Type: "boolean", Comment: "是否被拦截", NotNull: true, Default: "false"},
			{Name: "reason", Type: "varchar(255)", Comment: "拦截原因", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_risk_events_ip_time", Columns: []string{"kind", "ip", "created_at"}, Unique: false, Method: "btree"},
		},
	}
}
