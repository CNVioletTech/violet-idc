// Package postgres 实现 PostgreSQL 数据库连接
package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	_defaultMaxPoolSize  = 1
	_defaultConnAttempts = 10
	_defaultConnTimeout  = time.Second
	// _defaultStatementTimeout 未显式配置时的单条 SQL 服务端超时。
	_defaultStatementTimeout = 30 * time.Second
)

// Postgres 数据库连接结构
type Postgres struct {
	maxPoolSize  int
	connAttempts int
	connTimeout  time.Duration
	// statementTimeout <=0 时沿用 _defaultStatementTimeout（见 New）。
	statementTimeout time.Duration
	cachedTypes      []*pgtype.Type

	Pool *pgxpool.Pool
}

// New 创建新的 PostgreSQL 连接
func New(url string, opts ...Option) (*Postgres, error) {
	pg := &Postgres{
		maxPoolSize:      _defaultMaxPoolSize,
		connAttempts:     _defaultConnAttempts,
		connTimeout:      _defaultConnTimeout,
		statementTimeout: _defaultStatementTimeout,
	}

	// 选项必须先应用：connAttempts / connTimeout 决定下面重试多少次、隔多久，
	// 放在连库之后应用等于永远用默认值重试。
	for _, opt := range opts {
		opt(pg)
	}

	poolConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		hlog.Error("Postgres 解析连接字符串失败:", err)
		return nil, err
	}

	poolConfig.MaxConns = int32(pg.maxPoolSize) //nolint:gosec // 忽略整数溢出转换 int -> int32
	// 服务端语句超时兜底：没有它，一条写错的查询（漏索引的全表 JOIN、被注入的大 OFFSET）
	// 会一直占着连接直到客户端断开，几条就能把整个连接池拖死，且数据库侧看不到任何终止信号。
	// 默认 30s 远高于任何在线接口的正常耗时，但**必须可配**
	// （APP_DATABASE_STATEMENT_TIMEOUT）：报表导出、对账扫描这类重查询确实会超，
	// 硬编码的话现场只能改代码重新发版。
	// 连接串里显式写了 statement_timeout 时以连接串为准（更具体的配置优先）。
	// 迁移事务会在事务内 SET LOCAL statement_timeout = 0 自行豁免。
	if poolConfig.ConnConfig.RuntimeParams == nil {
		poolConfig.ConnConfig.RuntimeParams = map[string]string{}
	}
	applyStatementTimeout(poolConfig.ConnConfig.RuntimeParams, pg.statementTimeout)
	poolConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterTypes(pg.cachedTypes)
		return nil
	}

	// 真正的连库动作必须在重试循环里。
	//
	// 改之前这个循环是个摆设：pgxpool.NewWithConfig **不建立连接**（池是惰性的），
	// 它只会因为配置非法而失败，所以循环第一次就 break；而唯一真正连库的
	// pg.Init(pgx.Connect) 在循环之前跑，一次都不重试。
	// 结果就是最常见的部署场景——compose 里数据库比后端晚几秒就绪——
	// 后端必然启动失败，而日志里那句"尝试次数 10"从来没打印过。
	//
	// 现在每一轮都完整走一遍：Init（连库 + 预载自定义类型）→ 建池 → Ping。
	// 三步任何一步失败都算这一轮失败，等 connTimeout 再来。
	var lastErr error
	for attempt := 1; attempt <= pg.connAttempts; attempt++ {
		// 每轮重置：Init 内部是 append，重试时不重置会把类型表越堆越长。
		pg.cachedTypes = nil
		if lastErr = pg.Init(url, pg.cachedTypes...); lastErr != nil {
			hlog.Warnf("Postgres 连接失败（第 %d/%d 次）: %v", attempt, pg.connAttempts, lastErr)
			// 用户 / 库不存在、口令不对：等多久都不会自己好，重试只是让人多等十秒
			// 再看一屏一模一样的报错。数据库还没起来（连接被拒、正在启动）才值得等。
			if permanentConnError(lastErr) {
				break
			}
			time.Sleep(pg.connTimeout)
			continue
		}

		pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
		if err != nil {
			lastErr = err
			hlog.Warnf("Postgres 建池失败（第 %d/%d 次）: %v", attempt, pg.connAttempts, err)
			time.Sleep(pg.connTimeout)
			continue
		}

		// 池是惰性的，必须 Ping 一次才知道它真的能连上；
		// 不 Ping 的话"连接成功"这条日志会在数据库根本没起来时照样打印。
		pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err != nil {
			pool.Close()
			lastErr = err
			hlog.Warnf("Postgres Ping 失败（第 %d/%d 次）: %v", attempt, pg.connAttempts, err)
			time.Sleep(pg.connTimeout)
			continue
		}

		pg.Pool = pool
		return pg, nil
	}

	hlog.Error("Postgres 连接失败:", lastErr)
	if lastErr == nil {
		lastErr = fmt.Errorf("postgres 连接失败：connAttempts=%d", pg.connAttempts)
	}
	return nil, lastErr
}

// Close 关闭数据库连接
func (p *Postgres) Close() {
	if p.Pool != nil {
		p.Pool.Close()
	}
}

// applyStatementTimeout 往连接的 RuntimeParams 里补上 statement_timeout。
//
// 连接串里显式写了就以连接串为准（更具体的配置优先）；
// 0 是 PostgreSQL 认可的"不限制"，原样传下去；负数当成没配，回落默认值。
func applyStatementTimeout(runtimeParams map[string]string, st time.Duration) {
	if runtimeParams == nil {
		return
	}
	if _, ok := runtimeParams["statement_timeout"]; ok {
		return
	}
	if st < 0 {
		st = _defaultStatementTimeout
	}
	runtimeParams["statement_timeout"] = strconv.FormatInt(st.Milliseconds(), 10)
}

