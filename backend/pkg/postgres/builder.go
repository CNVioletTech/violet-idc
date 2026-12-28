package postgres

import (
	"context"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	DefaultHook = func(b pgq.SelectBuilder) pgq.SelectBuilder {
		return b
	}
	PageHook = func(b pgq.SelectBuilder, page, size uint64, sort ...string) pgq.SelectBuilder {
		return b.Limit(size).Offset((page - 1) * size).OrderBy(sort...)
	}
	CheckDelete = "deleted_at IS NULL"
)

const (
	MinPageElements = 10
)

// Select 查询多条
func Select[T any](ctx context.Context, pool *pgxpool.Pool, sb pgq.SelectBuilder) ([]T, bool) {
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.Select.Build")
		return nil, false
	}

	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, "", "database.Select.Query")
		return nil, false
	}
	result, err := pgx.CollectRows(rows, RowToStructByName[T])
	if err != nil {
		// 扫描失败几乎只有一个原因：表结构和实体定义漂移了（少列/多列/类型变了）。
		// 这里不能走 ExecErr —— 它会把 ErrNoRows / duplicate key 静默吞掉，
		// 而调用方只拿到 (nil, false)，在业务上等价于"这张表没有数据"：
		// 列表页空白、计费扫不到实例、对账查不到流水，全都不报错。
		// 必须显式 Error 出来，让漂移在日志里可见。
		hlog.Errorf("【database.Select.Scan】结果集扫描失败（表结构与实体可能已漂移）: %v | SQL: %s", err, sqlStr)
		return nil, false
	}
	return result, true
}

// Get 查询单条
func Get[T any](pool *pgxpool.Pool, ctx context.Context, sb pgq.SelectBuilder) (*T, bool) {
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.Get.Build")
		return nil, false // build 失败必须返回，不能带空 SQL 继续 Query
	}
	row, _ := pool.Query(ctx, sqlStr, args...)
	result, err := pgx.CollectOneRow(row, RowToStructByName[T])
	if err != nil {
		ExecErr(err, "", "database.Get.Query")
		return nil, false
	}
	return &result, true
}

// Update 更新
//
// 本函数不负责 updated_at，调用方自己 Set（绝大多数 repo 已经显式 Set("updated_at", pgq.Expr("NOW()"))）。
//
// 这里曾经有一行 `sb.Set("updated_at", time.Now())`：pgq.UpdateBuilder 是值接收者 + 不可变 builder，
// 丢弃返回值等于什么都没做，所以那是空操作，已删除。
// 不要"顺手改成 sb = sb.Set(...)"——它看起来像修 bug，实际会当场打挂现有的每一个调用点，
// 而 ExecErr 只打日志返回 false、不 panic，结果是一批静默失败的业务写入：
//  1. pgq 对同一列重复 Set 是追加不去重，已显式 Set updated_at 的调用点会生成
//     `SET ..., updated_at = NOW(), updated_at = $n`，PostgreSQL 直接报
//     `multiple assignments to same column "updated_at"`（覆盖服务实例续费/升降配/挂起/终止、
//     租户状态与实名、资产账户冻结解冻、订单备注等）；
//  2. coupons 表根本没有 updated_at 列，2 个优惠券调用点会报
//     `column "updated_at" of relation "coupons" does not exist`（打挂优惠券发放与核销）。
//
// 如果将来真要统一维护 updated_at，正确做法是在数据库侧加触发器，或先把所有调用点的显式 Set 摘掉。
func Update(pool *pgxpool.Pool, ctx context.Context, sb pgq.UpdateBuilder) bool {
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.Update.Build")
		return false
	}
	_, err = pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, "", "database.Update.Exec")
		return false
	}
	return true
}

// UpdateRet 更新并返回更新后的记录
//
// 返回完整记录，包含所有字段
func UpdateRet[T any](pool *pgxpool.Pool, ctx context.Context, sb pgq.UpdateBuilder) (*T, bool) {
	// todo: 检查是否具有 returning 部分
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.UpdateReturning.Build")
		return nil, false
	}
	row, _ := pool.Query(ctx, sqlStr, args...)
	result, err := pgx.CollectOneRow(row, RowToStructByName[T])
	if err != nil {
		ExecErr(err, "", "database.UpdateReturning.Query")
		return nil, false
	}
	return &result, true
}

