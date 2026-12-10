// 手写实体（无 proto 源）：线路（后台改造第三步一期）。
//
// 线路挂在可用区（resource_domains 里有上级的那一行）下面，所有业务线共用一张表。代码里一律叫 route：
// line 已经被「业务线」占了（productline_service、line_key），见 CLAUDE.md 的命名约定。
//
// 全部是**新表**，不给任何已有表加列：
//   - 实例归哪条线路记在 service_instance_routes（1:1 service_instances），而不是给 service_instances 加 route_id 列。
//     原因：旧版本代码对 service_instances / cart_items 有 `RETURNING *` + 严格按列名扫描
//     （postgres.RowToStructByName），表里多出一列，换回旧版本后建实例、加购物车直接报
//     「struct doesn't have corresponding row field」——回滚就不安全了。新表旧代码根本不碰。
//   - 购物车上的线路记在 cart_items.specs 的内部键 _route_id / _domain_id 里（旧版本结算时会剔除 _ 开头的键）。
//   - 订单项上的线路和可用区一样记在 order_items.specs_snapshot 的 _route_id / _domain_id 里。
//
// 回滚：换回旧版本二进制即可（这几张表旧代码不认识，直接忽略）；要清掉数据见 docs/route_rollback.sql。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 线路可见范围（routes.visibility）。
const (
	RouteVisibleAll      int16 = 0 // 不限
	RouteVisibleMember   int16 = 1 // 仅会员：本站直接注册的客户（不是已审核的代理商；开放供货 API、V10 兼容层都要求代理商身份，自然排除）
	RouteVisibleReseller int16 = 2 // 仅代理商：已审核的代理商（resellers.status=2）
)

// 线路状态（routes.status）。
const (
	RouteStatusEnabled  int16 = 1 // 启用
	RouteStatusDisabled int16 = 2 // 停用：选购页不列出、不能新购；已买实例的续费 / 升级只看各自的开关
)

// Route 线路。
type Route struct {
	Id     int64  `db:"id" json:"id" orm:"id,auto,pk"`
	ZoneId int64  `db:"zone_id" json:"zone_id" orm:"zone_id"`
	Name   string `db:"name" json:"name" orm:"name"`
	// Code 全库唯一；软删时改成 code~id 腾出原编码
	Code     string `db:"code" json:"code" orm:"code"`
	Subtitle string `db:"subtitle" json:"subtitle" orm:"subtitle"`
	// BusinessLines 适用业务线的 line_key 列表（vm / dedicated / cl-3…），空数组 = 全部业务线
	BusinessLines []string `db:"business_lines" json:"business_lines" orm:"business_lines"`
	// UpstreamParams 这条线路在上游 / 插件里的位置参数：键 → 值。一期只用来注入商品的同名规格
	// （魔方 V10 的 line_id、data_center_id），其余键（PVE bridge、PVE Cloud ip_pool…）只存储，二期开通时用。
	UpstreamParams map[string]string `db:"upstream_params" json:"upstream_params" orm:"upstream_params"`
	// UpstreamLabels 同样的键 → 名称快照
	UpstreamLabels map[string]string `db:"upstream_labels" json:"upstream_labels" orm:"upstream_labels"`
	ShowFront      bool              `db:"show_front" json:"show_front" orm:"show_front"`
	AllowNew       bool              `db:"allow_new" json:"allow_new" orm:"allow_new"`
	AllowUpgrade   bool              `db:"allow_upgrade" json:"allow_upgrade" orm:"allow_upgrade"`
	AllowRenew     bool              `db:"allow_renew" json:"allow_renew" orm:"allow_renew"`
	Visibility     int16             `db:"visibility" json:"visibility" orm:"visibility"`
	// RetainDays 到期 / 欠费停机后的保留天数；空 = 跟随全站（billing.retain_days）
	RetainDays *int32                 `db:"retain_days" json:"retain_days" orm:"retain_days"`
	SortOrder  int32                  `db:"sort_order" json:"sort_order" orm:"sort_order"`
	Status     int16                  `db:"status" json:"status" orm:"status"`
	CreatedAt  types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt  types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
	DeletedAt  types.ZeroNullJsonTime `db:"deleted_at" json:"deleted_at,omitempty" orm:"deleted_at"`
}

