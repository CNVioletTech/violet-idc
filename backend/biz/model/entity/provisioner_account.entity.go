// 手写实体（无 proto 源）：客户在上游渠道（魔方云等）的归属账号映射。
//
// 「按客户归属开通」：渠道侧为每个客户建一个用户，实例开在该用户名下，
// 客户可一键登录渠道面板。一条 = 某租户在某渠道（某接入点）上的用户 ID。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ProvisionerAccount entity
type ProvisionerAccount struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 本站租户
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 渠道插件名（mofang…）
	Plugin string `db:"plugin" json:"plugin" orm:"plugin"`
	// 渠道端点标识（同一插件多套上游各自一个账号；魔方云用 base_url 的 host+路径）
	EndpointKey string `db:"endpoint_key" json:"endpoint_key" orm:"endpoint_key"`
	// 渠道侧用户 ID
	ExternalUid string `db:"external_uid" json:"external_uid" orm:"external_uid"`
	// 渠道侧用户名（展示用）
	ExternalUsername string `db:"external_username" json:"external_username" orm:"external_username"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProvisionerAccount
func (*ProvisionerAccount) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "provisioner_accounts",
		Schema:  "public",
		Comment: "客户在上游渠道的归属账号映射",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键", NotNull: true, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "plugin", Type: "varchar(64)", Comment: "渠道插件名", NotNull: true},
			{Name: "endpoint_key", Type: "varchar(255)", Comment: "渠道端点标识", NotNull: true, Default: "''"},
			{Name: "external_uid", Type: "varchar(64)", Comment: "渠道侧用户ID", NotNull: true},
			{Name: "external_username", Type: "varchar(128)", Comment: "渠道侧用户名", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_provisioner_accounts_tenant", Columns: []string{"tenant_id", "plugin", "endpoint_key"}, Unique: true},
		},
	}
}