// SoftDelete 软删除
//
// 更新 deleted_at 为当前时间
func SoftDelete(pool *pgxpool.Pool, ctx context.Context, sb pgq.UpdateBuilder) bool {
	sb = sb.Set("deleted_at", time.Now())
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.SoftDelete.Build")
		return false
	}
	if !hasWhereClause(sqlStr) {
		hlog.Errorf("【database.SoftDelete】拒绝执行无 WHERE 条件的软删除（会清空整表）: %s", sqlStr)
		return false
	}
	_, err = pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, "", "database.SoftDelete.Exec")
		return false
	}
	return true
}

// HardDelete 硬删除
//
// 直接从数据库中删除记录，无法恢复
func HardDelete(pool *pgxpool.Pool, ctx context.Context, sb pgq.DeleteBuilder) bool {
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.HardDelete.Build")
		return false
	}
	if !hasWhereClause(sqlStr) {
		hlog.Errorf("【database.HardDelete】拒绝执行无 WHERE 条件的硬删除（会清空整表）: %s", sqlStr)
		return false
	}
	_, err = pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, "", "database.HardDelete.Exec")
		return false
	}
	return true
}

// Querier 能查库的东西：连接池、事务、拿在手里的一条连接都是。
//
// 会在事务里（或占着一条连接时）被调到的函数要收这个参数，用调用方手里的那条连接，不要自己去连接池再取一条：
// 取连接没有时限，占着一条又等第二条的请求多了，就会互相等着对方手里的连接，谁也做不完。
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Tx 事务操作
func Tx(pool *pgxpool.Pool, ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		ExecErr(err, "", "database.Tx.Begin")
		return err
	}
	defer tx.Rollback(ctx)
	err = fn(tx)
	if err != nil {
		ExecErr(err, "", "database.Tx.Fn")
		return err
	}
	err = tx.Commit(ctx)
	if err != nil {
		ExecErr(err, "", "database.Tx.Commit")
		return err
	}
	return nil
}

// SelectForUpdate 加锁查询
//
// 加锁查询时，查询条件必须是唯一索引，否则会导致加锁失败
func SelectForUpdate[T any](pool *pgxpool.Pool, ctx context.Context, sb pgq.SelectBuilder) (*T, bool) {
	// todo: 检查是否具有 for update 部分
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.SelectForUpdate.Build")
		return nil, false
	}
	row, _ := pool.Query(ctx, sqlStr, args...)
	result, err := pgx.CollectOneRow(row, RowToStructByName[T])
	if err != nil {
		ExecErr(err, "", "database.SelectForUpdate.Query")
		return nil, false
	}
	return &result, true
}

// GetAllByFieldsBuilder 根据字段列表构建查询
func GetAllByFieldsBuilder[T any](pool *pgxpool.Pool, ctx context.Context, table string, fields []string, sort []string, page, size uint64, hook func(pgq.SelectBuilder) pgq.SelectBuilder) ([]T, int) {
	page, size = sanitizePageAndSize(page, size)
	var count int

	// 使用传入的字段列表构建 COUNT 查询
	//
	// hook 可能是 PageHook 之类会追加列/排序/分页的钩子，而 pgq 的 Columns 是追加不是替换，
	// 所以这里在 hook 之后重新收敛成纯 COUNT，避免生成 `SELECT COUNT(*), id ... ORDER BY id` 这种
	// 会被 PostgreSQL 以 `must appear in the GROUP BY clause` 拒绝的语句。
	sql, args, _ := hook(pgq.Select("COUNT(*)").From(table)).
		RemoveColumns().Columns("COUNT(*)").
		RemoveOrderBy().RemoveLimit().RemoveOffset().SQL()
	err := pool.QueryRow(ctx, sql, args...).Scan(&count)
	ExecErr(err, table, "GetAll - Count")

	// 使用传入的字段列表构建 SELECT 查询
	b := hook(pgq.Select(fields...).From(table))
	sql, args, _ = b.Limit(size).Offset((page - 1) * size).OrderBy(sort...).SQL()
	row, err := pool.Query(ctx, sql, args...)
	urs, err := pgx.CollectRows(row, RowToStructByName[T])
	ExecErr(err, table, "GetAll - Pagination")
	return urs, count
}

func sanitizePageAndSize(page, size uint64) (uint64, uint64) {
	if page < 1 {
		page = 1
	}
	if size < MinPageElements {
		size = MinPageElements
	}
	return page, size
}

