// 手写实体（无 proto 源）：电子合同（点击签署式）。
//
// 订单支付成功后按模板自动生成待签合同（config 表 contract.template，
// 变量替换出条款快照存 content）；租户在线勾选签署，记录签署时间/IP/UA。
// 属"轻量电子合同"：留痕与告知义务，非 CA 数字签名。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// Contract entity
type Contract struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 关联订单 【可空】
	OrderId zeronull.Int8 `db:"order_id" json:"order_id,omitempty" orm:"order_id"`
	// 合同编号
	ContractNo string `db:"contract_no" json:"contract_no" orm:"contract_no"`
	// 标题
	Title string `db:"title" json:"title" orm:"title"`
	// 条款快照（已完成变量替换的全文）
	Content string `db:"content" json:"content" orm:"content"`
	// 状态: 0待签署 1已签署
	Status int16 `db:"status" json:"status" orm:"status"`
	// 签署时间 【可空】
	SignedAt types.ZeroNullJsonTime `db:"signed_at" json:"signed_at,omitempty" orm:"signed_at"`
	// 签署 IP 【可空】
	SignIp zeronull.Text `db:"sign_ip" json:"sign_ip,omitempty" orm:"sign_ip"`
	// 签署 UA 【可空】
	SignUa zeronull.Text `db:"sign_ua" json:"sign_ua,omitempty" orm:"sign_ua"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for Contract
func (*Contract) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "contracts",
		Schema:  "public",
		Comment: "电子合同",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "order_id", Type: "bigint", Comment: "关联订单", NotNull: false},
			{Name: "contract_no", Type: "varchar(64)", Comment: "合同编号", NotNull: true},
			{Name: "title", Type: "varchar(255)", Comment: "标题", NotNull: true},
			{Name: "content", Type: "text", Comment: "条款快照", NotNull: true},
			{Name: "status", Type: "smallint", Comment: "状态: 0待签署 1已签署", NotNull: true, Default: "0"},
			{Name: "signed_at", Type: "timestamptz", Comment: "签署时间", NotNull: false},
			{Name: "sign_ip", Type: "varchar(64)", Comment: "签署 IP", NotNull: false},
			{Name: "sign_ua", Type: "varchar(255)", Comment: "签署 UA", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_contracts_tenant", Columns: []string{"tenant_id"}, Unique: false, Method: "btree"},
			{Name: "uk_contracts_order", Columns: []string{"order_id"}, Unique: true, Method: "btree"},
		},
	}
}

// IcpFiling entity 备案申请（工单式流转）
type IcpFiling struct {
	// 主键ID
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 租户ID
	TenantId int64 `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	// 备案域名
	Domain string `db:"domain" json:"domain" orm:"domain"`
	// 主体类型: 1个人 2企业
	OrgType int16 `db:"org_type" json:"org_type" orm:"org_type"`
	// 主体名称
	OrgName string `db:"org_name" json:"org_name" orm:"org_name"`
	// 联系人
	ContactName string `db:"contact_name" json:"contact_name" orm:"contact_name"`
	// 联系电话
	ContactPhone string `db:"contact_phone" json:"contact_phone" orm:"contact_phone"`
	// 状态: 0草稿 1已提交 2审核中 3已备案 4驳回
	Status int16 `db:"status" json:"status" orm:"status"`
	// 备案号 【可空】
	FilingNo zeronull.Text `db:"filing_no" json:"filing_no,omitempty" orm:"filing_no"`
	// 审核备注/驳回原因 【可空】
	Remark zeronull.Text `db:"remark" json:"remark,omitempty" orm:"remark"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for IcpFiling
func (*IcpFiling) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "icp_filings",
		Schema:  "public",
		Comment: "备案申请",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "domain", Type: "varchar(255)", Comment: "备案域名", NotNull: true},
			{Name: "org_type", Type: "smallint", Comment: "主体类型", NotNull: true, Default: "1"},
			{Name: "org_name", Type: "varchar(128)", Comment: "主体名称", NotNull: true},
			{Name: "contact_name", Type: "varchar(64)", Comment: "联系人", NotNull: true, Default: "''"},
			{Name: "contact_phone", Type: "varchar(32)", Comment: "联系电话", NotNull: true, Default: "''"},
			{Name: "status", Type: "smallint", Comment: "状态", NotNull: true, Default: "0"},
			{Name: "filing_no", Type: "varchar(64)", Comment: "备案号", NotNull: false},
			{Name: "remark", Type: "varchar(500)", Comment: "审核备注", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_icp_filings_tenant", Columns: []string{"tenant_id"}, Unique: false, Method: "btree"},
			{Name: "idx_icp_filings_status", Columns: []string{"status"}, Unique: false, Method: "btree"},
		},
	}
}
