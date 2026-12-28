// 手写实体（无 proto 源）：数据迁移任务。
//
// 一次「从魔方财务 / 魔方业务系统备份导入」就是一条任务：探测 → 预演 → 执行 → （可选）撤回。
// 备份文件放在服务器本地（几 GB 的备份走不了 4MB 的上传接口），任务只记路径。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 任务状态
const (
	MigrationJobCreated    = "created"     // 已建，未探测
	MigrationJobProbing    = "probing"     // 探测中
	MigrationJobProbed     = "probed"      // 探测完成
	MigrationJobDryRunning = "dry_running" // 预演中
	MigrationJobDryRunDone = "dry_run_done"
	MigrationJobRunning    = "running" // 导入中
	MigrationJobSucceeded  = "succeeded"
	MigrationJobFailed     = "failed"
	MigrationJobCancelled  = "cancelled" // 执行中被取消；已写入的部分保留并已登记，可以接着执行或撤回
	MigrationJobRolledBack = "rolled_back"
)

// MigrationJob entity
type MigrationJob struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 来源系统：mofang3 / zjmf10
	SourceSystem string `db:"source_system" json:"source_system" orm:"source_system"`
	// 备份文件路径（服务器本地）
	SourcePath string `db:"source_path" json:"source_path" orm:"source_path"`
	// 来源显示名，如「魔方财务 3.7.6」
	SourceLabel string `db:"source_label" json:"source_label" orm:"source_label"`
	// 状态
	Status string `db:"status" json:"status" orm:"status"`
	// 当前阶段（clients/hosts/…）与进度
	Progress types.ANY `db:"progress" json:"progress,omitempty" orm:"progress"`
	// 导入口径（migration_service.Options 的 JSON）
	Options types.ANY `db:"options" json:"options,omitempty" orm:"options"`
	// 探测结果
	Probe types.ANY `db:"probe" json:"probe,omitempty" orm:"probe"`
	// 预演 / 导入报告
	Report types.ANY `db:"report" json:"report,omitempty" orm:"report"`
	// 失败原因
	Error string `db:"error" json:"error" orm:"error"`
	// 发起人（管理员）
	OperatorId int64 `db:"operator_id" json:"operator_id" orm:"operator_id"`
	// 开始 / 结束
	StartedAt  types.ZeroNullJsonTime `db:"started_at" json:"started_at,omitempty" orm:"started_at"`
	FinishedAt types.ZeroNullJsonTime `db:"finished_at" json:"finished_at,omitempty" orm:"finished_at"`
	CreatedAt  types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt  types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*MigrationJob) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "migration_jobs", Schema: "public", Comment: "数据迁移任务",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "source_system", Type: "varchar(32)", Comment: "来源系统", NotNull: true},
			{Name: "source_path", Type: "text", Comment: "备份文件路径", NotNull: true, Default: "''"},
			{Name: "source_label", Type: "varchar(100)", Comment: "来源显示名", NotNull: true, Default: "''"},
			{Name: "status", Type: "varchar(24)", Comment: "状态", NotNull: true, Default: "'created'"},
			{Name: "progress", Type: "jsonb", Comment: "进度", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "options", Type: "jsonb", Comment: "导入口径", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "probe", Type: "jsonb", Comment: "探测结果", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "report", Type: "jsonb", Comment: "报告", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "error", Type: "text", Comment: "失败原因", NotNull: true, Default: "''"},
			{Name: "operator_id", Type: "bigint", Comment: "发起管理员", NotNull: true, Default: "0"},
			{Name: "started_at", Type: "timestamptz", Comment: "开始时间"},
			{Name: "finished_at", Type: "timestamptz", Comment: "结束时间"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_migration_jobs_status", Columns: []string{"status", "id"}, Method: "btree"},
		},
	}
}