// SelectPartialFields 查询指定字段并扫描到完整结构体
//
// 此函数允许你只查询表中的部分字段，但将结果扫描到完整的结构体中。
// 未查询的字段将保持其零值，不会报错。
//
// 参数:
//   - ctx: 上下文
//   - pool: 数据库连接池
//   - sb: 查询构建器（应使用 pgq.Select(fields...) 指定要查询的字段）
//
// 返回:
//   - []T: 查询结果切片，未查询的字段为零值
//   - bool: 是否成功
//
// 示例:
//
//	sb := pgq.Select("id", "name", "email").From("users").Where(pgq.Expr("status = ?", "active"))
//	users, ok := SelectPartialFields[entity.User](ctx, pool, sb)
func SelectPartialFields[T any](ctx context.Context, pool *pgxpool.Pool, sb pgq.SelectBuilder) ([]T, bool) {
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.SelectPartialFields.Build")
		return nil, false
	}

	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, "", "database.SelectPartialFields.Query")
		return nil, false
	}

	result, err := pgx.CollectRows(rows, RowToStructByNameLax[T])
	if err != nil {
		ExecErr(err, "", "database.SelectPartialFields.Collect")
		return nil, false
	}
	return result, true
}

// SelectPartialFieldsPage 分页查询指定字段并扫描到完整结构体
//
// 参数:
//   - ctx: 上下文
//   - pool: 数据库连接池
//   - table: 表名（用于 COUNT 查询）
//   - sb: 查询构建器（应使用 pgq.Select(fields...) 指定要查询的字段）
//   - page: 页码（从1开始）
//   - size: 每页数量
//   - sort: 排序字段（可选，如 "created_at DESC"）
//
// 返回:
//   - []T: 查询结果切片
//   - int: 总记录数
//   - bool: 是否成功
//
// 示例:
//
//	sb := pgq.Select("id", "name", "email").From("users").Where(pgq.Expr("status = ?", "active"))
//	users, total, ok := SelectPartialFieldsPage[entity.User](ctx, pool, "users", sb, 1, 10, "created_at DESC")
func SelectPartialFieldsPage[T any](ctx context.Context, pool *pgxpool.Pool, table string, sb pgq.SelectBuilder, page, size uint64, sort ...string) ([]T, int, bool) {
	page, size = sanitizePageAndSize(page, size)
	var count int

	// 构建 COUNT 查询（复用原查询的 WHERE 条件）
	//
	// 必须先 RemoveColumns：pgq 的 Columns 是追加而不是替换，直接 sb.Columns("COUNT(*)") 会生成
	// `SELECT id, name, email, COUNT(*) FROM ...`，PostgreSQL 报
	// `must appear in the GROUP BY clause or be used in an aggregate function`。
	// 同时摘掉 ORDER BY / LIMIT / OFFSET：调用方若已在 sb 上带了排序，COUNT 查询同样会因非聚合列报错。
	countSQL, countArgs, err := sb.RemoveColumns().Columns("COUNT(*)").
		RemoveOrderBy().RemoveLimit().RemoveOffset().SQL()
	if err != nil {
		ExecErr(err, table, "database.SelectPartialFieldsPage.CountBuild")
		return nil, 0, false
	}
	err = pool.QueryRow(ctx, countSQL, countArgs...).Scan(&count)
	if err != nil {
		ExecErr(err, table, "database.SelectPartialFieldsPage.CountQuery")
		return nil, 0, false
	}

	// 分页查询
	sqlStr, args, err := sb.Limit(size).Offset((page - 1) * size).OrderBy(sort...).SQL()
	if err != nil {
		ExecErr(err, table, "database.SelectPartialFieldsPage.Build")
		return nil, 0, false
	}

	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, table, "database.SelectPartialFieldsPage.Query")
		return nil, 0, false
	}

	result, err := pgx.CollectRows(rows, RowToStructByNameLax[T])
	if err != nil {
		ExecErr(err, table, "database.SelectPartialFieldsPage.Collect")
		return nil, 0, false
	}
	return result, count, true
}

// GetPartialFields 查询单条记录的指定字段并扫描到完整结构体
//
// 参数同 SelectPartialFields
//
// 返回:
//   - *T: 查询结果，如果没有结果返回 nil
//   - bool: 是否成功
func GetPartialFields[T any](ctx context.Context, pool *pgxpool.Pool, sb pgq.SelectBuilder) (*T, bool) {
	sqlStr, args, err := sb.SQL()
	if err != nil {
		ExecErr(err, "", "database.GetPartialFields.Build")
		return nil, false
	}

	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		ExecErr(err, "", "database.GetPartialFields.Query")
		return nil, false
	}

	result, err := pgx.CollectOneRow(rows, RowToStructByNameLax[T])
	if err != nil {
		ExecErr(err, "", "database.GetPartialFields.Collect")
		return nil, false
	}
	return &result, true
}

