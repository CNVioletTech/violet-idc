// 手写实体（无 proto 源）：provisioner 接入点。
//
// 同一 provisioner 插件（proxmox/mofang/httpdriver/upstream）可配置多个
// 接入点（多集群/多上游），各自一份连接配置。商品在 provision_params 里
// 用 endpoint_id 选择接入点；实例开通时把 endpoint_id 记进 extra，
// 后续所有生命周期动词按它路由。endpoint_id 为空 = 用插件全局配置（兼容旧行为）。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ProvisionerEndpoint entity
type ProvisionerEndpoint struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 插件名（proxmox / mofang / httpdriver / upstream）
	PluginName string `db:"plugin_name" json:"plugin_name" orm:"plugin_name"`
	// 接入点名称（如 "华东集群1"）
	Title string `db:"title" json:"title" orm:"title"`
	// 连接配置（键集与插件 ConfigSchema 一致）
	Config types.ANY `db:"config" json:"config" orm:"config"`
	// 是否启用
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProvisionerEndpoint
func (*ProvisionerEndpoint) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "provisioner_endpoints",
		Schema:  "public",
		Comment: "provisioner 接入点",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "plugin_name", Type: "varchar(64)", Comment: "插件名", NotNull: true},
			{Name: "title", Type: "varchar(128)", Comment: "接入点名称", NotNull: true},
			{Name: "config", Type: "jsonb", Comment: "连接配置", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "enabled", Type: "boolean", Comment: "是否启用", NotNull: true, Default: "true"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_provisioner_endpoints_plugin", Columns: []string{"plugin_name"}, Unique: false, Method: "btree"},
		},
	}
}
