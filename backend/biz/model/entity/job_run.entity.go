// 手写实体（无 proto 源）：定时任务执行记录。
//
// 后台的「定时任务」页此前只列了任务名和一个补跑按钮，回答不了运维最关心的
// 三个问题：任务开没开、上次跑了没、跑成功了没。出账没出、欠费没停机，
// 只能翻服务器日志——而日志按天滚动，跨天就很难查了。
//
// 跳过（没抢到 advisory lock）也要记：那是排查「为什么这次没跑」的关键证据，
// 不记的话现象就是「日志里什么都没有」，跟任务压根没触发分不出来。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// JobRun 定时任务执行记录
type JobRun struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 任务名
	JobName string `db:"job_name" json:"job_name" orm:"job_name"`
	// 触发方式: cron 定时调度 / manual 管理端补跑
	Trigger string `db:"trigger" json:"trigger" orm:"trigger"`
	// 状态: 1成功 2失败 3跳过(未抢到锁)
	Status int16 `db:"status" json:"status" orm:"status"`
	// 开始时间
	StartedAt types.JsonTime `db:"started_at" json:"started_at" orm:"started_at"`
	// 结束时间
	FinishedAt types.ZeroNullJsonTime `db:"finished_at" json:"finished_at" orm:"finished_at"`
	// 耗时（毫秒）
	DurationMs int64 `db:"duration_ms" json:"duration_ms" orm:"duration_ms"`
	// 失败原因 / 跳过原因
	Message string `db:"message" json:"message" orm:"message"`
	// 操作人（manual 触发时的管理员 ID）
	OperatorId int64 `db:"operator_id" json:"operator_id" orm:"operator_id"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for JobRun
func (*JobRun) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "job_runs",
		Schema:  "public",
		Comment: "定时任务执行记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "job_name", Type: "varchar(64)", Comment: "任务名", NotNull: true},
			{Name: "trigger", Type: "varchar(16)", Comment: "触发方式", NotNull: true, Default: "'cron'"},
			{Name: "status", Type: "smallint", Comment: "状态: 1成功 2失败 3跳过", NotNull: true, Default: "1"},
			{Name: "started_at", Type: "timestamptz", Comment: "开始时间", NotNull: true, Default: "now()"},
			{Name: "finished_at", Type: "timestamptz", Comment: "结束时间", NotNull: false},
			{Name: "duration_ms", Type: "bigint", Comment: "耗时(ms)", NotNull: true, Default: "0"},
			{Name: "message", Type: "varchar(512)", Comment: "失败/跳过原因", NotNull: true, Default: "''"},
			{Name: "operator_id", Type: "bigint", Comment: "操作人", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 「某个任务最近跑得怎么样」走这条
			{Name: "idx_job_runs_name_time", Columns: []string{"job_name", "started_at"}, Unique: false, Method: "btree"},
			// 清理旧记录走这条
			{Name: "idx_job_runs_started", Columns: []string{"started_at"}, Unique: false, Method: "btree"},
		},
	}
}
