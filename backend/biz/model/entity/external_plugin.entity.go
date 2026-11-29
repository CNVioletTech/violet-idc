// 手写实体（无 proto 源）：进程外插件登记。
// 插件是第三方自己部署的 HTTP 服务，后台填地址与签名密钥后主程序拉清单登记；
// 启动时把启用的全部注册进插件注册表（pkg/extplugin）。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ExternalPlugin entity
type ExternalPlugin struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 插件标识（清单 name，与市场 slug 一致，全局唯一）
	Slug string `db:"slug" json:"slug" orm:"slug"`
	// 插件类型（payment / notification / captcha / realname）
	Type string `db:"type" json:"type" orm:"type"`
	// 显示名（清单 title）
	Title string `db:"title" json:"title" orm:"title"`
	// 远端清单版本
	Version string `db:"version" json:"version" orm:"version"`
	// 插件服务地址
	BaseUrl string `db:"base_url" json:"base_url" orm:"base_url"`
	// 签名密钥（接口不回显）
	Secret string `db:"secret" json:"-" orm:"secret"`
	// 清单缓存（最近一次拉到的完整清单）
	Manifest types.ANY `db:"manifest" json:"manifest" orm:"manifest"`
	// 是否启用（停用 = 从注册表注销，配置保留）
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 最近一次健康检查结果：online / offline / unknown
	Health string `db:"health" json:"health" orm:"health"`
	// 市场上的最新版本（检查更新时回填；插件服务侧升级后点「刷新清单」）
	LatestVersion string `db:"latest_version" json:"latest_version" orm:"latest_version"`
	// 最近一次成功联通时间 【可空】
	LastSeenAt types.ZeroNullJsonTime `db:"last_seen_at" json:"last_seen_at,omitempty" orm:"last_seen_at"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ExternalPlugin
func (*ExternalPlugin) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "external_plugins",
		Schema:  "public",
		Comment: "进程外插件登记",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "slug", Type: "varchar(64)", Comment: "插件标识", NotNull: true},
			{Name: "type", Type: "varchar(32)", Comment: "插件类型", NotNull: true},
			{Name: "title", Type: "varchar(128)", Comment: "显示名", NotNull: true, Default: "''"},
			{Name: "version", Type: "varchar(32)", Comment: "远端清单版本", NotNull: true, Default: "''"},
			{Name: "base_url", Type: "varchar(512)", Comment: "插件服务地址", NotNull: true},
			{Name: "secret", Type: "varchar(256)", Comment: "签名密钥", NotNull: true},
			{Name: "manifest", Type: "jsonb", Comment: "清单缓存", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "enabled", Type: "boolean", Comment: "是否启用", NotNull: true, Default: "true"},
			{Name: "health", Type: "varchar(16)", Comment: "健康状态", NotNull: true, Default: "'unknown'"},
			{Name: "latest_version", Type: "varchar(32)", Comment: "市场最新版本", NotNull: true, Default: "''"},
			{Name: "last_seen_at", Type: "timestamptz", Comment: "最近联通时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_external_plugins_slug", Columns: []string{"slug"}, Unique: true, Method: "btree"},
		},
	}
}
