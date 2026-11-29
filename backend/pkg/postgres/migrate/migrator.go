package migrate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrator handles automatic schema migrations
type Migrator struct {
	pool      *pgxpool.Pool
	reader    *SchemaReader
	differ    *Differ
	generator *DDLGenerator
	logger    Logger
	dryRun    bool
}

// Logger interface for migration logging
type Logger interface {
	Printf(format string, v ...interface{})
}

// defaultLogger uses standard log package
type defaultLogger struct{}

func (l *defaultLogger) Printf(format string, v ...interface{}) {
	log.Printf(format, v...)
}

// MigratorOption configures the Migrator
type MigratorOption func(*Migrator)

// WithLogger sets a custom logger
func WithLogger(logger Logger) MigratorOption {
	return func(m *Migrator) {
		m.logger = logger
	}
}

// WithDryRun enables dry-run mode (only log DDL, don't execute)
func WithDryRun(dryRun bool) MigratorOption {
	return func(m *Migrator) {
		m.dryRun = dryRun
	}
}

// NewMigrator creates a new migrator instance
func NewMigrator(pool *pgxpool.Pool, opts ...MigratorOption) *Migrator {
	m := &Migrator{
		pool:      pool,
		reader:    NewSchemaReader(pool),
		differ:    NewDiffer(),
		generator: NewDDLGenerator(),
		logger:    &defaultLogger{},
		dryRun:    false,
	}

	for _, opt := range opts {
		opt(m)
	}

	return m
}

const migrationsTableDDL = `
CREATE TABLE IF NOT EXISTS public.migrations (
    id SERIAL PRIMARY KEY,
    version VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    checksum VARCHAR(64) NOT NULL,
    executed_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);
`

func (m *Migrator) ensureMigrationsTable(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, migrationsTableDDL)
	return err
}

// withPermissionHint 给 "没有建表权限" 这类错误补上能照着执行的修复语句。
//
// 这是新装环境最常撞的一条，而 PostgreSQL 原文只有一句
// `permission denied for schema public (SQLSTATE 42501)` —— 它既没说是哪个用户、
// 哪个库，也没说该怎么办，客户看到的就是"启动失败"。
//
// 起因几乎总是同一个：**PostgreSQL 15 起，public 模式不再默认允许所有人建表**
// （public 的 CREATE 权限从 PUBLIC 角色收回了）。而面板类工具建库时习惯是
// "建一个库 + 建一个用户 + GRANT ALL ON DATABASE"，那句 GRANT 给的是库级权限，
// 不含 schema 级的 CREATE —— 于是连得上、读得到，一建表就被拒。
// psqlCommand 提示里给人敲的 psql。宝塔装的 PostgreSQL 不在 PATH 里，
// 主程序启动时换成找到的全路径（见 SetPsqlCommand）。
var psqlCommand = "psql"

// SetPsqlCommand 主程序注入实际可用的 psql（PATH 里没有时是全路径）。
func SetPsqlCommand(c string) {
	if strings.TrimSpace(c) != "" {
		psqlCommand = c
	}
}

func withPermissionHint(err error, user, db string) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		return err
	}
	if user == "" {
		user = "<数据库用户>"
	}
	if db == "" {
		db = "<数据库名>"
	}
	return fmt.Errorf(`%w

数据库用户 %q 对库 %q 的 public 模式没有建表权限。
PostgreSQL 15 起 public 模式默认不再允许普通用户建表，用面板（宝塔等）建库时最常撞这一条。
用超级用户（通常是 postgres）连上这个库，执行下面任一条，然后重启本程序：

  -- 只补建表权限：
  GRANT USAGE, CREATE ON SCHEMA public TO %q;
  -- 或者把整个库交给它（PG15+ 连带 public 模式）：
  ALTER DATABASE %q OWNER TO %q;

命令行示例：
  sudo -u postgres %s -d %q -c 'GRANT USAGE, CREATE ON SCHEMA public TO "%s";'`,
		err, user, db, user, db, user, psqlCommand, db, user)
}

func (m *Migrator) generateMigrationVersion(tableName string) string {
	return fmt.Sprintf("%d_%s", time.Now().Unix(), tableName)
}

