// 手写实体（无 proto 源）：财务这一批（审批中心的流程配置 / 进度 / 审批记录，对账的运行记录与差异明细）。
//
// 全部是**新表**，不改任何已有表的列：
//   - 退款、提现、线下入款、开票各自的单据仍在原表（refunds / withdrawals / payments / fapiao_requests），
//     状态也仍由原来那段逻辑改。这里只记「走到第几步」「谁审过」，单据本身的状态一律以原表为准。
//   - 审批记录单独一张表，原接口和审批中心两条路都写，谁在哪一步通过或驳回、意见、时间都在这里。
//   - 对账只读业务表，运行记录和差异明细是这一批自己的表。
//
// 回滚：这几张表没有被任何旧代码引用，换回旧版本二进制即可；要清掉数据见 docs/finance_rollback.sql。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// ApprovalFlow 一类审批的流程配置（每类一行；没有这一行 = 出厂配置：1 步、不限角色、可以连审）。
//
// steps 是 JSON 数组：[{"name":"财务初审","role_ids":[3,5]}, …]，1 到 3 项。
// role_ids 为空的步骤 = 谁能审跟改造前一样（持有该类原审批权限点的角色）。
type ApprovalFlow struct {
	BizType           string         `db:"biz_type" json:"biz_type" orm:"biz_type,pk"`
	Steps             string         `db:"steps" json:"steps" orm:"steps"`
	AllowSameApprover bool           `db:"allow_same_approver" json:"allow_same_approver" orm:"allow_same_approver"`
	UpdatedBy         int64          `db:"updated_by" json:"updated_by" orm:"updated_by"`
	CreatedAt         types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt         types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ApprovalFlow
func (*ApprovalFlow) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "approval_flows",
		Schema:  "public",
		Comment: "审批流程配置（每类一行，无行=出厂 1 步）",
		Columns: []migrate.ColumnMeta{
			{Name: "biz_type", Type: "varchar(32)", Comment: "refund/withdrawal/offline_payment/fapiao", NotNull: true, IsPK: true},
			{Name: "steps", Type: "jsonb", Comment: "步骤 [{name, role_ids}]，1 到 3 项", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "allow_same_approver", Type: "boolean", Comment: "同一人能否审同一单的多步", NotNull: true, Default: "true"},
			{Name: "updated_by", Type: "bigint", Comment: "最后修改人(管理员ID)", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}

// 审批进度状态（approval_progress.status）。单据本身的状态以原表为准，这里只管流程走到哪。
const (
	ApprovalProgressPending  = "pending"  // 审批中
	ApprovalProgressApproved = "approved" // 最后一步已通过、原动作已执行
	ApprovalProgressRejected = "rejected" // 某一步驳回、原驳回动作已执行
)

// ApprovalProgress 一张单据的审批进度。第一次被审批（通过或驳回）时建，按当时的配置拍快照走完。
type ApprovalProgress struct {
	BizType           string         `db:"biz_type" json:"biz_type" orm:"biz_type,pk"`
	BizId             int64          `db:"biz_id" json:"biz_id" orm:"biz_id,pk"`
	Steps             string         `db:"steps" json:"steps" orm:"steps"`
	AllowSameApprover bool           `db:"allow_same_approver" json:"allow_same_approver" orm:"allow_same_approver"`
	CurrentStep       int            `db:"current_step" json:"current_step" orm:"current_step"`
	Status            string         `db:"status" json:"status" orm:"status"`
	StartedAt         types.JsonTime `db:"started_at" json:"started_at" orm:"started_at"`
	// ExecutingSince / ExecutingBy 最后一步 / 驳回正在执行原逻辑（认领），见 approval_service/engine.go
	ExecutingSince types.ZeroNullJsonTime `db:"executing_since" json:"executing_since,omitempty" orm:"executing_since"`
	ExecutingBy    int64                  `db:"executing_by" json:"executing_by" orm:"executing_by"`
	CreatedAt      types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ApprovalProgress
func (*ApprovalProgress) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "approval_progress",
		Schema:  "public",
		Comment: "单据审批进度（第一次审批时按当时配置拍快照）",
		Columns: []migrate.ColumnMeta{
			{Name: "biz_type", Type: "varchar(32)", Comment: "审批类型", NotNull: true, IsPK: true},
			{Name: "biz_id", Type: "bigint", Comment: "单据ID(原表主键)", NotNull: true, IsPK: true},
			{Name: "steps", Type: "jsonb", Comment: "步骤快照 [{name, role_ids}]", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "allow_same_approver", Type: "boolean", Comment: "能否连审（快照）", NotNull: true, Default: "true"},
			{Name: "current_step", Type: "integer", Comment: "当前待审的步骤(从1起)", NotNull: true, Default: "1"},
			{Name: "status", Type: "varchar(16)", Comment: "pending/approved/rejected", NotNull: true, Default: "'pending'"},
			{Name: "started_at", Type: "timestamptz", Comment: "这一轮审批开始时间", NotNull: true, Default: "now()"},
			{Name: "executing_since", Type: "timestamptz", Comment: "最后一步/驳回正在执行原逻辑的开始时间（认领），空=没有", NotNull: false},
			{Name: "executing_by", Type: "bigint", Comment: "认领人(管理员ID)", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_approval_progress_status", Columns: []string{"status", "biz_type"}, Method: "btree"},
		},
	}
}

// 审批动作（approval_records.action）。
const (
	ApprovalActionApprove = "approve"
	ApprovalActionReject  = "reject"
)

// 审批入口（approval_records.source）。
const (
	ApprovalSourceCenter = "center" // 审批中心
	ApprovalSourceLegacy = "legacy" // 原有的各类审批接口
)

// ApprovalRecord 一条审批记录：谁、哪一步、通过或驳回、意见、时间。只追加，不改不删。
type ApprovalRecord struct {
	Id         int64          `db:"id" json:"id" orm:"id,auto,pk"`
	BizType    string         `db:"biz_type" json:"biz_type" orm:"biz_type"`
	BizId      int64          `db:"biz_id" json:"biz_id" orm:"biz_id"`
	BizNo      string         `db:"biz_no" json:"biz_no" orm:"biz_no"`
	TenantId   int64          `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	Step       int            `db:"step" json:"step" orm:"step"`
	TotalSteps int            `db:"total_steps" json:"total_steps" orm:"total_steps"`
	StepName   string         `db:"step_name" json:"step_name" orm:"step_name"`
	Action     string         `db:"action" json:"action" orm:"action"`
	Final      bool           `db:"final" json:"final" orm:"final"`
	AdminId    int64          `db:"admin_id" json:"admin_id" orm:"admin_id"`
	AdminName  string         `db:"admin_name" json:"admin_name" orm:"admin_name"`
	RoleId     int64          `db:"role_id" json:"role_id" orm:"role_id"`
	RoleName   string         `db:"role_name" json:"role_name" orm:"role_name"`
	Comment    string         `db:"comment" json:"comment" orm:"comment"`
	Source     string         `db:"source" json:"source" orm:"source"`
	CreatedAt  types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for ApprovalRecord
func (*ApprovalRecord) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "approval_records",
		Schema:  "public",
		Comment: "审批记录（只追加）",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "biz_type", Type: "varchar(32)", Comment: "审批类型", NotNull: true},
			{Name: "biz_id", Type: "bigint", Comment: "单据ID(原表主键)", NotNull: true},
			{Name: "biz_no", Type: "varchar(64)", Comment: "单据编号快照(退款单号/提现单号/支付单号/开票申请号)", NotNull: true, Default: "''"},
			{Name: "tenant_id", Type: "bigint", Comment: "申请人(租户ID)", NotNull: true, Default: "0"},
			{Name: "step", Type: "integer", Comment: "第几步(从1起)", NotNull: true},
			{Name: "total_steps", Type: "integer", Comment: "当时共几步", NotNull: true},
			{Name: "step_name", Type: "varchar(64)", Comment: "步骤名称快照", NotNull: true, Default: "''"},
			{Name: "action", Type: "varchar(16)", Comment: "approve/reject", NotNull: true},
			{Name: "final", Type: "boolean", Comment: "这一条是否执行了原动作(最后一步通过或驳回)", NotNull: true, Default: "false"},
			{Name: "admin_id", Type: "bigint", Comment: "审批人(管理员ID)", NotNull: true, Default: "0"},
			{Name: "admin_name", Type: "varchar(128)", Comment: "审批人名称快照", NotNull: true, Default: "''"},
			{Name: "role_id", Type: "bigint", Comment: "审批时的角色ID", NotNull: true, Default: "0"},
			{Name: "role_name", Type: "varchar(128)", Comment: "角色名称快照", NotNull: true, Default: "''"},
			{Name: "comment", Type: "varchar(1000)", Comment: "意见", NotNull: true, Default: "''"},
			{Name: "source", Type: "varchar(16)", Comment: "center=审批中心 legacy=原接口", NotNull: true, Default: "'center'"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_approval_records_biz", Columns: []string{"biz_type", "biz_id"}, Method: "btree"},
			{Name: "idx_approval_records_admin", Columns: []string{"admin_id"}, Method: "btree"},
			{Name: "idx_approval_records_created", Columns: []string{"created_at"}, Method: "btree"},
		},
	}
}

// 对账运行状态（reconcile_runs.status）。
const (
	ReconcileRunning   = "running"
	ReconcileSucceeded = "succeeded"
	ReconcileFailed    = "failed"
)

// ReconcileRun 一次对账（只读扫描 docs/finance_reconcile.sql 那 5 项检查）。
//
// summary 是 JSON 数组：[{"no":1,"key":"chain_break","name":"检查1 …","violations":3,"detail_count":3,"truncated":false}, …]。
type ReconcileRun struct {
	Id              int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	Status          string                 `db:"status" json:"status" orm:"status"`
	TriggeredBy     int64                  `db:"triggered_by" json:"triggered_by" orm:"triggered_by"`
	TriggeredName   string                 `db:"triggered_name" json:"triggered_name" orm:"triggered_name"`
	StartedAt       types.JsonTime         `db:"started_at" json:"started_at" orm:"started_at"`
	FinishedAt      types.ZeroNullJsonTime `db:"finished_at" json:"finished_at,omitempty" orm:"finished_at"`
	DurationMs      int64                  `db:"duration_ms" json:"duration_ms" orm:"duration_ms"`
	TotalViolations int64                  `db:"total_violations" json:"total_violations" orm:"total_violations"`
	Summary         string                 `db:"summary" json:"summary" orm:"summary"`
	Error           string                 `db:"error" json:"error" orm:"error"`
	CreatedAt       types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt       types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ReconcileRun
func (*ReconcileRun) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "reconcile_runs",
		Schema:  "public",
		Comment: "对账运行记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "status", Type: "varchar(16)", Comment: "running/succeeded/failed", NotNull: true, Default: "'running'"},
			{Name: "triggered_by", Type: "bigint", Comment: "发起人(管理员ID)", NotNull: true, Default: "0"},
			{Name: "triggered_name", Type: "varchar(128)", Comment: "发起人名称快照", NotNull: true, Default: "''"},
			{Name: "started_at", Type: "timestamptz", Comment: "开始时间", NotNull: true, Default: "now()"},
			{Name: "finished_at", Type: "timestamptz", Comment: "结束时间", NotNull: false},
			{Name: "duration_ms", Type: "bigint", Comment: "耗时(毫秒)", NotNull: true, Default: "0"},
			{Name: "total_violations", Type: "bigint", Comment: "各项违规行数合计", NotNull: true, Default: "0"},
			{Name: "summary", Type: "jsonb", Comment: "各项检查结果", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "error", Type: "varchar(1000)", Comment: "失败原因", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 同一时刻最多一次对账在跑（多副本也一样）
			{Name: "uk_reconcile_runs_running", Columns: []string{"status"}, Unique: true, Method: "btree", Where: "status = 'running'"},
		},
	}
}

// ReconcileDiff 一次对账某项检查的一行差异明细（每项最多存 ReconcileDetailLimit 行，违规行数以 summary 为准）。
type ReconcileDiff struct {
	Id        int64          `db:"id" json:"id" orm:"id,auto,pk"`
	RunId     int64          `db:"run_id" json:"run_id" orm:"run_id"`
	CheckNo   int            `db:"check_no" json:"check_no" orm:"check_no"`
	RefType   string         `db:"ref_type" json:"ref_type" orm:"ref_type"`
	RefId     int64          `db:"ref_id" json:"ref_id" orm:"ref_id"`
	Detail    string         `db:"detail" json:"detail" orm:"detail"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for ReconcileDiff
func (*ReconcileDiff) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "reconcile_diffs",
		Schema:  "public",
		Comment: "对账差异明细",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "run_id", Type: "bigint", Comment: "对账ID(reconcile_runs.id)", NotNull: true},
			{Name: "check_no", Type: "smallint", Comment: "第几项检查(1-5)", NotNull: true},
			{Name: "ref_type", Type: "varchar(32)", Comment: "指向的业务表", NotNull: true, Default: "''"},
			{Name: "ref_id", Type: "bigint", Comment: "指向的业务行ID", NotNull: true, Default: "0"},
			{Name: "detail", Type: "jsonb", Comment: "差异内容", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_reconcile_diffs_run", Columns: []string{"run_id", "check_no", "id"}, Method: "btree"},
		},
	}
}
