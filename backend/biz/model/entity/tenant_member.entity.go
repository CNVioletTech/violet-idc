// 手写实体（无 proto 源）：租户子账号（团队成员）。
//
// 一个租户 = 一个所有者（tenants.user_id）+ 若干成员（本表）。
// 成员登录后 TenantResolver 解析进所属租户，按 role 限制可做的操作：
//
//	admin    与所有者等同（除成员管理外——成员管理仅 owner/admin，admin 不能动 owner）
//	finance  只读 + 财务写操作（支付账单/充值/开票）
//	readonly 只读
//
// 一个用户最多属于一个租户（user_id 唯一）：要么是自己个人租户的 owner，
// 要么是别家租户的成员，不能兼任——否则 tenant_id 解析二义。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// TenantMember entity
type TenantMember struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 成员用户ID（唯一：一人只属一个租户）
	UserId int64 `db:"user_id" json:"user_id" orm:"user_id"`
	// 角色: admin / finance / readonly
	Role string `db:"role" json:"role" orm:"role"`
	// 创建人（所有者/管理员用户ID）
	CreatedBy int64 `db:"created_by" json:"created_by" orm:"created_by"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for TenantMember
func (*TenantMember) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_members",
		Schema:  "public",
		Comment: "租户子账号",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "user_id", Type: "bigint", Comment: "成员用户ID", NotNull: true},
			{Name: "role", Type: "varchar(16)", Comment: "角色", NotNull: true, Default: "'readonly'"},
			{Name: "created_by", Type: "bigint", Comment: "创建人", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_tenant_members_user", Columns: []string{"user_id"}, Unique: true, Method: "btree"},
			{Name: "idx_tenant_members_tenant", Columns: []string{"tenant_id"}, Unique: false, Method: "btree"},
		},
	}
}