func (m *Migrator) generateChecksum(statements []string) string {
	h := sha256.New()
	h.Write([]byte(strings.Join(statements, "\n")))
	return fmt.Sprintf("%x", h.Sum(nil))[:16]
}

func (m *Migrator) recordMigration(ctx context.Context, tx pgx.Tx, version, name, checksum string) error {
	_, err := tx.Exec(ctx,
		"INSERT INTO public.migrations (version, name, checksum) VALUES ($1, $2, $3)",
		version, name, checksum)
	return err
}

// AutoMigrate performs automatic schema migration for the given entities
//
// 采用两阶段迁移策略，解决外键依赖顺序问题：
//
//	阶段一：创建/修改所有表结构（列、主键、索引、检查约束）
//	        此阶段不包含外键约束，避免因表创建顺序导致的外键引用失败
//
//	阶段二：统一添加所有外键约束
//	        此时所有被引用的表都已存在，外键约束可以正常创建
//
// 这种策略的优点：
//   - 无需关心 entities 的传入顺序
//   - 自动处理循环外键依赖（如 A 引用 B，B 也引用 A）
//   - 与传统数据库迁移工具的行为一致
func (m *Migrator) AutoMigrate(ctx context.Context, entities ...Entity) error {
	m.logger.Printf("[迁移] 开始为 %d 个实体执行自动迁移（两阶段模式）", len(entities))

	// 演练模式：直接按顺序执行，不使用事务
	if m.dryRun {
		return m.autoMigrateDryRun(ctx, entities)
	}

	// 正式迁移：使用事务确保原子性
	tx, err := m.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}

	defer func() {
		if err != nil {
			tx.Rollback(ctx)
		}
	}()

	// 迁移必须豁免 statement_timeout（连接池默认 30s，见 pkg/postgres）。
	//
	// 一条 ALTER TABLE ADD COLUMN ... NOT NULL DEFAULT 或建索引，在几百万行的表上
	// 轻松超过 30s；被超时掐断的后果不是"慢一点"，而是**整个迁移事务回滚**，
	// 服务随即以"迁移失败"启动不了——而且表越大越必然发生，
	// 也就是说这个雷只会在数据量起来之后的生产环境上炸。
	// SET LOCAL 只作用于本事务，提交/回滚后连接恢复原值，不会污染连接池。
	if _, err = tx.Exec(ctx, "SET LOCAL statement_timeout = 0"); err != nil {
		return fmt.Errorf("放宽迁移事务语句超时失败: %w", err)
	}

	// 当前连的是谁、连的哪个库 —— 只为了在权限报错时能把 GRANT 语句拼完整。
	// 必须在第一条 DDL **之前**取：一旦事务里有语句失败，事务进入 aborted 状态，
	// 之后任何查询都只会回 "current transaction is aborted"。
	var curUser, curDB string
	_ = tx.QueryRow(ctx, "SELECT current_user, current_database()").Scan(&curUser, &curDB)

	// 确保迁移记录表存在
	if err = m.ensureMigrationsTable(ctx, tx); err != nil {
		return withPermissionHint(fmt.Errorf("初始化迁移表失败: %w", err), curUser, curDB)
	}

	// ========================================
	// 阶段一：创建/修改表结构（不含外键）
	// ========================================
	m.logger.Printf("[迁移] ========== 阶段一：创建/修改表结构 ==========")

	// 收集所有需要在阶段二添加的外键
	var pendingForeignKeys []pendingForeignKey

	for _, entity := range entities {
		// 必须用 = 而不是 := ：defer 里的回滚判断看的是**外层**那个 err
		// （tx, err := m.pool.BeginTx 声明的那一个）。写成 := 会在循环作用域里
		// 新建一个 err，外层的始终是 nil —— 阶段一失败时函数返回了错误，
		// 事务却既不提交也不回滚，直到连接被回收前一直挂着一个持有
		// DDL 锁的空闲事务，后面所有对这些表的操作全部阻塞。
		fks, ferr := m.migrateEntityPhase1(ctx, tx, entity)
		if ferr != nil {
			err = ferr
			return withPermissionHint(fmt.Errorf("阶段一迁移实体失败: %w", err), curUser, curDB)
		}
		pendingForeignKeys = append(pendingForeignKeys, fks...)
	}

	// ========================================
	// 阶段二：添加所有外键约束
	// ========================================
	if len(pendingForeignKeys) > 0 {
		m.logger.Printf("[迁移] ========== 阶段二：添加外键约束（共 %d 个） ==========", len(pendingForeignKeys))

		for _, pfk := range pendingForeignKeys {
			if err = m.addForeignKeyTx(ctx, tx, pfk); err != nil {
				return fmt.Errorf("阶段二添加外键失败: %w", err)
			}
		}
	} else {
		m.logger.Printf("[迁移] ========== 阶段二：无外键需要添加 ==========")
	}

	// 提交事务
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交事务失败: %w", err)
	}

	m.logger.Printf("[迁移] 自动迁移完成")
	return nil
}

