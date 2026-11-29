// 手写实体（无 proto 源）：客户跟进记录 / 管理员备注。
//
// tenants.remark 只有一个字段、没有历史，客服换人后前因后果全丢。
// 这张表按条留痕：谁、何时、以什么方式（电话/工单/备注…）跟进了什么。
// 租户详情「跟进记录」页签读它；概览页展示最近一条。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// TenantNote entity
type TenantNote struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 记录人管理员ID
	AdminId int64 `db:"admin_id" json:"admin_id" orm:"admin_id"`
	// 记录人用户名（冗余，管理员被删/改名后仍可追溯）
	AdminName string `db:"admin_name" json:"admin_name" orm:"admin_name"`
	// 类型: note备注 call电话 visit拜访 wechat微信 ticket工单 other其他
	Kind string `db:"kind" json:"kind" orm:"kind"`
	// 内容
	Content string `db:"content" json:"content" orm:"content"`
	// 是否置顶（概览页优先展示）
	Pinned bool `db:"pinned" json:"pinned" orm:"pinned"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for TenantNote
func (*TenantNote) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_notes",
		Schema:  "public",
		Comment: "客户跟进记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "admin_id", Type: "bigint", Comment: "记录人管理员ID", NotNull: true, Default: "0"},
			{Name: "admin_name", Type: "varchar(64)", Comment: "记录人用户名", NotNull: true, Default: "''"},
			{Name: "kind", Type: "varchar(16)", Comment: "类型: note/call/visit/wechat/ticket/other", NotNull: true, Default: "'note'"},
			{Name: "content", Type: "text", Comment: "内容", NotNull: true},
			{Name: "pinned", Type: "boolean", Comment: "置顶", NotNull: true, Default: "false"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_tenant_notes_tenant", Columns: []string{"tenant_id", "created_at"}, Method: "btree"},
		},
	}
}
