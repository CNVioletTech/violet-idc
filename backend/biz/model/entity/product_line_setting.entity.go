// 手写实体（无 proto 源）：新控制台产品线的展示配置。
//
// 产品线 = 资源类型（cloud_resource_types）。名称、图标、排序直接存在资源类型那一行上，
// 这张表只补资源类型上没有的两项：面板种类（kind，留空 = 自动识别）与是否在控制台显示。
// 系统自带的固定产品线（域名、企业邮箱）不是资源类型，名称 / 图标 / 排序也存在这里。
//
// line_key：资源类型线为 "rt-<id>"，固定线为其 key（"domain" / "mail"）。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ProductLineSetting entity
type ProductLineSetting struct {
	// 产品线标识
	LineKey string `db:"line_key" json:"line_key" orm:"line_key,pk"`
	// 面板种类：vm / dedicated / ssl / generic，留空 = 自动识别
	Kind string `db:"kind" json:"kind" orm:"kind"`
	// 是否在控制台显示
	Visible bool `db:"visible" json:"visible" orm:"visible"`
	// 名称（仅固定产品线；资源类型线用 cloud_resource_types.name）
	Name string `db:"name" json:"name" orm:"name"`
	// 图标（仅固定产品线）：内置图标 key 或上传图片地址
	Icon string `db:"icon" json:"icon" orm:"icon"`
	// 排序（仅固定产品线）
	SortOrder int `db:"sort_order" json:"sort_order" orm:"sort_order"`
	// 是否已被管理员改过排序 / 名称 / 图标（固定线未改过时用代码里的默认值）
	Customized bool `db:"customized" json:"customized" orm:"customized"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProductLineSetting
func (*ProductLineSetting) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "product_line_settings",
		Schema:  "public",
		Comment: "控制台产品线展示配置",
		Columns: []migrate.ColumnMeta{
			{Name: "line_key", Type: "varchar(64)", Comment: "产品线标识", NotNull: true, IsPK: true},
			{Name: "kind", Type: "varchar(16)", Comment: "面板种类", NotNull: true, Default: "''"},
			{Name: "visible", Type: "boolean", Comment: "是否显示", NotNull: true, Default: "true"},
			{Name: "name", Type: "varchar(128)", Comment: "名称(固定线)", NotNull: true, Default: "''"},
			{Name: "icon", Type: "varchar(512)", Comment: "图标(固定线)", NotNull: true, Default: "''"},
			{Name: "sort_order", Type: "integer", Comment: "排序(固定线)", NotNull: true, Default: "0"},
			{Name: "customized", Type: "boolean", Comment: "固定线是否改过", NotNull: true, Default: "false"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