// pendingForeignKey 存储待添加的外键信息
// 用于在阶段二统一添加外键约束
type pendingForeignKey struct {
	schema    string
	tableName string
	fk        ForeignKeyMeta
}

// autoMigrateDryRun 演练模式下的迁移（仅打印 DDL，不执行）
func (m *Migrator) autoMigrateDryRun(ctx context.Context, entities []Entity) error {
	m.logger.Printf("[迁移] ========== 阶段一：创建/修改表结构（演练） ==========")

	var pendingForeignKeys []pendingForeignKey

	for _, entity := range entities {
		fks, err := m.migrateEntityPhase1DryRun(ctx, entity)
		if err != nil {
			return fmt.Errorf("阶段一迁移实体失败: %w", err)
		}
		pendingForeignKeys = append(pendingForeignKeys, fks...)
	}

	if len(pendingForeignKeys) > 0 {
		m.logger.Printf("[迁移] ========== 阶段二：添加外键约束（共 %d 个，演练） ==========", len(pendingForeignKeys))

		for _, pfk := range pendingForeignKeys {
			stmt := m.generator.GenerateAddForeignKey(pfk.schema, pfk.tableName, pfk.fk)
			m.logger.Printf("[迁移] [%s.%s] 外键语句:\n%s", pfk.schema, pfk.tableName, stmt)
			m.logger.Printf("[迁移] 演练模式：跳过执行")
		}
	}

	m.logger.Printf("[迁移] 自动迁移完成（仅演练）")
	return nil
}

