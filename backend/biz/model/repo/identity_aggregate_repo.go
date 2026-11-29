// 身份聚合仓储 - 把 tenant_id 批量翻译成「租户名 + 归属用户」
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// TenantIdentity 一个租户的展示身份。
// orders/payments/invoices 等业务表只存 tenant_id，管理端列表要展示的
// 租户名与归属用户名都不在本表上，靠这个结构一次性带回来。
type TenantIdentity struct {
	TenantId   int64  `db:"tenant_id"`
	TenantName string `db:"tenant_name"`
	UserId     int64  `db:"user_id"`
	Username   string `db:"username"`
}

// FindTenantIdentities 按 tenant_id 批量取身份，返回 tenant_id -> 身份。
//
// 三条设计约束，改动前先读：
//
//  1. 一次查询，与行数无关。tenants 与 users 用 LEFT JOIN 一次带回，
//     调用方一页 N 行只会多出这一条 SQL；逐行 FindByID 那种写法在
//     管理端跨租户列表上就是 N+1（每行租户都不同，缓存命中率为 0）。
//  2. 不过滤 deleted_at。租户注销 / 用户注销之后历史订单还在，
//     过滤掉的结果是运营翻历史单只能看到 "#311"，反而更难查是谁的单。
//     这里只做展示翻译、不做鉴权，读到已软删的名字没有越权风险；
//     "该租户还在不在" 由 status / 租户详情页回答，不该靠名字空不空来暗示。
//  3. LEFT JOIN 而不是 INNER：租户的 user_id 指向的用户行万一被硬删，
//     INNER 会让这一整行租户连名字都查不出来。
//
// = ANY(?) 只占 1 个绑定参数（数组整体作为一个参数传下去），
// 不受 PostgreSQL 每条语句 65535 个参数的限制；
// 即使某个列表 limit 放到 1000，去重后的数组也不过几 KB。
func FindTenantIdentities(ctx context.Context, tenantIds []int64) map[int64]TenantIdentity {
	ids := dedupPositive(tenantIds)
	if len(ids) == 0 {
		return map[int64]TenantIdentity{}
	}
	sb := pgq.Select(
		"t.id AS tenant_id",
		"t.name AS tenant_name",
		"t.user_id AS user_id",
		"COALESCE(u.username, '') AS username",
	).From("tenants AS t").
		LeftJoin("users AS u ON u.id = t.user_id").
		Where(pgq.Expr("t.id = ANY(?)", ids))

	rows, ok := postgres.Select[TenantIdentity](ctx, globals.DB.Pool, sb)
	if !ok {
		// 查不到就返回空表，调用方回填不到的行保持原样。
		// 富化失败不该把整页列表打成错误：金额、单号这些主数据是全的
		return map[int64]TenantIdentity{}
	}
	out := make(map[int64]TenantIdentity, len(rows))
	for _, r := range rows {
		out[r.TenantId] = r
	}
	return out
}

// UserIdentity 一个用户的展示身份
type UserIdentity struct {
	UserId   int64  `db:"user_id"`
	Username string `db:"username"`
	Nickname string `db:"nickname"`
}

// FindAdminIdentities 按管理员 ID 批量取用户名/昵称，返回 admin_id -> 身份。
//
// operation_records.user_id 的外键指向 admins 而不是 users
// （fk_operation_records_user_id REFERENCES admins(id)），所以操作日志的
// 操作人必须查这张表；查 users 会张冠李戴，两张表的 ID 空间是独立的。
//
// admins 的软删标记是 deleted 布尔列而不是 deleted_at，同样不过滤：
// 审计日志的意义就在于离职管理员干过什么也查得到。
func FindAdminIdentities(ctx context.Context, adminIds []int64) map[int64]UserIdentity {
	ids := dedupPositive(adminIds)
	if len(ids) == 0 {
		return map[int64]UserIdentity{}
	}
	sb := pgq.Select(
		"id AS user_id",
		"username",
		"COALESCE(nickname, '') AS nickname",
	).From("admins").Where(pgq.Expr("id = ANY(?)", ids))

	rows, ok := postgres.Select[UserIdentity](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]UserIdentity{}
	}
	out := make(map[int64]UserIdentity, len(rows))
	for _, r := range rows {
		out[r.UserId] = r
	}
	return out
}