// 分页钳制参数。
//
// MaxPageLimit 是单次查询能取走的最大行数。没有上限时，任何列表接口只要传
// limit=100000000 就是一次全表扫描 + 全量序列化：一个匿名请求就能把连接池、
// 内存和带宽同时打满（数据库层面还看不出是攻击，只是"一条慢查询"）。
// 500 的取法：正常前端分页最大页长 100，导出类场景按 500 分批，
// 再大的批量应该走导出任务而不是列表接口。
//
// DefaultPageLimit 用于 limit <= 0（未传/传 0）的情况，与各 service 层
// 手写的 "Limit <= 0 → 20" 保持一致。
const (
	MaxPageLimit     int32 = 500
	DefaultPageLimit int32 = 20
	// MaxPageNumber page 的上限。
	//
	// 只钳 limit 是不够的：offset = (page-1) * limit 里 page 同样是用户输入。
	// page=100000000 配 limit=500 会算出 5e10，PostgreSQL 的 OFFSET 收 bigint，
	// 于是每次请求都让数据库老老实实扫过五百亿行再丢掉——单条请求就能打满 CPU。
	// 而且用 int32 算的话这个乘法直接溢出成负数，OFFSET 收到负值报错。
	// 100000 × 500 = 5000 万行，已经远超任何真实翻页场景（深翻页应当走游标）。
	MaxPageNumber int32 = 100000
	// MaxPageOffset OFFSET 的绝对上限（= (page-1) × limit）。
	//
	// 只钳 page 和 limit 各自的上限还不够：100000 × 500 依然是 5000 万行的 OFFSET，
	// 而 PostgreSQL 的 OFFSET 是**先扫出来再丢掉** —— 一条这样的请求会让数据库
	// 老老实实读过五千万行、排完序、再全部扔掉，单条就能打满 CPU 和 IO，
	// 而且它长得完全像一次正常的翻页，限流、WAF、慢查询告警都不会拦。
	//
	// 200000 的取法：按前端最大页长 100 算是第 2000 页，按导出批次 500 算是第 400 页
	// —— 没有任何真人会翻到那里，能翻到的只有脚本。
	//
	// **超过它是钳制而不是报错**：现有调用方（全部 protoc-gen-repo 生成的 FindList）
	// 拿到的是 (page, limit) 两个值，没有回错误的通道；报错要改遍所有生成代码和
	// 它们的调用方，收益却只是把"返回最后一页"变成"返回 400"。
	//
	// 真正需要深翻页的场景（导出、对账、全量同步）应当改用**游标分页**
	// （WHERE id < last_id ORDER BY id DESC LIMIT n）：代价与页码无关，
	// 而且不会因为翻页期间有新数据插入而漏行/重复。
	MaxPageOffset int32 = 200000
)

// ClampPage 归一化分页参数：page 落在 [1, MaxPageNumber]，limit 落在 [1, MaxPageLimit]。
//
// 所有 protoc-gen-repo 生成的 FindList 都必须先过这一层，
// 否则 req.Page / req.Limit 是原样透传给 SQL OFFSET / LIMIT 的用户输入。
func ClampPage(page, limit int32) (int32, int32) {
	if page < 1 {
		page = 1
	}
	if page > MaxPageNumber {
		page = MaxPageNumber
	}
	if limit <= 0 {
		limit = DefaultPageLimit
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}
	// 用 int64 算：page 最大 100000、limit 最大 500，乘积 5e7 在 int32 里
	// 虽然还没溢出，但这个表达式将来一旦被调大就会静默变成负数 OFFSET。
	if offset := (int64(page) - 1) * int64(limit); offset > int64(MaxPageOffset) {
		clamped := MaxPageOffset/limit + 1
		hlog.Warnf("[DB] 深分页被钳制: page=%d limit=%d (offset=%d) → page=%d；"+
			"OFFSET 上限 %d，需要翻更深请改用游标分页", page, limit, offset, clamped, MaxPageOffset)
		page = clamped
	}
	return page, limit
}

// hasWhereClause 判断已构建好的 SQL 是否带 WHERE 子句。
//
// pgq 的 builder 不暴露"我到底攒了几个条件"，只能从成品 SQL 上判断。
// 之所以要判断：调用方一旦忘了 Where（或传进来的条件集合恰好是空的），
// pgq 生成的就是不带 WHERE 的 UPDATE/DELETE —— 一次调用清空整张表，
// 而 SoftDelete/HardDelete 只返回 bool、不 panic，事故会静默完成。
func hasWhereClause(sqlStr string) bool {
	return strings.Contains(strings.ToUpper(sqlStr), " WHERE ")
}