// migrateEntityPhase1 阶段一：迁移单个实体的表结构（不含外键）
// 返回该实体需要在阶段二添加的外键列表
func (m *Migrator) migrateEntityPhase1(ctx context.Context, tx pgx.Tx, entity Entity) ([]pendingForeignKey, error) {
	expected := entity.TableMeta()
	if expected == nil {
		return nil, fmt.Errorf("实体返回的 TableMeta 为空")
	}

	// 跳过虚拟表
	if expected.IsVirtual {
		m.logger.Printf("[迁移] 跳过虚拟表: %s.%s", expected.Schema, expected.Name)
		return nil, nil
	}

	m.logger.Printf("[迁移] [阶段一] 处理表: %s.%s", expected.Schema, expected.Name)

	// 读取当前数据库中的 schema
	actual, err := m.reader.GetTableSchema(ctx, expected.Schema, expected.Name)
	if err != nil {
		return nil, fmt.Errorf("读取当前 schema 失败: %w", err)
	}

	// 比较 schema 差异
	diff := m.differ.CompareSchemas(expected, actual)

	// 检查是否有变更
	if !diff.HasChanges() && !hasNewForeignKeys(expected, actual) {
		m.logger.Printf("[迁移] 表 %s.%s 已是最新", expected.Schema, expected.Name)
		return nil, nil
	}

	// 生成阶段一的 DDL（不含外键）
	statements := m.generator.GenerateDDLPhase1(diff, expected)

	// 执行 DDL 语句
	if len(statements) > 0 {
		m.logger.Printf("[迁移] 生成 %d 条 DDL 语句（阶段一）: %s.%s",
			len(statements), expected.Schema, expected.Name)

		for i, stmt := range statements {
			m.logger.Printf("[迁移] [%s.%s] 语句 %d/%d:\n%s",
				expected.Schema, expected.Name, i+1, len(statements), stmt)

			if _, err := tx.Exec(ctx, stmt); err != nil {
				return nil, fmt.Errorf("执行语句 %d 失败: %w\n语句: %s", i+1, err, stmt)
			}

			m.logger.Printf("[迁移] 语句 %d/%d 执行成功", i+1, len(statements))
		}

		// 记录迁移
		version := m.generateMigrationVersion(expected.Name)
		checksum := m.generateChecksum(statements)
		migrationName := fmt.Sprintf("auto_migrate_%s.%s_phase1", expected.Schema, expected.Name)

		if err := m.recordMigration(ctx, tx, version, migrationName, checksum); err != nil {
			return nil, fmt.Errorf("记录迁移失败: %w", err)
		}

		m.logger.Printf("[迁移] 已记录迁移: %s", version)
	} else {
		m.logger.Printf("[迁移] 未生成 DDL 语句（阶段一）: %s.%s", expected.Schema, expected.Name)
	}

	// 收集需要在阶段二添加的外键
	var pendingFKs []pendingForeignKey

	// 如果是新建表，所有外键都需要在阶段二添加
	if diff.NeedsCreate {
		for _, fk := range expected.ForeignKeys {
			pendingFKs = append(pendingFKs, pendingForeignKey{
				schema:    expected.Schema,
				tableName: expected.Name,
				fk:        fk,
			})
		}
		// 处理列上的简单引用
		for _, col := range expected.Columns {
			if col.Reference != "" {
				if fk := m.generator.parseReference(col.Name, col.Reference); fk != nil {
					pendingFKs = append(pendingFKs, pendingForeignKey{
						schema:    expected.Schema,
						tableName: expected.Name,
						fk:        *fk,
					})
				}
			}
		}
	} else {
		// 已存在的表，只添加新增的外键
		for _, fk := range diff.ForeignKeysToAdd {
			pendingFKs = append(pendingFKs, pendingForeignKey{
				schema:    expected.Schema,
				tableName: expected.Name,
				fk:        fk,
			})
		}
	}

	return pendingFKs, nil
}

// migrateEntityPhase1DryRun 阶段一演练模式
func (m *Migrator) migrateEntityPhase1DryRun(ctx context.Context, entity Entity) ([]pendingForeignKey, error) {
	expected := entity.TableMeta()
	if expected == nil {
		return nil, fmt.Errorf("实体返回的 TableMeta 为空")
	}

	if expected.IsVirtual {
		m.logger.Printf("[迁移] 跳过虚拟表: %s.%s", expected.Schema, expected.Name)
		return nil, nil
	}

	m.logger.Printf("[迁移] [阶段一] 处理表: %s.%s", expected.Schema, expected.Name)

	actual, err := m.reader.GetTableSchema(ctx, expected.Schema, expected.Name)
	if err != nil {
		return nil, fmt.Errorf("读取当前 schema 失败: %w", err)
	}

	diff := m.differ.CompareSchemas(expected, actual)

	if !diff.HasChanges() && !hasNewForeignKeys(expected, actual) {
		m.logger.Printf("[迁移] 表 %s.%s 已是最新", expected.Schema, expected.Name)
		return nil, nil
	}

	statements := m.generator.GenerateDDLPhase1(diff, expected)

	if len(statements) > 0 {
		m.logger.Printf("[迁移] 生成 %d 条 DDL 语句（阶段一）: %s.%s",
			len(statements), expected.Schema, expected.Name)

		for i, stmt := range statements {
			m.logger.Printf("[迁移] [%s.%s] 语句 %d/%d:\n%s",
				expected.Schema, expected.Name, i+1, len(statements), stmt)
			m.logger.Printf("[迁移] 演练模式：跳过执行")
		}
	}

	// 收集待添加的外键
	var pendingFKs []pendingForeignKey

	if diff.NeedsCreate {
		for _, fk := range expected.ForeignKeys {
			pendingFKs = append(pendingFKs, pendingForeignKey{
				schema:    expected.Schema,
				tableName: expected.Name,
				fk:        fk,
			})
		}
		for _, col := range expected.Columns {
			if col.Reference != "" {
				if fk := m.generator.parseReference(col.Name, col.Reference); fk != nil {
					pendingFKs = append(pendingFKs, pendingForeignKey{
						schema:    expected.Schema,
						tableName: expected.Name,
						fk:        *fk,
					})
				}
			}
		}
	} else {
		for _, fk := range diff.ForeignKeysToAdd {
			pendingFKs = append(pendingFKs, pendingForeignKey{
				schema:    expected.Schema,
				tableName: expected.Name,
				fk:        fk,
			})
		}
	}

	return pendingFKs, nil
}

