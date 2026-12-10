// 手写实体（无 proto 源）：2.6.0.0 实名认证（需求表 #12）新加的两张表。
//
// 全部是**新表**，不改任何已有表的列：
//   - 商品的实名要求单独一张 1:1 表，不加在 products 上：products 的仓储写入是 RETURNING * +
//     按列名严格扫描，多一列，换回旧版本后建商品 / 改商品直接报错，回滚就不安全了（同 service_instances 的规矩）。
//   - 实名状态的手工变更单独留一份记录，不只写 operation_records：操作日志页能删日志，
//     这份记录没有删除接口，「谁、什么时候、从什么改成什么、为什么」查得回来。
//
// 两张表两个版本都建（与 docs/editions.md「数据表照旧两种构建都建」一致）：商品实名要求只在商业版读写，
// 社区版里这张表是空的；实名状态的手工设置两个版本都有。
//
// 回滚：两张表没有被任何旧代码引用，换回旧版本二进制即可。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	"Printf/backend_template/pkg/postgres/types"
)

// ProductCompliance 商品的合规要求（1:1 products，主键 product_id = products.id）。
//
// 目前只有「实名要求」一项，取值同可用区的 ZonePolicyInherit / On / Off：
// inherit 不按商品设置（看可用区，可用区也跟随就看全站开关）、on 必须实名、off 不需要。
// 没有这一行 = inherit。生效顺序见 biz/service/zone_policy/product.go。
type ProductCompliance struct {
	ProductId      int64          `db:"product_id" json:"product_id" orm:"product_id,pk"`
	RealnamePolicy string         `db:"realname_policy" json:"realname_policy" orm:"realname_policy"`
	UpdatedBy      int64          `db:"updated_by" json:"updated_by" orm:"updated_by"`
	CreatedAt      types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt      types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProductCompliance
func (*ProductCompliance) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "product_compliance",
		Schema:  "public",
		Comment: "商品合规要求（实名要求）",
		Columns: []migrate.ColumnMeta{
			{Name: "product_id", Type: "bigint", Comment: "商品ID(products.id)", NotNull: true, IsPK: true},
			{Name: "realname_policy", Type: "varchar(8)", Comment: "实名要求 inherit/on/off", NotNull: true, Default: "'inherit'"},
			{Name: "updated_by", Type: "bigint", Comment: "最后修改的管理员ID", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}

// 实名状态变更记录的来源（tenant_real_name_logs.source）。
const (
	TenantRealNameLogSourceAdminSet = "admin_set" // 后台「设置实名状态」
)

// TenantRealNameLog 租户实名状态的后台手工变更记录（只增不改不删）。
type TenantRealNameLog struct {
	Id         int64          `db:"id" json:"id" orm:"id,auto,pk"`
	TenantId   int64          `db:"tenant_id" json:"tenant_id" orm:"tenant_id"`
	FromStatus int16          `db:"from_status" json:"from_status" orm:"from_status"`
	ToStatus   int16          `db:"to_status" json:"to_status" orm:"to_status"`
	Reason     string         `db:"reason" json:"reason" orm:"reason"`
	AdminId    int64          `db:"admin_id" json:"admin_id" orm:"admin_id"`
	AdminName  string         `db:"admin_name" json:"admin_name" orm:"admin_name"`
	Source     string         `db:"source" json:"source" orm:"source"`
	Ip         string         `db:"ip" json:"ip" orm:"ip"`
	CreatedAt  types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for TenantRealNameLog
func (*TenantRealNameLog) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "tenant_real_name_logs",
		Schema:  "public",
		Comment: "租户实名状态手工变更记录",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "tenant_id", Type: "bigint", Comment: "租户ID", NotNull: true},
			{Name: "from_status", Type: "smallint", Comment: "改之前的实名状态", NotNull: true},
			{Name: "to_status", Type: "smallint", Comment: "改之后的实名状态", NotNull: true},
			{Name: "reason", Type: "varchar(512)", Comment: "原因", NotNull: true, Default: "''"},
			{Name: "admin_id", Type: "bigint", Comment: "操作的管理员ID", NotNull: true, Default: "0"},
			{Name: "admin_name", Type: "varchar(64)", Comment: "操作的管理员用户名（快照）", NotNull: true, Default: "''"},
			{Name: "source", Type: "varchar(16)", Comment: "来源 admin_set", NotNull: true, Default: "'admin_set'"},
			{Name: "ip", Type: "varchar(64)", Comment: "操作IP", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_tenant_real_name_logs_tenant", Columns: []string{"tenant_id", "id"}, Method: "btree"},
		},
	}
}
