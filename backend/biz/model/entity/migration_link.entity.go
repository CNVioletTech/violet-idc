// 手写实体（无 proto 源）：迁移登记表——来源系统的一行 ↔ 本平台的一行。
//
// 迁移能反复跑、能增量、能按批撤回，全靠它：写入前查有没有登记，有就复用；
// 撤回时按 job_id 找出本批新建的行删掉（kind=created），复用的（matched）不动，
// 余额（balance）反向调账。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// MigrationLink entity
type MigrationLink struct {
	Id           int64          `db:"id" json:"id" orm:"id,auto,pk"`
	JobId        int64          `db:"job_id" json:"job_id" orm:"job_id"`
	SourceSystem string         `db:"source_system" json:"source_system" orm:"source_system"`
	SourceTable  string         `db:"source_table" json:"source_table" orm:"source_table"`
	SourceId     int64          `db:"source_id" json:"source_id" orm:"source_id"`
	TargetTable  string         `db:"target_table" json:"target_table" orm:"target_table"`
	TargetId     int64          `db:"target_id" json:"target_id" orm:"target_id"`
	Kind         string         `db:"kind" json:"kind" orm:"kind"`
	CreatedAt    types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

func (*MigrationLink) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "migration_links", Schema: "public", Comment: "数据迁移登记：来源行 ↔ 本地行",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "job_id", Type: "bigint", Comment: "任务ID", NotNull: true, Default: "0"},
			{Name: "source_system", Type: "varchar(32)", Comment: "来源系统", NotNull: true},
			{Name: "source_table", Type: "varchar(64)", Comment: "来源对象类型", NotNull: true},
			{Name: "source_id", Type: "bigint", Comment: "来源ID", NotNull: true},
			{Name: "target_table", Type: "varchar(64)", Comment: "本地表", NotNull: true},
			{Name: "target_id", Type: "bigint", Comment: "本地ID", NotNull: true},
			{Name: "kind", Type: "varchar(16)", Comment: "created/matched/balance", NotNull: true, Default: "'created'"},
			{Name: "created_at", Type: "timestamptz", Comment: "登记时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uq_migration_links_source", Columns: []string{"source_system", "source_table", "source_id"}, Unique: true, Method: "btree"},
			{Name: "idx_migration_links_job", Columns: []string{"job_id", "id"}, Method: "btree"},
			{Name: "idx_migration_links_target", Columns: []string{"target_table", "target_id"}, Method: "btree"},
		},
	}
}