// addForeignKeyTx 阶段二：添加单个外键约束
func (m *Migrator) addForeignKeyTx(ctx context.Context, tx pgx.Tx, pfk pendingForeignKey) error {
	stmt := m.generator.GenerateAddForeignKey(pfk.schema, pfk.tableName, pfk.fk)

	m.logger.Printf("[迁移] [阶段二] [%s.%s] 添加外键 %s -> %s.%s:\n%s",
		pfk.schema, pfk.tableName, pfk.fk.Column, pfk.fk.ForeignTable, pfk.fk.ForeignColumn, stmt)

	if _, err := tx.Exec(ctx, stmt); err != nil {
		return fmt.Errorf("添加外键失败 [%s.%s.%s -> %s.%s]: %w",
			pfk.schema, pfk.tableName, pfk.fk.Column, pfk.fk.ForeignTable, pfk.fk.ForeignColumn, err)
	}

	m.logger.Printf("[迁移] [阶段二] 外键添加成功: %s.%s.%s", pfk.schema, pfk.tableName, pfk.fk.Column)
	return nil
}

// hasNewForeignKeys 检查是否有新的外键需要添加
func hasNewForeignKeys(expected, actual *TableMeta) bool {
	if actual == nil {
		return len(expected.ForeignKeys) > 0
	}

	actualFKMap := make(map[string]bool)
	for _, fk := range actual.ForeignKeys {
		key := fmt.Sprintf("%s->%s.%s", fk.Column, fk.ForeignTable, fk.ForeignColumn)
		actualFKMap[key] = true
	}

	for _, fk := range expected.ForeignKeys {
		key := fmt.Sprintf("%s->%s.%s", fk.Column, fk.ForeignTable, fk.ForeignColumn)
		if !actualFKMap[key] {
			return true
		}
	}

	return false
}

// Deprecated: migrateEntityTx 已废弃，请使用 AutoMigrate（两阶段迁移）
// 此方法保留仅为向后兼容，不处理外键依赖顺序问题
func (m *Migrator) migrateEntityTx(ctx context.Context, tx pgx.Tx, entity Entity) error {
	expected := entity.TableMeta()
	if expected == nil {
		return fmt.Errorf("实体返回的 TableMeta 为空")
	}

	if expected.IsVirtual {
		m.logger.Printf("[迁移] 跳过虚拟表: %s.%s", expected.Schema, expected.Name)
		return nil
	}

	m.logger.Printf("[迁移] 处理表: %s.%s", expected.Schema, expected.Name)

	actual, err := m.reader.GetTableSchema(ctx, expected.Schema, expected.Name)
	if err != nil {
		return fmt.Errorf("读取当前 schema 失败: %w", err)
	}

	diff := m.differ.CompareSchemas(expected, actual)

	if !diff.HasChanges() {
		m.logger.Printf("[迁移] 表 %s.%s 已是最新", expected.Schema, expected.Name)
		return nil
	}

	statements := m.generator.GenerateDDL(diff, expected)

	if len(statements) == 0 {
		m.logger.Printf("[迁移] 未生成 DDL 语句: %s.%s", expected.Schema, expected.Name)
		return nil
	}

	m.logger.Printf("[迁移] 生成 %d 条 DDL 语句: %s.%s",
		len(statements), expected.Schema, expected.Name)

	for i, stmt := range statements {
		m.logger.Printf("[迁移] [%s.%s] 语句 %d/%d:\n%s",
			expected.Schema, expected.Name, i+1, len(statements), stmt)

		if _, err := tx.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("执行语句 %d 失败: %w\n语句: %s", i+1, err, stmt)
		}

		m.logger.Printf("[迁移] 语句 %d/%d 执行成功", i+1, len(statements))
	}

	version := m.generateMigrationVersion(expected.Name)
	checksum := m.generateChecksum(statements)
	migrationName := fmt.Sprintf("auto_migrate_%s.%s", expected.Schema, expected.Name)

	if err := m.recordMigration(ctx, tx, version, migrationName, checksum); err != nil {
		return fmt.Errorf("记录迁移失败: %w", err)
	}

	m.logger.Printf("[迁移] 已记录迁移: %s", version)

	return nil
}

