// 官网站点配置（人工维护，非 protoc-gen-entity 生成）
//
// 站点级的零散配置（名称、slogan、备案号、联系方式、页脚版权…）用 KV 表存：
// 这类字段增删频繁且形态各异，为每个字段建列会导致频繁改表；KV + 分组既能
// 后台分组渲染表单，也不必为新增一个字段动 schema。
//
// 值统一用 text 存，复杂结构（如页脚多列链接）由调用方存 JSON 字符串并自行解析，
// value_type 标明形态供后台选择合适的编辑控件。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// SiteConfig 站点配置项
type SiteConfig struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 配置键（唯一，如 site.name / contact.phone）
	ConfigKey string `db:"config_key" json:"config_key" orm:"config_key"`
	// 配置值
	ConfigValue string `db:"config_value" json:"config_value" orm:"config_value"`
	// 值类型: text/textarea/image/json/bool
	ValueType string `db:"value_type" json:"value_type" orm:"value_type"`
	// 分组（后台表单分组：basic/contact/footer/seo）
	ConfigGroup string `db:"config_group" json:"config_group" orm:"config_group"`
	// 显示名
	Label string `db:"label" json:"label" orm:"label"`
	// 说明 【可空】
	Remark zeronull.Text `db:"remark" json:"remark,omitempty" orm:"remark"`
	// 排序
	Sort int `db:"sort" json:"sort" orm:"sort"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for SiteConfig
func (*SiteConfig) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "site_configs",
		Schema:  "public",
		Comment: "官网站点配置",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "config_key", Type: "varchar(128)", Comment: "配置键", NotNull: true},
			{Name: "config_value", Type: "text", Comment: "配置值", NotNull: true, Default: "''"},
			{Name: "value_type", Type: "varchar(32)", Comment: "值类型", NotNull: true, Default: "'text'"},
			{Name: "config_group", Type: "varchar(64)", Comment: "分组", NotNull: true, Default: "'basic'"},
			{Name: "label", Type: "varchar(128)", Comment: "显示名", NotNull: true, Default: "''"},
			{Name: "remark", Type: "text", Comment: "说明", NotNull: false},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_site_configs_key", Columns: []string{"config_key"}, Unique: true, Method: "btree"},
			{Name: "idx_site_configs_group", Columns: []string{"config_group"}, Unique: false, Method: "btree"},
		},
	}
}