// FindTenantIdsByInstanceIds 按 service_instance_id 批量取所属 tenant_id。
// usage_records 没有 tenant_id 列，归属只能经服务实例反查，
// 所以用量列表比别的列表多这一跳（仍是固定 2 次查询，与行数无关）。
func FindTenantIdsByInstanceIds(ctx context.Context, instanceIds []int64) map[int64]int64 {
	ids := dedupPositive(instanceIds)
	if len(ids) == 0 {
		return map[int64]int64{}
	}
	type instanceTenant struct {
		Id       int64 `db:"id"`
		TenantId int64 `db:"tenant_id"`
	}
	sb := pgq.Select("id", "tenant_id").From("service_instances").
		Where(pgq.Expr("id = ANY(?)", ids))
	rows, ok := postgres.Select[instanceTenant](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]int64{}
	}
	out := make(map[int64]int64, len(rows))
	for _, r := range rows {
		out[r.Id] = r.TenantId
	}
	return out
}

// ServiceInstanceRef 一个服务实例的展示引用：名字 + 归属租户。
// usage_records 只有 service_instance_id，既没有实例名也没有 tenant_id，
// 两样都得经这张表一次带回，所以合成一个引用而不是查两遍。
type ServiceInstanceRef struct {
	Id       int64  `db:"id"`
	Name     string `db:"name"`
	TenantId int64  `db:"tenant_id"`
}

// FindServiceInstanceRefs 按 service_instance_id 批量取实例名与归属租户，返回 id -> 引用。
//
// 与 FindTenantIdsByInstanceIds 的区别是多带一个 name：用量列表既要 tenant_id
// 反查租户身份，又要展示实例名，合并成一次查询而不是查两遍同一张表。
//
// 过滤 deleted_at IS NULL 与本文件其它「不过滤软删」的身份查询相反，是有意的：
// 实例名只是展示，实例被软删后这一行 service_instance_name 留空即可，
// 且用量记录挂在软删实例上属异常，展示上不必替它兜底出名字。
func FindServiceInstanceRefs(ctx context.Context, instanceIds []int64) map[int64]ServiceInstanceRef {
	ids := dedupPositive(instanceIds)
	if len(ids) == 0 {
		return map[int64]ServiceInstanceRef{}
	}
	sb := pgq.Select("id", "COALESCE(name, '') AS name", "tenant_id").
		From("service_instances").
		Where(pgq.Expr("id = ANY(?)", ids)).
		Where(pgq.Expr("deleted_at IS NULL"))
	rows, ok := postgres.Select[ServiceInstanceRef](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]ServiceInstanceRef{}
	}
	out := make(map[int64]ServiceInstanceRef, len(rows))
	for _, r := range rows {
		out[r.Id] = r
	}
	return out
}

// FindOrderNos 按 order_id 批量取订单号，返回 id -> order_no。
//
// payments.related_id（related_type='order' 时）只有订单 ID，支付列表要展示的
// 订单号在 orders 表上。原来只回填了 order_id、order_no 恒为空，前端支付列表
// 「关联订单」列显示的是 ID 而不是人能核对的单号。
//
// 不过滤 orders.deleted_at：历史支付对应的订单即便注销，运营翻账仍要看到是哪张单。
func FindOrderNos(ctx context.Context, orderIds []int64) map[int64]string {
	ids := dedupPositive(orderIds)
	if len(ids) == 0 {
		return map[int64]string{}
	}
	type orderNo struct {
		Id      int64  `db:"id"`
		OrderNo string `db:"order_no"`
	}
	sb := pgq.Select("id", "order_no").From("orders").
		Where(pgq.Expr("id = ANY(?)", ids))
	rows, ok := postgres.Select[orderNo](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]string{}
	}
	out := make(map[int64]string, len(rows))
	for _, r := range rows {
		out[r.Id] = r.OrderNo
	}
	return out
}

