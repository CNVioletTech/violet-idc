// 手写实体（无 proto 源）：访问密钥的权限策略（商业版「访问密钥放开」）。
//
// 与 api_keys 一对一，主键就是 api_keys.id。只有在新控制台「访问密钥」页
// 创建（或在那里改过设置）的密钥才有这一行；代理商中心建的供货密钥没有，
// 按原口径处理：全部权限、不限来源 IP，且必须是已审核代理商的密钥。
//
// 权限范围 scopes：read（只读，恒含）/ manage（管理资源）/ trade（交易：下单、支付、续费、退订、变配）。
// 运行时实际生效的范围 = scopes ∩ 创建人当前的租户角色允许的范围（见 accesskey_service）。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ApiKeyPolicy entity
type ApiKeyPolicy struct {
	// 密钥ID（= api_keys.id）
	ApiKeyId int64 `db:"api_key_id" json:"api_key_id" orm:"api_key_id,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 权限范围（JSON 数组：read / manage / trade）
	Scopes types.ANY `db:"scopes" json:"scopes" orm:"scopes"`
	// 来源 IP 白名单（JSON 数组：IP 或 CIDR），空数组 = 不限
	IpWhitelist types.ANY `db:"ip_whitelist" json:"ip_whitelist" orm:"ip_whitelist"`
	// 创建人用户ID
	CreatedBy int64 `db:"created_by" json:"created_by" orm:"created_by"`
	// 创建人名称快照
	CreatedByName string `db:"created_by_name" json:"created_by_name" orm:"created_by_name"`
	// 停用方：'' / user / admin（admin 停用的客户不能自行启用）
	DisabledBy string `db:"disabled_by" json:"disabled_by" orm:"disabled_by"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ApiKeyPolicy
func (*ApiKeyPolicy) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "api_key_policies",
		Schema:  "public",
		Comment: "访问密钥权限策略",
		Columns: []migrate.ColumnMeta{
			{Name: "api_key_id", Type: "bigint", Comment: "密钥ID", NotNull: true, IsPK: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "scopes", Type: "jsonb", Comment: "权限范围", NotNull: true, Default: `'["read"]'::jsonb`},
			{Name: "ip_whitelist", Type: "jsonb", Comment: "来源IP白名单", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "created_by", Type: "bigint", Comment: "创建人用户ID", NotNull: true, Default: "0"},
			{Name: "created_by_name", Type: "varchar(128)", Comment: "创建人名称", NotNull: true, Default: "''"},
			{Name: "disabled_by", Type: "varchar(8)", Comment: "停用方", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_api_key_policies_tenant", Columns: []string{"tenant_id"}, Method: "btree"},
		},
	}
}