// Deprecated: migrateEntity 已废弃，请使用 AutoMigrate（两阶段迁移）
// 此方法保留仅为向后兼容，不处理外键依赖顺序问题
func (m *Migrator) migrateEntity(ctx context.Context, entity Entity) error {
	expected := entity.TableMeta()
	if expected == nil {
		return fmt.Errorf("实体返回的 TableMeta 为空")
	}

	m.logger.Printf("[迁移] 处理表: %s.%s", expected.Schema, expected.Name)

	actual, err := m.reader.GetTableSchema(ctx, expected.Schema, expected.Name)
	if err != nil {
		return fmt.Errorf("读取当前 schema 失败: %w", err)
	}

	diff := m.differ.CompareSchemas(expected, actual)

	if !diff.HasChanges() {
		m.logger.Printf("[迁移] 表 %s.%s 已是最新", expected.Schema, expected.Name)
		return nil
	}

	statements := m.generator.GenerateDDL(diff, expected)

	if len(statements) == 0 {
		m.logger.Printf("[迁移] 未生成 DDL 语句: %s.%s", expected.Schema, expected.Name)
		return nil
	}

	m.logger.Printf("[迁移] 生成 %d 条 DDL 语句: %s.%s",
		len(statements), expected.Schema, expected.Name)

	return m.executeStatements(ctx, expected.Schema, expected.Name, statements)
}

// executeStatements 执行 DDL 语句列表
// 内部辅助方法，用于兼容旧版 migrateEntity
func (m *Migrator) executeStatements(ctx context.Context, schema, tableName string, statements []string) error {
	for i, stmt := range statements {
		m.logger.Printf("[迁移] [%s.%s] 语句 %d/%d:\n%s",
			schema, tableName, i+1, len(statements), stmt)

		if m.dryRun {
			m.logger.Printf("[迁移] 演练模式：跳过执行")
			continue
		}

		if _, err := m.pool.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("执行语句 %d 失败: %w\n语句: %s", i+1, err, stmt)
		}

		m.logger.Printf("[迁移] 语句 %d/%d 执行成功", i+1, len(statements))
	}

	return nil
}

// MigrateSingle performs migration for a single entity and returns the generated DDL
func (m *Migrator) MigrateSingle(ctx context.Context, entity Entity) ([]string, error) {
	expected := entity.TableMeta()
	if expected == nil {
		return nil, fmt.Errorf("实体返回的 TableMeta 为空")
	}

	// Read current schema from database
	actual, err := m.reader.GetTableSchema(ctx, expected.Schema, expected.Name)
	if err != nil {
		return nil, fmt.Errorf("读取当前 schema 失败: %w", err)
	}

	// Compare schemas
	diff := m.differ.CompareSchemas(expected, actual)

	// Generate DDL statements
	statements := m.generator.GenerateDDL(diff, expected)

	return statements, nil
}

// GetSchemaDiff returns the schema differences without executing migration
func (m *Migrator) GetSchemaDiff(ctx context.Context, entity Entity) (*SchemaDiff, error) {
	expected := entity.TableMeta()
	if expected == nil {
		return nil, fmt.Errorf("实体返回的 TableMeta 为空")
	}

	// Read current schema from database
	actual, err := m.reader.GetTableSchema(ctx, expected.Schema, expected.Name)
	if err != nil {
		return nil, fmt.Errorf("读取当前 schema 失败: %w", err)
	}

	// Compare schemas
	diff := m.differ.CompareSchemas(expected, actual)

	return diff, nil
}