// FindOrganizationNames 按 organization_id 批量取组织名，返回 id -> name。
//
// 之前管理员列表是「按 organization_id 缓存后逐个 FindByID」，与 fapiao 那份
// 被改掉的写法是同一个模式：命中率取决于同页有多少人同组织，而管理员列表
// 恰恰是按组织分散的。实测 31 行 / 30 个不同组织 = 30 条 SQL，
// 管理员列表 limit 上限 200，一页最多能打出 200 条查询。
//
// 与 FindTenantIdentities 同样不过滤 organizations.deleted：
// 组织撤并之后历史管理员还挂在原组织上，过滤掉只会让那一列变空。
func FindOrganizationNames(ctx context.Context, orgIds []int64) map[int64]string {
	ids := dedupPositive(orgIds)
	if len(ids) == 0 {
		return map[int64]string{}
	}
	type orgName struct {
		Id   int64  `db:"id"`
		Name string `db:"name"`
	}
	sb := pgq.Select("id", "name").From("organizations").
		Where(pgq.Expr("id = ANY(?)", ids))
	rows, ok := postgres.Select[orgName](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]string{}
	}
	out := make(map[int64]string, len(rows))
	for _, r := range rows {
		out[r.Id] = r.Name
	}
	return out
}

// EnrichByID 通用批量富化：收集 ID -> 去重 -> 一次批量查 -> 回填。
// 「给列表每行补一个关联对象的展示字段」这件事各服务原本各写一遍手写 SQL
// （收集 template_id 查名字、收集 organization_id 查名字、收集 order_id 查单号……），
// 形状完全一样却各抄各的，抄出来的版本迟早有一份忘了去重、退化成逐行 FindByID
// 变 N+1 —— 而这类退化功能上看不出来（返回值一模一样），只有数 SQL 条数才发现。
// 抽成一个泛型入口后，每个富化点只剩 3 个闭包：取 ID、批量加载、回填。
//
// 三条约束，改动前先读：
//
//  1. load 必须是「一次 = ANY(?) 批量查」的加载器（如 FindTenantIdentities /
//     FindOrderNos）。框架只保证「对整页调一次 load」，拦不住你把逐行查询塞进
//     load 里 —— 无 N+1 由 load 的实现负责，这也是为什么 load 收的是 []int64 而非单个 id。
//  2. idOf 返回 <=0 或 load 查不到的行会被跳过、其余字段原样返回：一行的关联对象
//     被软删/硬删不该让整页 500，也不该把别人的名字错填上去。
//  3. load 内部应走 LEFT JOIN / 不 INNER 过滤，关联对象软删时查得到旧名字 ——
//     展示翻译不是鉴权，读到已软删的名字没有越权风险（见 FindTenantIdentities 注释）。
//
// R 为值类型即可（string / 结构体）；rows 里的元素通常是指针，apply 直接改指针指向的对象。
func EnrichByID[T any, R any](
	ctx context.Context,
	rows []T,
	idOf func(T) int64,
	load func(context.Context, []int64) map[int64]R,
	apply func(T, R),
) {
	if len(rows) == 0 {
		return
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, idOf(row))
	}
	refs := load(ctx, ids)
	if len(refs) == 0 {
		return
	}
	for _, row := range rows {
		if ref, ok := refs[idOf(row)]; ok {
			apply(row, ref)
		}
	}
}

// EnrichTenantIdentity 收集 -> 去重 -> 一次查询 -> 回填，是各列表接口补租户身份的统一入口。
// 它只是 EnrichByID 在「关联对象=租户身份」上的特化，保留独立签名是因为调用点多、
// 语义固定（tenant_id -> 租户名+归属用户），叫得出名字比每处展开 FindTenantIdentities 清楚。
func EnrichTenantIdentity[T any](ctx context.Context, rows []T, tenantIdOf func(T) int64, apply func(T, TenantIdentity)) {
	EnrichByID(ctx, rows, tenantIdOf, FindTenantIdentities, apply)
}

// dedupPositive 去重并丢掉非正数 ID。
// tenant_id=0（历史脏数据/未归属）如果原样进 ANY(?)，查询白跑一趟且永远查不中
func dedupPositive(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
