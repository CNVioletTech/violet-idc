package globals

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"

	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/jackc/pgx/v5"
)

// 启动时查表（主人 12-14 定 Q72）：迁移清单里的表，库里是不是都在。
//
// 关了自动迁移（APP_DATABASE_AUTO_MIGRATE=false）、升级时又没跑 smart migrate 的站会缺新版本加的表
// （2.6.3.0 的原社区版库缺域名、企业邮箱、访问密钥策略、实例过户四组 14 张表）。站点照样起得来，
// 只是用到这些表的页面和定时任务一直报 relation does not exist，管理员很难从这句话想到「该跑 smart migrate」。
//
// **只提醒不拦**：启动日志打一段醒目的提示；后台首页（工作台顶部的部署自检，GET /v1/admin/setup/status 的
// deploy_issues）给一条红色提示。跑完 smart migrate 之后，后台那条下次打开首页时自己消失（MissingTables 会重查）。

// schemaQuerier 查表要用的那一个方法（*pgxpool.Pool 满足；测试里可以换）。
type schemaQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

var (
	schemaMu       sync.RWMutex
	schemaPool     schemaQuerier
	schemaEntities []migrate.Entity
	schemaMissing  []string
)

// CheckSchema 对着迁移清单查一遍库里缺哪些表，记下来并返回（schema.表名，按名字排序）。
// entities 为空时用默认清单（和 RunMigrationsWithEntities 一致）。查询本身失败时返回 nil、不记——
// 查不出来就不提醒，不能因为这一步让启动出岔子。
func CheckSchema(ctx context.Context, pool schemaQuerier, entities []migrate.Entity) ([]string, error) {
	if len(entities) == 0 {
		entities = DefaultMigrationEntities()
	}
	missing, err := missingTables(ctx, pool, entities)
	if err != nil {
		return nil, err
	}
	schemaMu.Lock()
	schemaPool, schemaEntities, schemaMissing = pool, entities, missing
	schemaMu.Unlock()
	return missing, nil
}

// MissingTables 现在还缺哪些表。启动时没缺就直接返回空；缺过的每次重查一遍（管理员可能已经跑了 smart migrate），
// 查询失败时沿用上一次的结果。
func MissingTables(ctx context.Context) []string {
	schemaMu.RLock()
	pool, entities, missing := schemaPool, schemaEntities, schemaMissing
	schemaMu.RUnlock()
	if len(missing) == 0 {
		return nil
	}
	if pool == nil {
		return append([]string(nil), missing...)
	}
	now, err := missingTables(ctx, pool, entities)
	if err != nil {
		return append([]string(nil), missing...)
	}
	schemaMu.Lock()
	schemaMissing = now
	schemaMu.Unlock()
	return now
}

// SetMissingTablesForTest 测试用：直接设「缺哪些表」（不重查）。nil 清空。
func SetMissingTablesForTest(missing []string) {
	schemaMu.Lock()
	schemaPool, schemaEntities, schemaMissing = nil, nil, missing
	schemaMu.Unlock()
}

// SchemaHint 缺表时给管理员的一句话（日志和后台共用）：缺几张、是哪些、怎么办。
func SchemaHint(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	const show = 12
	names := missing
	more := ""
	if len(names) > show {
		names, more = names[:show], "等"
	}
	return "数据库里缺 " + strconv.Itoa(len(missing)) + " 张表（" + strings.Join(trimPublic(names), "、") + more +
		"），多半是关了自动迁移（APP_DATABASE_AUTO_MIGRATE=false）、升级时没跑 smart migrate。" +
		"站点照常运行，但用到这些表的功能会报错。"
}

// SchemaFixCommand 要执行的那条命令（后台提示里给「复制」按钮用）。
const SchemaFixCommand = "./smart migrate"

// SchemaFix 照着做就能好的那一段（日志和后台共用）。
const SchemaFix = "停掉服务，在程序目录执行 " + SchemaFixCommand + "（配置文件不在当前目录的用 ./smart -c /路径/smart.conf migrate），再启动；" +
	"Docker 部署的把 backend.env 里 APP_DATABASE_AUTO_MIGRATE 临时改成 true 重启一次后端，建完表再改回去。"

func missingTables(ctx context.Context, pool schemaQuerier, entities []migrate.Entity) ([]string, error) {
	if pool == nil {
		return nil, nil
	}
	have := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT table_schema, table_name FROM information_schema.tables
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var schema, name string
		if err := rows.Scan(&schema, &name); err != nil {
			return nil, err
		}
		have[schema+"."+name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return missingFrom(entities, have), nil
}

// missingFrom 清单里有、have 里没有的表（虚拟表不算；没写 schema 的按 public，和迁移器一致）。
func missingFrom(entities []migrate.Entity, have map[string]bool) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, e := range entities {
		m := e.TableMeta()
		if m == nil || m.IsVirtual || m.Name == "" {
			continue
		}
		schema := m.Schema
		if schema == "" {
			schema = "public"
		}
		key := schema + "." + m.Name
		if seen[key] || have[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func trimPublic(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.TrimPrefix(n, "public.")
	}
	return out
}
