// 手写实体（无 proto 源）：客户自助实例过户（商业版）。
//
// 一条记录 = 一次"A 把实例转给 B"的申请。B 接受才生效；A 在 B 处理前可撤回；
// 72 小时没人处理自动失效；管理端可强制取消。同一台实例同时只能有一条待处理
// （uk_instance_transfers_pending 部分唯一索引兜底并发）。
//
// 实例名称、续费价、到期时间在发起时快照一份：过户完成后 A 再看这条记录，
// 只能看到发起时的样子，看不到 B 后来改的名字。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 过户状态
const (
	TransferStatusPending        = "pending"         // 待对方接受
	TransferStatusAccepted       = "accepted"        // 已接受（已生效）
	TransferStatusRejected       = "rejected"        // 对方已拒绝
	TransferStatusCancelled      = "cancelled"       // 发起方已撤回
	TransferStatusExpired        = "expired"         // 超时失效
	TransferStatusAdminCancelled = "admin_cancelled" // 管理员强制取消
)

// InstanceTransfer entity
type InstanceTransfer struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 过户单号
	TransferNo string `db:"transfer_no" json:"transfer_no" orm:"transfer_no"`
	// 服务实例ID
	ServiceInstanceId int64 `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id"`
	// 转出方租户
	FromTenantId int64 `db:"from_tenant_id" json:"from_tenant_id" orm:"from_tenant_id"`
	// 转入方租户
	ToTenantId int64 `db:"to_tenant_id" json:"to_tenant_id" orm:"to_tenant_id"`
	// 发起人用户ID
	FromUserId int64 `db:"from_user_id" json:"from_user_id" orm:"from_user_id"`
	// 转入方用户ID（按账号/手机/邮箱定位到的那个人）
	ToUserId int64 `db:"to_user_id" json:"to_user_id" orm:"to_user_id"`
	// 发起方填的对方标识（已打码，只给发起方看）
	TargetHint string `db:"target_hint" json:"target_hint" orm:"target_hint"`
	// 状态
	Status string `db:"status" json:"status" orm:"status"`
	// 发起方留言
	Remark string `db:"remark" json:"remark" orm:"remark"`
	// 实例名称快照
	InstanceName string `db:"instance_name" json:"instance_name" orm:"instance_name"`
	// 实例编号快照
	InstanceNo string `db:"instance_no" json:"instance_no" orm:"instance_no"`
	// 续费单周期价快照
	RenewalPrice string `db:"renewal_price" json:"renewal_price" orm:"renewal_price"`
	// 计费周期快照
	BillingCycle string `db:"billing_cycle" json:"billing_cycle" orm:"billing_cycle"`
	// 实例到期时间快照 【可空】
	InstanceExpiresAt types.ZeroNullJsonTime `db:"instance_expires_at" json:"instance_expires_at,omitempty" orm:"instance_expires_at"`
	// 处理截止时间（发起 + 72 小时）
	ExpiresAt types.JsonTime `db:"expires_at" json:"expires_at" orm:"expires_at"`
	// 处理时间 【可空】
	HandledAt types.ZeroNullJsonTime `db:"handled_at" json:"handled_at,omitempty" orm:"handled_at"`
	// 处理人类型（user/admin/system）
	HandledByType string `db:"handled_by_type" json:"handled_by_type" orm:"handled_by_type"`
	// 处理人ID
	HandledById int64 `db:"handled_by_id" json:"handled_by_id" orm:"handled_by_id"`
	// 处理说明（管理员取消原因等）
	HandleNote string `db:"handle_note" json:"handle_note" orm:"handle_note"`
	// 生效时作废的转出方账单ID
	VoidedInvoiceIds types.ANY `db:"voided_invoice_ids" json:"voided_invoice_ids" orm:"voided_invoice_ids"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for InstanceTransfer
func (*InstanceTransfer) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "instance_transfers",
		Schema:  "public",
		Comment: "实例过户",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "transfer_no", Type: "varchar(32)", Comment: "过户单号", NotNull: true},
			{Name: "service_instance_id", Type: "bigint", Comment: "服务实例ID", NotNull: true},
			{Name: "from_tenant_id", Type: "bigint", Comment: "转出方租户", NotNull: true},
			{Name: "to_tenant_id", Type: "bigint", Comment: "转入方租户", NotNull: true},
			{Name: "from_user_id", Type: "bigint", Comment: "发起人", NotNull: true, Default: "0"},
			{Name: "to_user_id", Type: "bigint", Comment: "转入方用户", NotNull: true, Default: "0"},
			{Name: "target_hint", Type: "varchar(128)", Comment: "对方标识(打码)", NotNull: true, Default: "''"},
			{Name: "status", Type: "varchar(16)", Comment: "状态", NotNull: true, Default: "'pending'"},
			{Name: "remark", Type: "varchar(255)", Comment: "发起方留言", NotNull: true, Default: "''"},
			{Name: "instance_name", Type: "varchar(256)", Comment: "实例名称快照", NotNull: true, Default: "''"},
			{Name: "instance_no", Type: "varchar(64)", Comment: "实例编号快照", NotNull: true, Default: "''"},
			{Name: "renewal_price", Type: "numeric(12,2)", Comment: "续费价快照", NotNull: true, Default: "0"},
			{Name: "billing_cycle", Type: "varchar(32)", Comment: "计费周期快照", NotNull: true, Default: "''"},
			{Name: "instance_expires_at", Type: "timestamptz", Comment: "到期时间快照", NotNull: false},
			{Name: "expires_at", Type: "timestamptz", Comment: "处理截止时间", NotNull: true},
			{Name: "handled_at", Type: "timestamptz", Comment: "处理时间", NotNull: false},
			{Name: "handled_by_type", Type: "varchar(16)", Comment: "处理人类型", NotNull: true, Default: "''"},
			{Name: "handled_by_id", Type: "bigint", Comment: "处理人ID", NotNull: true, Default: "0"},
			{Name: "handle_note", Type: "text", Comment: "处理说明", NotNull: true, Default: "''"},
			{Name: "voided_invoice_ids", Type: "jsonb", Comment: "作废的账单ID", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_instance_transfers_no", Columns: []string{"transfer_no"}, Unique: true, Method: "btree"},
			{Name: "uk_instance_transfers_pending", Columns: []string{"service_instance_id"}, Unique: true, Method: "btree", Where: "status = 'pending'"},
			{Name: "idx_instance_transfers_from", Columns: []string{"from_tenant_id", "created_at"}, Method: "btree"},
			{Name: "idx_instance_transfers_to", Columns: []string{"to_tenant_id", "created_at"}, Method: "btree"},
			{Name: "idx_instance_transfers_expire", Columns: []string{"status", "expires_at"}, Method: "btree"},
		},
	}
}