// RunMigrationOptions 迁移运行选项
type RunMigrationOptions struct {
	Entities       []Entity
	EnsureDatabase bool
	Logger         Logger
	DryRun         bool
}

// RunMigration 执行数据库迁移的通用函数
func RunMigration(ctx context.Context, dbURL string, opts RunMigrationOptions) error {
	// 如果需要，确保数据库存在
	if opts.EnsureDatabase {
		if err := ensureDatabaseExists(ctx, dbURL); err != nil {
			return fmt.Errorf("确保数据库存在失败: %w", err)
		}
	}

	// 连接数据库
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("连接数据库失败: %w", err)
	}
	defer pool.Close()

	// 创建迁移器
	migratorOpts := []MigratorOption{
		WithDryRun(opts.DryRun),
	}
	if opts.Logger != nil {
		migratorOpts = append(migratorOpts, WithLogger(opts.Logger))
	}
	migrator := NewMigrator(pool, migratorOpts...)

	// 执行自动迁移
	if err := migrator.AutoMigrate(ctx, opts.Entities...); err != nil {
		return fmt.Errorf("自动迁移失败: %w", err)
	}

	return nil
}

// RunMigrationWithPool 使用已有的连接池执行迁移
func RunMigrationWithPool(ctx context.Context, pool *pgxpool.Pool, opts RunMigrationOptions) error {
	// 如果需要确保数据库存在，需要从 pool 配置中获取 URL
	if opts.EnsureDatabase {
		config := pool.Config()
		dbURL := buildConnectionString(config.ConnConfig)
		if err := ensureDatabaseExists(ctx, dbURL); err != nil {
			return fmt.Errorf("确保数据库存在失败: %w", err)
		}
	}

	// 创建迁移器
	migratorOpts := []MigratorOption{
		WithDryRun(opts.DryRun),
	}
	if opts.Logger != nil {
		migratorOpts = append(migratorOpts, WithLogger(opts.Logger))
	}
	migrator := NewMigrator(pool, migratorOpts...)

	// 执行自动迁移
	if err := migrator.AutoMigrate(ctx, opts.Entities...); err != nil {
		return fmt.Errorf("自动迁移失败: %w", err)
	}

	return nil
}

// ensureDatabaseExists 确保数据库存在，如果不存在则创建
func ensureDatabaseExists(ctx context.Context, dbURL string) error {
	parsedURL, err := url.Parse(dbURL)
	if err != nil {
		return fmt.Errorf("解析数据库 URL 失败: %w", err)
	}

	dbName := strings.TrimPrefix(parsedURL.Path, "/")
	if dbName == "" {
		return fmt.Errorf("URL 中未包含数据库名称")
	}

	parsedURL.Path = "/postgres"
	adminURL := parsedURL.String()

	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return fmt.Errorf("连接 postgres 数据库失败: %w", err)
	}
	defer conn.Close(ctx)

	var exists bool
	err = conn.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", dbName).Scan(&exists)
	if err != nil {
		return fmt.Errorf("检查数据库是否存在失败: %w", err)
	}

	if !exists {
		log.Printf("数据库 %q 不存在，开始创建...", dbName)
		_, err = conn.Exec(ctx, fmt.Sprintf("CREATE DATABASE %q", dbName))
		if err != nil {
			return fmt.Errorf("创建数据库失败: %w", err)
		}
		log.Printf("数据库 %q 创建成功", dbName)
	} else {
		log.Printf("数据库 %q 已存在", dbName)
	}

	return nil
}

// buildConnectionString 从 pgx.ConnConfig 构建连接字符串
func buildConnectionString(config *pgx.ConnConfig) string {
	password := ""
	if config.Password != "" {
		password = ":" + config.Password
	}
	return fmt.Sprintf("postgres://%s%s@%s:%d/%s",
		config.User,
		password,
		config.Host,
		config.Port,
		config.Database,
	)
}
