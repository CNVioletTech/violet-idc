// 手写实体（无 proto 源）：客户侧操作记录（租户级审计）。
//
// 与 instance_action_logs 的分工：那张表记"对某台机器做了什么"，必须挂实例；
// 这张表记不挂实例的租户级操作——访问密钥的增删改、过户的发起/接受/撤回等。
// 客户在控制台能看到自己租户的记录；管理端按租户查。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 操作记录分类
const (
	AuditCategoryAccessKey        = "access_key"
	AuditCategoryInstanceTransfer = "instance_transfer"
)

// TenantAuditLog entity
type TenantAuditLog struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 操作人类型（user/admin/system）
	ActorType string `db:"actor_type" json:"actor_type" orm:"actor_type"`
	// 操作人ID
	ActorId int64 `db:"actor_id" json:"actor_id" orm:"actor_id"`
	// 操作人名称
	ActorName string `db:"actor_name" json:"actor_name" orm:"actor_name"`
	// 来源 IP
	Ip string `db:"ip" json:"ip" orm:"ip"`
	// 分类（access_key / instance_transfer）
	Category string `db:"category" json:"category" orm:"category"`
	// 动作（create / update / disable / enable / reset_secret / delete ...）
	Action string `db:"action" json:"action" orm:"action"`
	// 对象ID
	TargetId int64 `db:"target_id" json:"target_id" orm:"target_id"`
	// 对象标识（如 key_id、过户单号）
	TargetLabel string `db:"target_label" json:"target_label" orm:"target_label"`
	// 详情（已脱敏）
	Detail types.ANY `db:"detail" json:"detail,omitempty" orm:"detail"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for TenantAuditLog
func (*TenantAuditLog) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_audit_logs",
		Schema:  "public",
		Comment: "客户侧操作记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "actor_type", Type: "varchar(16)", Comment: "操作人类型", NotNull: true, Default: "'user'"},
			{Name: "actor_id", Type: "bigint", Comment: "操作人ID", NotNull: true, Default: "0"},
			{Name: "actor_name", Type: "varchar(128)", Comment: "操作人名称", NotNull: true, Default: "''"},
			{Name: "ip", Type: "varchar(64)", Comment: "来源IP", NotNull: true, Default: "''"},
			{Name: "category", Type: "varchar(32)", Comment: "分类", NotNull: true},
			{Name: "action", Type: "varchar(32)", Comment: "动作", NotNull: true},
			{Name: "target_id", Type: "bigint", Comment: "对象ID", NotNull: true, Default: "0"},
			{Name: "target_label", Type: "varchar(128)", Comment: "对象标识", NotNull: true, Default: "''"},
			{Name: "detail", Type: "jsonb", Comment: "详情", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_tenant_audit_logs_tenant", Columns: []string{"tenant_id", "category", "created_at"}, Method: "btree"},
			{Name: "idx_tenant_audit_logs_created", Columns: []string{"created_at"}, Method: "btree"},
		},
	}
}
