// 手写实体（无 proto 源）：租户站内消息。
// 与 admin_messages（管理端站内公告/铃铛）是独立两套：本表面向租户，
// 由 notify_service.Dispatch 在客户事件发生时落一条，租户端铃铛/消息中心读取。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// TenantMessage entity
type TenantMessage struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 事件标识（service.expiring / invoice.overdue / ...）
	Event string `db:"event" json:"event" orm:"event"`
	// 标题
	Title string `db:"title" json:"title" orm:"title"`
	// 正文（已渲染）
	Content string `db:"content" json:"content" orm:"content"`
	// 已读时间 【可空】
	ReadAt types.ZeroNullJsonTime `db:"read_at" json:"read_at,omitempty" orm:"read_at"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for TenantMessage
func (*TenantMessage) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_messages",
		Schema:  "public",
		Comment: "租户站内消息",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "event", Type: "varchar(64)", Comment: "事件标识", NotNull: true, Default: "''"},
			{Name: "title", Type: "varchar(255)", Comment: "标题", NotNull: true},
			{Name: "content", Type: "text", Comment: "正文", NotNull: true, Default: "''"},
			{Name: "read_at", Type: "timestamptz", Comment: "已读时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_tenant_messages_tenant", Columns: []string{"tenant_id"}, Unique: false, Method: "btree"},
			{Name: "idx_tenant_messages_read", Columns: []string{"tenant_id", "read_at"}, Unique: false, Method: "btree"},
		},
	}
}
