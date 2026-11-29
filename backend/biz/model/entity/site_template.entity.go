// 模板包实体（人工维护，非 protoc-gen-entity 生成）
//
// 模板管理按「页面域」划分（scope）：home 首页 / user 用户页 / admin 后台 / cart 购物车 / shop 独立商店。
// 每个 scope 同时只能有一套启用中的模板（由 uk_site_templates_active_scope 部分唯一索引保证）。
//
// ⚠️ 安全说明（改这块前必读）：
// 模板包内含 HTML/CSS/JS，启用后会被公开站点加载 —— 这等于允许上传方向站点注入任意脚本
// （WordPress 主题同理）。因此：
//   - 上传入口必须是管理员权限，且应视为高危操作留审计；
//   - 解压需防 zip-slip（条目路径不得越出目标目录）、限制文件类型与总大小；
//   - 模板资源存放在独立目录，不与业务上传目录混放；
//   - source=builtin 的内置模板不可删除，保证任何情况下都能回退到可用模板。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// SiteTemplate 模板包
type SiteTemplate struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 模板唯一标识（同 scope 下唯一，如 default / tech-blue）
	TemplateKey string `db:"template_key" json:"template_key" orm:"template_key"`
	// 页面域: home/user/admin/cart/shop
	Scope string `db:"scope" json:"scope" orm:"scope"`
	// 模板名称
	Name string `db:"name" json:"name" orm:"name"`
	// 版本
	Version string `db:"version" json:"version" orm:"version"`
	// 作者 【可空】
	Author zeronull.Text `db:"author" json:"author,omitempty" orm:"author"`
	// 描述 【可空】
	Description zeronull.Text `db:"description" json:"description,omitempty" orm:"description"`
	// 预览图 【可空】
	PreviewUrl zeronull.Text `db:"preview_url" json:"preview_url,omitempty" orm:"preview_url"`
	// 资源相对路径（相对模板根目录，如 home/tech-blue）
	AssetPath string `db:"asset_path" json:"asset_path" orm:"asset_path"`
	// 入口文件（相对 asset_path，默认 index.html）
	EntryFile string `db:"entry_file" json:"entry_file" orm:"entry_file"`
	// 来源: builtin内置 / upload上传
	Source string `db:"source" json:"source" orm:"source"`
	// 模板可配置项声明与当前值（由模板包 manifest 提供）
	Config types.ANY `db:"config" json:"config" orm:"config"`
	// 是否为该 scope 当前启用的模板
	IsActive bool `db:"is_active" json:"is_active" orm:"is_active"`
	// 状态: 1正常 0禁用
	Status int16 `db:"status" json:"status" orm:"status"`
	// 上传/启用操作人 【可空】
	OperatorId zeronull.Int8  `db:"operator_id" json:"operator_id,omitempty" orm:"operator_id"`
	CreatedAt  types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt  types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*SiteTemplate) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "site_templates", Schema: "public", Comment: "模板包",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "template_key", Type: "varchar(64)", Comment: "模板标识", NotNull: true},
			{Name: "scope", Type: "varchar(32)", Comment: "页面域: home/user/admin/cart/shop", NotNull: true},
			{Name: "name", Type: "varchar(128)", Comment: "模板名称", NotNull: true},
			{Name: "version", Type: "varchar(32)", Comment: "版本", NotNull: true, Default: "'1.0.0'"},
			{Name: "author", Type: "varchar(128)", Comment: "作者", NotNull: false},
			{Name: "description", Type: "text", Comment: "描述", NotNull: false},
			{Name: "preview_url", Type: "varchar(500)", Comment: "预览图", NotNull: false},
			{Name: "asset_path", Type: "varchar(300)", Comment: "资源相对路径", NotNull: true, Default: "''"},
			{Name: "entry_file", Type: "varchar(128)", Comment: "入口文件", NotNull: true, Default: "'index.html'"},
			{Name: "source", Type: "varchar(32)", Comment: "来源: builtin/upload", NotNull: true, Default: "'upload'"},
			{Name: "config", Type: "jsonb", Comment: "模板配置", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "is_active", Type: "boolean", Comment: "是否启用中", NotNull: true, Default: "false"},
			{Name: "status", Type: "smallint", Comment: "状态: 1正常 0禁用", NotNull: true, Default: "1"},
			{Name: "operator_id", Type: "bigint", Comment: "操作人", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_site_templates_scope_key", Columns: []string{"scope", "template_key"}, Unique: true, Method: "btree"},
			{Name: "idx_site_templates_scope", Columns: []string{"scope"}, Unique: false, Method: "btree"},
			// 部分唯一索引：每个 scope 最多一套 is_active=true 的模板。
			// 由数据库强制，切换模板时若忘了先关旧的会直接报唯一冲突，
			// 比靠应用层自觉可靠得多（不会出现两套模板同时生效的脏状态）。
			{Name: "uk_site_templates_active_scope", Columns: []string{"scope"}, Unique: true,
				Method: "btree", Where: "is_active"},
		},
	}
}
