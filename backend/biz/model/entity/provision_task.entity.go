// 手写实体（无 proto 源）：开通/生命周期任务。
//
// 每一次要去渠道做的事（开通、同步、变配、自定义动作…）都落一行：有状态、
// 有重试、有错误、有操作人。开通失败不再是"日志里一行 ERROR、实例照样显示运行中"，
// 而是一条 failed 任务 + 实例停在待开通 + 管理端可见可重试。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 任务动词（provision_tasks.verb）。
const (
	TaskVerbProvision  = "provision"
	TaskVerbSync       = "sync"
	TaskVerbChangePlan = "changeplan"
	TaskVerbSuspend    = "suspend"
	TaskVerbUnsuspend  = "unsuspend"
	TaskVerbTerminate  = "terminate"
	// TaskVerbRenew 续费同步到远端（转售上游）：request {billing_cycle, periods}
	TaskVerbRenew = "renew"
	// TaskVerbTransfer 过户以后到上游改归属：request {from_tenants, provisioner}，改到实例当前的租户名下
	TaskVerbTransfer = "transfer"
)

// 任务状态（provision_tasks.status）。
const (
	TaskStatusQueued    = "queued"
	TaskStatusRunning   = "running"
	TaskStatusPolling   = "polling" // 渠道异步执行中，等就绪
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"
	TaskStatusCancelled = "cancelled"
)

// 操作人类型（provision_tasks.actor_type / instance_action_logs.actor_type）。
const (
	ActorSystem  = "system"
	ActorAdmin   = "admin"
	ActorUser    = "user"
	ActorOpenAPI = "openapi"
)

// ProvisionTask entity
type ProvisionTask struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 服务实例ID
	ServiceInstanceId int64 `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id"`
	// 订单ID（管理员手动触发时为 0）
	OrderId int64 `db:"order_id" json:"order_id" orm:"order_id"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 动词
	Verb string `db:"verb" json:"verb" orm:"verb"`
	// 状态
	Status string `db:"status" json:"status" orm:"status"`
	// 已尝试次数
	Attempts int `db:"attempts" json:"attempts" orm:"attempts"`
	// 最大尝试次数
	MaxAttempts int `db:"max_attempts" json:"max_attempts" orm:"max_attempts"`
	// 下次运行时间
	NextRunAt types.ZeroNullJsonTime `db:"next_run_at" json:"next_run_at,omitempty" orm:"next_run_at"`
	// 请求参数（已脱敏）
	Request types.ANY `db:"request" json:"request,omitempty" orm:"request"`
	// 执行结果（已脱敏）
	Result types.ANY `db:"result" json:"result,omitempty" orm:"result"`
	// 最近一次错误
	LastError string `db:"last_error" json:"last_error" orm:"last_error"`
	// 操作人类型
	ActorType string `db:"actor_type" json:"actor_type" orm:"actor_type"`
	// 操作人ID
	ActorId int64 `db:"actor_id" json:"actor_id" orm:"actor_id"`
	// 认领者（进程标识）
	LockedBy string `db:"locked_by" json:"locked_by" orm:"locked_by"`
	// 认领时间
	LockedAt types.ZeroNullJsonTime `db:"locked_at" json:"locked_at,omitempty" orm:"locked_at"`
	// 首次开始时间
	StartedAt types.ZeroNullJsonTime `db:"started_at" json:"started_at,omitempty" orm:"started_at"`
	// 结束时间
	FinishedAt types.ZeroNullJsonTime `db:"finished_at" json:"finished_at,omitempty" orm:"finished_at"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProvisionTask
func (*ProvisionTask) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "provision_tasks",
		Schema:  "public",
		Comment: "开通/生命周期任务",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "service_instance_id", Type: "bigint", Comment: "服务实例ID", NotNull: true},
			{Name: "order_id", Type: "bigint", Comment: "订单ID", NotNull: true, Default: "0"},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true, Default: "0"},
			{Name: "verb", Type: "varchar(32)", Comment: "动词", NotNull: true},
			{Name: "status", Type: "varchar(16)", Comment: "状态", NotNull: true, Default: "'queued'"},
			{Name: "attempts", Type: "integer", Comment: "已尝试次数", NotNull: true, Default: "0"},
			{Name: "max_attempts", Type: "integer", Comment: "最大尝试次数", NotNull: true, Default: "5"},
			{Name: "next_run_at", Type: "timestamptz", Comment: "下次运行时间", NotNull: false},
			{Name: "request", Type: "jsonb", Comment: "请求参数", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "result", Type: "jsonb", Comment: "执行结果", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "last_error", Type: "text", Comment: "最近错误", NotNull: true, Default: "''"},
			{Name: "actor_type", Type: "varchar(16)", Comment: "操作人类型", NotNull: true, Default: "'system'"},
			{Name: "actor_id", Type: "bigint", Comment: "操作人ID", NotNull: true, Default: "0"},
			{Name: "locked_by", Type: "varchar(128)", Comment: "认领者", NotNull: true, Default: "''"},
			{Name: "locked_at", Type: "timestamptz", Comment: "认领时间", NotNull: false},
			{Name: "started_at", Type: "timestamptz", Comment: "开始时间", NotNull: false},
			{Name: "finished_at", Type: "timestamptz", Comment: "结束时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_provision_tasks_si", Columns: []string{"service_instance_id", "created_at"}, Method: "btree"},
			{Name: "idx_provision_tasks_due", Columns: []string{"status", "next_run_at"}, Method: "btree",
				Where: "status IN ('queued','failed','polling')"},
		},
	}
}
