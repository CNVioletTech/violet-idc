// 手写实体（无 proto 源）：客户给自己实例写的备注（2.6.1 #110 A2）。
//
// 与 service_instances 一对一，客户写过备注的实例才有这一行（清空时留空串）。
// 和管理员内部备注 service_instances.admin_notes 是两回事：这一份客户自己能看能改，
// 后台实例详情只读显示；不同步上游。
//
// 为什么另建表、不给 service_instances 加列：旧版本对 service_instances 有 RETURNING * + 严格按列名扫描，
// 多一列回滚就不安全（见 CLAUDE.md）。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ServiceInstanceCustomerNote 客户备注（1:1 service_instances）。
type ServiceInstanceCustomerNote struct {
	ServiceInstanceId int64          `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id,pk"`
	Note              string         `db:"note" json:"note" orm:"note"`
	UpdatedBy         int64          `db:"updated_by" json:"updated_by" orm:"updated_by"`
	CreatedAt         types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt         types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ServiceInstanceCustomerNote
func (*ServiceInstanceCustomerNote) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "service_instance_customer_notes",
		Schema:  "public",
		Comment: "客户给自己实例写的备注（和管理员内部备注分开）",
		Columns: []migrate.ColumnMeta{
			{Name: "service_instance_id", Type: "bigint", Comment: "服务实例ID", NotNull: true, IsPK: true},
			{Name: "note", Type: "varchar(100)", Comment: "备注（最多 100 字，空串=没有）", NotNull: true, Default: "''"},
			{Name: "updated_by", Type: "bigint", Comment: "最后修改的用户ID", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
