// 本文件手写，不由 protoc-gen-entity 生成（生成器只写 *.entity.go 且需要 proto 源）。
// 实名核验流水表：记录每一次向第三方渠道发起的核验，以及管理端人工审批的兜底动作。
//
// 为什么单独一张表而不是往 tenants 上加列：
//   - 支付宝身份认证**按次真实扣费**，必须能查「这个租户到底发起过几次、每次什么结果」；
//   - certify_id → tenant 的反查是回跳后查结果的必经之路，塞 jsonb 里没法建唯一索引；
//   - 人工审批（通过/驳回 + 理由 + 操作人）本身就该留痕，覆盖式写 tenants 会丢历史。
//
// 证件号存两份，缺一不可：
//   - CertNoMask  掩码明文，一切**用户可见**的地方只用它；
//   - CertNoEnc   全量号密文（bytea），只有拿到 realname:view_full 权限的管理员
//     才能解密查看，且每次查看都写审计日志。
//
// 为什么要留全量号（2026-07 老板拍板）：国内 IDC 按《网络安全法》第 24/28 条
// 有留存真实身份信息、并在公安机关依法调证时予以技术支持和协助的义务。
// 只有掩码时，调证请求来了平台交不出东西。
// 为什么加密而不是加一列明文：库备份/慢查询日志/误开的只读账号都会把明文带出去，
// 密钥独立于库（APP_SECURITY_REAL_KYC_*），拖库拿不到号。
// 加解密沿用 real.r_kyc 那一套 globals.RealKycCipher，不另造第二套密钥体系。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 核验记录状态。
const (
	RealNameVerifyStatusPending  int16 = 1 // 进行中（已建单，等用户在渠道侧完成）
	RealNameVerifyStatusPassed   int16 = 2 // 通过
	RealNameVerifyStatusRejected int16 = 3 // 未通过（渠道判否，或管理员驳回）
)

// 核验发起方式。
const (
	RealNameVerifySourcePlugin int16 = 1 // 第三方渠道插件
	RealNameVerifySourceManual int16 = 2 // 管理端人工审批（兜底）
)

// RealNameVerification entity
type RealNameVerification struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 来源: 1插件 2人工
	Source int16 `db:"source" json:"source" orm:"source"`
	// 渠道插件名（人工审批时为 manual）
	Provider string `db:"provider" json:"provider" orm:"provider"`
	// 商户侧唯一标识（幂等键，32位字母数字） 【可空】
	OuterOrderNo zeronull.Text `db:"outer_order_no" json:"outer_order_no,omitempty" orm:"outer_order_no"`
	// 渠道侧核验单标识 【可空】
	CertifyId zeronull.Text `db:"certify_id" json:"certify_id,omitempty" orm:"certify_id"`
	// 真实姓名 【可空】
	CertName zeronull.Text `db:"cert_name" json:"cert_name,omitempty" orm:"cert_name"`
	// 证件号掩码（如 110***********1234），用户可见的唯一形态 【可空】
	CertNoMask zeronull.Text `db:"cert_no_mask" json:"cert_no_mask,omitempty" orm:"cert_no_mask"`
	// 证件号全量密文（globals.RealKycCipher 加密）。
	// json 标签是 "-"：这个结构体一旦被序列化进任何响应，密文都不该出现在报文里。
	// 【可空】——本列上线前的历史记录没有全量号，保持 NULL，不回填假数据。
	CertNoEnc []byte `db:"cert_no_enc" json:"-" orm:"cert_no_enc"`
	// 状态: 1进行中 2通过 3未通过
	Status int16 `db:"status" json:"status" orm:"status"`
	// 未通过原因 / 驳回理由 / 审批备注 【可空】
	Reason zeronull.Text `db:"reason" json:"reason,omitempty" orm:"reason"`
	// 人工审批的管理员ID（0 表示非人工）
	ReviewedBy int64 `db:"reviewed_by" json:"reviewed_by" orm:"reviewed_by"`
	// 结论时间 【可空】
	FinishedAt types.ZeroNullJsonTime `db:"finished_at" json:"finished_at,omitempty" orm:"finished_at"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for RealNameVerification
func (*RealNameVerification) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "real_name_verifications",
		Schema:  "public",
		Comment: "",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "source", Type: "smallint", Comment: "来源: 1插件 2人工", NotNull: true, Default: "1"},
			{Name: "provider", Type: "varchar(64)", Comment: "渠道插件名", NotNull: true},
			{Name: "outer_order_no", Type: "varchar(64)", Comment: "商户侧唯一标识", NotNull: false},
			{Name: "certify_id", Type: "varchar(128)", Comment: "渠道侧核验单标识", NotNull: false},
			{Name: "cert_name", Type: "varchar(64)", Comment: "真实姓名", NotNull: false},
			{Name: "cert_no_mask", Type: "varchar(64)", Comment: "证件号掩码", NotNull: false},
			{Name: "cert_no_enc", Type: "bytea", Comment: "证件号全量密文(RealKycCipher)", NotNull: false},
			{Name: "status", Type: "smallint", Comment: "状态: 1进行中 2通过 3未通过", NotNull: true, Default: "1"},
			{Name: "reason", Type: "varchar(512)", Comment: "未通过原因/驳回理由/审批备注", NotNull: false},
			{Name: "reviewed_by", Type: "bigint", Comment: "人工审批管理员ID", NotNull: true, Default: "0"},
			{Name: "finished_at", Type: "timestamptz", Comment: "结论时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_real_name_verifications_outer_no", Columns: []string{"outer_order_no"}, Unique: true, Method: "btree"},
			{Name: "uk_real_name_verifications_certify_id", Columns: []string{"certify_id"}, Unique: true, Method: "btree"},
			{Name: "idx_real_name_verifications_tenant", Columns: []string{"tenant_id", "status"}, Unique: false, Method: "btree"},
		},
	}
}
