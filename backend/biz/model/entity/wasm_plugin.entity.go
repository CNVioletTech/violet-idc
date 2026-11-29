// 手写实体（无 proto 源）：已安装的 WASM 插件。文件在 <data>/plugins/wasm/<slug>-<version>.wasm，
// 由后台上传或从门户插件市场下载（验签）；启动时按本表编译并注册。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// WasmPlugin entity
type WasmPlugin struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 插件标识（清单 name，与市场 slug 一致，全局唯一）
	Slug string `db:"slug" json:"slug" orm:"slug"`
	// 插件类型
	Type string `db:"type" json:"type" orm:"type"`
	// 显示名
	Title string `db:"title" json:"title" orm:"title"`
	// 已安装版本
	Version string `db:"version" json:"version" orm:"version"`
	// 文件路径（相对数据目录）
	Path string `db:"path" json:"path" orm:"path"`
	// 文件 sha256
	Sha256 string `db:"sha256" json:"sha256" orm:"sha256"`
	// 发布签名（Ed25519 base64），空 = 未签名（仅 local 环境允许）
	Signature string `db:"signature" json:"signature" orm:"signature"`
	// 清单缓存
	Manifest types.ANY `db:"manifest" json:"manifest" orm:"manifest"`
	// 来源：upload / market
	Source string `db:"source" json:"source" orm:"source"`
	// 是否启用（停用 = 从注册表注销）
	Enabled bool `db:"enabled" json:"enabled" orm:"enabled"`
	// 市场上的最新版本（检查更新时回填）
	LatestVersion string `db:"latest_version" json:"latest_version" orm:"latest_version"`
	// 文件大小
	Size int64 `db:"size" json:"size" orm:"size"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for WasmPlugin
func (*WasmPlugin) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "wasm_plugins",
		Schema:  "public",
		Comment: "已安装的 WASM 插件",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "slug", Type: "varchar(64)", Comment: "插件标识", NotNull: true},
			{Name: "type", Type: "varchar(32)", Comment: "插件类型", NotNull: true},
			{Name: "title", Type: "varchar(128)", Comment: "显示名", NotNull: true, Default: "''"},
			{Name: "version", Type: "varchar(32)", Comment: "已安装版本", NotNull: true, Default: "''"},
			{Name: "path", Type: "varchar(512)", Comment: "文件路径", NotNull: true},
			{Name: "sha256", Type: "varchar(64)", Comment: "文件 sha256", NotNull: true},
			{Name: "signature", Type: "varchar(128)", Comment: "发布签名", NotNull: true, Default: "''"},
			{Name: "manifest", Type: "jsonb", Comment: "清单缓存", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "source", Type: "varchar(16)", Comment: "来源", NotNull: true, Default: "'upload'"},
			{Name: "enabled", Type: "boolean", Comment: "是否启用", NotNull: true, Default: "true"},
			{Name: "latest_version", Type: "varchar(32)", Comment: "市场最新版本", NotNull: true, Default: "''"},
			{Name: "size", Type: "bigint", Comment: "文件大小", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_wasm_plugins_slug", Columns: []string{"slug"}, Unique: true, Method: "btree"},
		},
	}
}

// PluginKv entity：WASM 插件的小型持久化（按插件隔离，key = "<slug>:<插件自己的键>"）
type PluginKv struct {
	// 键
	K string `db:"k" json:"k" orm:"k,pk"`
	// 值
	V string `db:"v" json:"v" orm:"v"`
	// 过期时间 【可空】
	ExpiresAt types.ZeroNullJsonTime `db:"expires_at" json:"expires_at,omitempty" orm:"expires_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for PluginKv
func (*PluginKv) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "plugin_kv",
		Schema:  "public",
		Comment: "WASM 插件 kv 存储",
		Columns: []migrate.ColumnMeta{
			{Name: "k", Type: "varchar(320)", Comment: "键", NotNull: true, IsPK: true},
			{Name: "v", Type: "text", Comment: "值", NotNull: true, Default: "''"},
			{Name: "expires_at", Type: "timestamptz", Comment: "过期时间", NotNull: false},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
