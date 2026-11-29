// 手写实体（无 proto 源）：实例操作日志。
//
// 与 provision_tasks 的分工：任务是"要做、可能重试的事"，日志是"谁在什么时候
// 对这台机器做了什么、结果如何"，包括不走任务的即时动词（开机、看密码、改到期时间）。
// 管理端与用户端实例详情的「日志」页签都读这张表。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// InstanceActionLog entity
type InstanceActionLog struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 服务实例ID
	ServiceInstanceId int64 `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 操作人类型（admin/user/system/openapi）
	ActorType string `db:"actor_type" json:"actor_type" orm:"actor_type"`
	// 操作人ID
	ActorId int64 `db:"actor_id" json:"actor_id" orm:"actor_id"`
	// 操作人名称
	ActorName string `db:"actor_name" json:"actor_name" orm:"actor_name"`
	// 来源 IP
	Ip string `db:"ip" json:"ip" orm:"ip"`
	// 动作（资源.动词，如 power.start / snapshot.create / credentials.reveal）
	Action string `db:"action" json:"action" orm:"action"`
	// 参数（已脱敏）
	Params types.ANY `db:"params" json:"params,omitempty" orm:"params"`
	// 结果（ok/fail）
	Result string `db:"result" json:"result" orm:"result"`
	// 错误信息
	Error string `db:"error" json:"error" orm:"error"`
	// 耗时（毫秒）
	DurationMs int `db:"duration_ms" json:"duration_ms" orm:"duration_ms"`
	// 关联任务ID
	TaskId int64 `db:"task_id" json:"task_id" orm:"task_id"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for InstanceActionLog
func (*InstanceActionLog) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "instance_action_logs",
		Schema:  "public",
		Comment: "实例操作日志",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "service_instance_id", Type: "bigint", Comment: "服务实例ID", NotNull: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true, Default: "0"},
			{Name: "actor_type", Type: "varchar(16)", Comment: "操作人类型", NotNull: true, Default: "'system'"},
			{Name: "actor_id", Type: "bigint", Comment: "操作人ID", NotNull: true, Default: "0"},
			{Name: "actor_name", Type: "varchar(128)", Comment: "操作人名称", NotNull: true, Default: "''"},
			{Name: "ip", Type: "varchar(64)", Comment: "来源IP", NotNull: true, Default: "''"},
			{Name: "action", Type: "varchar(64)", Comment: "动作", NotNull: true},
			{Name: "params", Type: "jsonb", Comment: "参数", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "result", Type: "varchar(8)", Comment: "结果", NotNull: true, Default: "'ok'"},
			{Name: "error", Type: "text", Comment: "错误信息", NotNull: true, Default: "''"},
			{Name: "duration_ms", Type: "integer", Comment: "耗时毫秒", NotNull: true, Default: "0"},
			{Name: "task_id", Type: "bigint", Comment: "关联任务ID", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_instance_action_logs_si", Columns: []string{"service_instance_id", "created_at"}, Method: "btree"},
			{Name: "idx_instance_action_logs_tenant", Columns: []string{"tenant_id", "created_at"}, Method: "btree"},
		},
	}
}
