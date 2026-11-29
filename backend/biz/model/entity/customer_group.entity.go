// 手写实体（无 proto 源）：客户分组。
//
// 与会员等级（membership_levels，按累计消费自动升）的分工：分组是**手动**打的标签，
// 用于销售/客服按业务口径归类（钻石代理、渠道客户、重点跟进……），
// 不参与折扣计算；营销推送与租户列表按 tenants.group_id 筛。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// CustomerGroup entity
type CustomerGroup struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 分组名称
	Name string `db:"name" json:"name" orm:"name"`
	// 标签颜色（前端 el-tag type：primary/success/warning/danger/info）
	Color string `db:"color" json:"color" orm:"color"`
	// 备注
	Remark string `db:"remark" json:"remark" orm:"remark"`
	// 排序（小在前）
	SortOrder int `db:"sort_order" json:"sort_order" orm:"sort_order"`
	// 状态: 1启用 2停用
	Status int16 `db:"status" json:"status" orm:"status"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for CustomerGroup
func (*CustomerGroup) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "customer_groups",
		Schema:  "public",
		Comment: "客户分组",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "name", Type: "varchar(64)", Comment: "分组名称", NotNull: true},
			{Name: "color", Type: "varchar(16)", Comment: "标签颜色", NotNull: true, Default: "'primary'"},
			{Name: "remark", Type: "varchar(255)", Comment: "备注", NotNull: true, Default: "''"},
			{Name: "sort_order", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 2停用", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uq_customer_groups_name", Columns: []string{"name"}, Unique: true, Method: "btree"},
		},
	}
}