// TableMeta returns the table metadata for Route
func (*Route) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "routes",
		Schema:  "public",
		Comment: "线路",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "线路ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "zone_id", Type: "bigint", Comment: "可用区ID(resource_domains.id)", NotNull: true},
			{Name: "name", Type: "varchar(64)", Comment: "名称", NotNull: true},
			{Name: "code", Type: "varchar(80)", Comment: "编码（全库唯一）", NotNull: true},
			{Name: "subtitle", Type: "varchar(255)", Comment: "选购页副标题", NotNull: true, Default: "''"},
			{Name: "business_lines", Type: "jsonb", Comment: "适用业务线 line_key 列表，空=全部", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "upstream_params", Type: "jsonb", Comment: "上游位置参数：键→值", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "upstream_labels", Type: "jsonb", Comment: "上游位置参数：键→名称快照", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "show_front", Type: "boolean", Comment: "前台显示", NotNull: true, Default: "true"},
			{Name: "allow_new", Type: "boolean", Comment: "允许新购", NotNull: true, Default: "true"},
			{Name: "allow_upgrade", Type: "boolean", Comment: "允许升级", NotNull: true, Default: "true"},
			{Name: "allow_renew", Type: "boolean", Comment: "允许续费", NotNull: true, Default: "true"},
			{Name: "visibility", Type: "smallint", Comment: "可见范围 0不限 1仅会员 2仅代理商", NotNull: true, Default: "0"},
			{Name: "retain_days", Type: "integer", Comment: "停机后保留天数，空=跟随全站", NotNull: false},
			{Name: "sort_order", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态 1启用 2停用", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
			{Name: "deleted_at", Type: "timestamptz", Comment: "删除时间", NotNull: false},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_routes_code", Columns: []string{"code"}, Unique: true, Method: "btree"},
			{Name: "idx_routes_zone", Columns: []string{"zone_id"}, Method: "btree"},
		},
	}
}

// ProductRoute 商品可售范围：商品勾了哪些线路。某个商品一行都没有 = 老模式（不选线路）。
type ProductRoute struct {
	ProductId int64          `db:"product_id" json:"product_id" orm:"product_id,pk"`
	RouteId   int64          `db:"route_id" json:"route_id" orm:"route_id,pk"`
	SortOrder int32          `db:"sort_order" json:"sort_order" orm:"sort_order"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProductRoute
func (*ProductRoute) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "product_routes",
		Schema:  "public",
		Comment: "商品可售范围（勾选的线路）",
		Columns: []migrate.ColumnMeta{
			{Name: "product_id", Type: "bigint", Comment: "商品ID", NotNull: true, IsPK: true},
			{Name: "route_id", Type: "bigint", Comment: "线路ID", NotNull: true, IsPK: true},
			{Name: "sort_order", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_product_routes_route", Columns: []string{"route_id"}, Method: "btree"},
		},
	}
}

// 实例归线路的来源（service_instance_routes.source）。
const (
	InstanceRouteFromOrder  = "order"  // 开通时从订单项快照写入
	InstanceRouteFromAssign = "assign" // 管理员用「归线路」工具打的标签
)

// ServiceInstanceRoute 实例归哪条线路（1:1 service_instances）。
type ServiceInstanceRoute struct {
	ServiceInstanceId int64          `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id,pk"`
	RouteId           int64          `db:"route_id" json:"route_id" orm:"route_id"`
	ZoneId            int64          `db:"zone_id" json:"zone_id" orm:"zone_id"`
	Source            string         `db:"source" json:"source" orm:"source"`
	CreatedAt         types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt         types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ServiceInstanceRoute
func (*ServiceInstanceRoute) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "service_instance_routes",
		Schema:  "public",
		Comment: "实例所属线路",
		Columns: []migrate.ColumnMeta{
			{Name: "service_instance_id", Type: "bigint", Comment: "实例ID", NotNull: true, IsPK: true},
			{Name: "route_id", Type: "bigint", Comment: "线路ID", NotNull: true},
			{Name: "zone_id", Type: "bigint", Comment: "可用区ID（写入时线路所在的可用区）", NotNull: true, Default: "0"},
			{Name: "source", Type: "varchar(16)", Comment: "order/assign", NotNull: true, Default: "'order'"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_service_instance_routes_route", Columns: []string{"route_id"}, Method: "btree"},
		},
	}
}
