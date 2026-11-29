// 手写实体（无 proto 源）：租户站内消息的「按人删除」标记。
// 消息本身是发给租户的（tenant_messages 一条），一个租户下多个成员共用；
// 成员删消息只是自己不想再看到，不能把同事的也删掉——所以删除不动消息行，
// 只在这里记一条「谁隐藏了哪条」，列表/未读数按当前用户排除。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// TenantMessageHide entity
type TenantMessageHide struct {
	// 消息ID
	MessageId int64 `db:"message_id" json:"message_id" orm:"message_id,pk"`
	// 用户ID（隐藏该消息的成员）
	UserId int64 `db:"user_id" json:"user_id" orm:"user_id,pk"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for TenantMessageHide
func (*TenantMessageHide) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_message_hides",
		Schema:  "public",
		Comment: "租户站内消息按人删除标记",
		Columns: []migrate.ColumnMeta{
			{Name: "message_id", Type: "bigint", Comment: "消息ID", NotNull: true, IsPK: true},
			{Name: "user_id", Type: "bigint", Comment: "用户ID", NotNull: true, IsPK: true},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_tenant_message_hides_user", Columns: []string{"user_id"}, Unique: false, Method: "btree"},
		},
		ForeignKeys: []migrate.ForeignKeyMeta{
			{Column: "message_id", ForeignTable: "tenant_messages", ForeignColumn: "id", OnDelete: "CASCADE", OnUpdate: "NO ACTION"},
		},
	}
}
