// Package migration_service 把 pkg/interop/migrate 读出的 Dataset 写进本平台，并管理迁移任务。
//
// 幂等靠 migration_links：每条写进来的目标行都登记 (source_system, source_table, source_id) →
// (target_table, target_id)。再跑一次时命中登记的直接复用（matched），只补没登记的（created）；
// 按 job_id 可以把一批撤回。
package migration_service

import (
	"context"
	"errors"
	"fmt"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"

	"github.com/jackc/pgx/v5"
)

// 登记种类
const (
	LinkCreated = "created" // 本次新建，回滚时删除
	LinkMatched = "matched" // 命中已有数据（邮箱相同的客户等），回滚时不动
	LinkBalance = "balance" // 期初余额已入账（target = 资产账户），回滚时反向调账
)

type linkKey struct {
	table string
	id    int64
}

type linkVal struct {
	targetTable string
	targetID    int64
	kind        string
}

// linkStore 一次任务内的登记缓存：启动时把该来源系统的全部登记读进内存，写时同步落库。
type linkStore struct {
	system migrate.System
	jobID  int64
	dryRun bool
	m      map[linkKey]linkVal
}

func loadLinks(ctx context.Context, system migrate.System, jobID int64, dryRun bool) (*linkStore, error) {
	ls := &linkStore{system: system, jobID: jobID, dryRun: dryRun, m: map[linkKey]linkVal{}}
	if globals.DB == nil || globals.DB.Pool == nil {
		return ls, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT source_table, source_id, target_table, target_id, kind
		  FROM migration_links WHERE source_system = $1`, string(system))
	if err != nil {
		return nil, fmt.Errorf("读取 migration_links: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k linkKey
		var v linkVal
		if err := rows.Scan(&k.table, &k.id, &v.targetTable, &v.targetID, &v.kind); err != nil {
			return nil, err
		}
		ls.m[k] = v
	}
	return ls, rows.Err()
}

// get 已登记的目标 id（0 = 没有）。
func (ls *linkStore) get(table string, id int64) int64 {
	if v, ok := ls.m[linkKey{table, id}]; ok {
		return v.targetID
	}
	return 0
}

func (ls *linkStore) has(table string, id int64) bool {
	_, ok := ls.m[linkKey{table, id}]
	return ok
}

// put 登记；tx 非 nil 时随目标行同一事务写入。dry-run 只进内存。
func (ls *linkStore) put(ctx context.Context, tx pgx.Tx, table string, id int64, targetTable string, targetID int64, kind string) error {
	ls.m[linkKey{table, id}] = linkVal{targetTable, targetID, kind}
	if ls.dryRun {
		return nil
	}
	const q = `INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind, created_at)
	           VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
	           ON CONFLICT (source_system, source_table, source_id) DO UPDATE
	             SET target_table = EXCLUDED.target_table, target_id = EXCLUDED.target_id, kind = EXCLUDED.kind`
	var err error
	if tx != nil {
		_, err = tx.Exec(ctx, q, ls.jobID, string(ls.system), table, id, targetTable, targetID, kind)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, q, ls.jobID, string(ls.system), table, id, targetTable, targetID, kind)
	}
	return err
}

// errAlreadyLinked 这条来源记录刚被别的任务登记过。
var errAlreadyLinked = errors.New("别的任务刚登记过这条记录")

// putOnce 只登记没登记过的；撞上了返回 errAlreadyLinked，调用方要把同一事务里写的东西一起回滚。动钱的登记用它。
func (ls *linkStore) putOnce(ctx context.Context, tx pgx.Tx, table string, id int64, targetTable string, targetID int64, kind string) error {
	if !ls.dryRun {
		tag, err := tx.Exec(ctx, `INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NOW()) ON CONFLICT (source_system, source_table, source_id) DO NOTHING`,
			ls.jobID, string(ls.system), table, id, targetTable, targetID, kind)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errAlreadyLinked
		}
	}
	ls.m[linkKey{table, id}] = linkVal{targetTable, targetID, kind}
	return nil
}

// relink 把一条登记改指到新建的目标，并记到本次任务名下（撤回本次任务时一并撤掉）。
// 用在「登记过的目标已经被删、这次重建」的情形；put 冲突时不改 job_id，不能直接用。
func (ls *linkStore) relink(ctx context.Context, tx pgx.Tx, table string, id int64, targetTable string, targetID int64) error {
	ls.m[linkKey{table, id}] = linkVal{targetTable, targetID, LinkCreated}
	if ls.dryRun {
		return nil
	}
	const q = `INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind, created_at)
	           VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
	           ON CONFLICT (source_system, source_table, source_id) DO UPDATE
	             SET job_id = EXCLUDED.job_id, target_table = EXCLUDED.target_table,
	                 target_id = EXCLUDED.target_id, kind = EXCLUDED.kind`
	var err error
	if tx != nil {
		_, err = tx.Exec(ctx, q, ls.jobID, string(ls.system), table, id, targetTable, targetID, LinkCreated)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, q, ls.jobID, string(ls.system), table, id, targetTable, targetID, LinkCreated)
	}
	return err
}