// Init 初始化数据库连接并加载自定义类型
func (p *Postgres) Init(connString string, cachedTypes ...*pgtype.Type) error {
	// 这条是**池外**的裸连接，拿不到 New 给 poolConfig 设的 RuntimeParams，
	// 所以要自己再设一遍。少了它，下面那条扫 information_schema 的查询
	// 和 LoadTypes 在服务端没有任何超时兜底：库里表多、或者启动时正好撞上
	// 一把 ACCESS EXCLUSIVE 锁（另一实例在跑迁移 DDL），进程就无声地卡在
	// 启动阶段，连接池那 30s 的兜底对它一点作用都没有。
	connCfg, err := pgx.ParseConfig(connString)
	if err != nil {
		return fmt.Errorf("postgres 解析连接字符串失败: %w", err)
	}
	if connCfg.RuntimeParams == nil {
		connCfg.RuntimeParams = map[string]string{}
	}
	applyStatementTimeout(connCfg.RuntimeParams, p.statementTimeout)

	conn, err := pgx.ConnectConfig(context.Background(), connCfg)
	if err != nil {
		return fmt.Errorf("postgres 连接失败: %w", err)
	}
	defer conn.Close(context.Background())

	var tableNames []string
	rows, err := conn.Query(context.Background(), `
SELECT t.table_name
FROM information_schema.tables t
LEFT JOIN pg_inherits pi ON pi.inhrelid = t.table_name::regclass
WHERE t.table_schema = 'public'
  AND t.table_type = 'BASE TABLE'
  AND table_name != 'spatial_ref_sys'
  AND pi.inhrelid IS NULL
ORDER BY TABLE_NAME
`)
	if err != nil {
		return fmt.Errorf("postgres 预载自定义类型失败: %w", err)
	}

	for rows.Next() {
		var tableName string
		if err = rows.Scan(&tableName); err != nil {
			return fmt.Errorf("postgres 预载自定义类型失败: %w", err)
		}
		tableNames = append(tableNames, tableName)
	}

	hlog.Infof("Postgres 正在为 %d 张表预载record类型", len(tableNames))

	// 全新数据库（迁移前）没有任何表，pgx LoadTypes 收到空列表会报错；
	// 此时无类型可预载，直接跳过，迁移完成后的新连接会正常预载
	if len(tableNames) == 0 {
		return nil
	}

	if len(p.cachedTypes) > 0 {
		p.cachedTypes = cachedTypes
		conn.TypeMap().RegisterTypes(cachedTypes)
	}

	types, err := conn.LoadTypes(context.Background(), tableNames)
	if err != nil {
		return fmt.Errorf("postgres 预载自定义类型失败: %w", err)
	}

	p.cachedTypes = append(p.cachedTypes, types...)
	hlog.Infof("Postgres 预载自定义类型成功，共 %d 个", len(p.cachedTypes))
	return nil
}

// Get 查询单条并扫描到目标变量
func (p *Postgres) Get(query SQLizer, dest any) error {
	sql, args, err := query.SQL()
	if err != nil {
		ExecErr(err, "", "Postgres.Get.Build")
		return err
	}

	row := p.Pool.QueryRow(context.Background(), sql, args...)
	if err := row.Scan(dest); err != nil {
		ExecErr(err, "", "Postgres.Get.Scan", sql, args)
		return err
	}
	return nil
}

// Insert 执行插入操作
func (p *Postgres) Insert(query SQLizer) (int64, error) {
	sql, args, err := query.SQL()
	if err != nil {
		ExecErr(err, "", "Postgres.Insert.Build")
		return 0, err
	}

	result, err := p.Pool.Exec(context.Background(), sql, args...)
	if err != nil {
		ExecErr(err, "", "Postgres.Insert.Exec", sql, args)
		return 0, err
	}
	return result.RowsAffected(), nil
}

// Update 执行更新操作
func (p *Postgres) Update(query SQLizer) (int64, error) {
	sql, args, err := query.SQL()
	if err != nil {
		ExecErr(err, "", "Postgres.Update.Build")
		return 0, err
	}

	result, err := p.Pool.Exec(context.Background(), sql, args...)
	if err != nil {
		ExecErr(err, "", "Postgres.Update.Exec", sql, args)
		return 0, err
	}
	return result.RowsAffected(), nil
}

// Delete 执行删除操作
func (p *Postgres) Delete(query SQLizer) (int64, error) {
	sql, args, err := query.SQL()
	if err != nil {
		ExecErr(err, "", "Postgres.Delete.Build")
		return 0, err
	}

	result, err := p.Pool.Exec(context.Background(), sql, args...)
	if err != nil {
		ExecErr(err, "", "Postgres.Delete.Exec", sql, args)
		return 0, err
	}
	return result.RowsAffected(), nil
}

// SQLizer 接口用于构建 SQL 查询
type SQLizer interface {
	SQL() (string, []any, error)
}

// permanentConnError 连库失败是不是"重试也没用"的那种：用户不存在 / 认证不过（28000、28P01）、
// 库不存在（3D000）。
func permanentConnError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, c := range []string{"SQLSTATE 28000", "SQLSTATE 28P01", "SQLSTATE 3D000"} {
		if strings.Contains(msg, c) {
			return true
		}
	}
	return false
}
