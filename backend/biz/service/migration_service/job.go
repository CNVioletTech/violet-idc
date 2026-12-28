package migration_service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// Job 任务的 API 视图。
type Job struct {
	ID           int64          `json:"id"`
	SourceSystem string         `json:"source_system"`
	SourcePath   string         `json:"source_path"`
	SourceLabel  string         `json:"source_label"`
	Status       string         `json:"status"`
	Progress     map[string]any `json:"progress"`
	Options      map[string]any `json:"options"`
	Probe        map[string]any `json:"probe"`
	Report       map[string]any `json:"report"`
	Error        string         `json:"error"`
	OperatorID   int64          `json:"operator_id"`
	StartedAt    string         `json:"started_at"`
	FinishedAt   string         `json:"finished_at"`
	CreatedAt    string         `json:"created_at"`
	// startedAt 这个 Job 说的是哪一次执行，见 thisRun
	startedAt time.Time
	// Rollback 现在能不能撤回、为什么。只有详情接口带（要查十几张表，列表 3 秒轮询一次，不算）。
	Rollback *RollbackCheck `json:"rollback,omitempty"`
}

// running 进程内正在跑的任务（一个任务同一时刻只跑一次；多副本部署靠状态 CAS）。
var running sync.Map // jobID → *runHandle

type runHandle struct{ cancel context.CancelFunc }

const (
	// jobHeartbeat 执行中的任务隔这么久刷新一次 updated_at（读几 GB 的备份时很久没有进度可报）
	jobHeartbeat = 15 * time.Second
	// jobStaleAfter 执行中的任务这么久没有刷新过 updated_at，就当跑它的进程已经不在了。
	jobStaleAfter = 2 * time.Minute
)

const (
	msgJobCancelled   = "已取消（已写入的部分保留并已登记，可以再次执行补齐，或者撤回）"
	msgJobInterrupted = "任务中断了：执行它的服务重启或退出了（已写入的部分保留并已登记，可以再次执行补齐，或者撤回）"
)

// settleInterrupted 给中断的任务收尾：状态还是执行中，本进程没在跑、又很久没有心跳的，改成失败，
// 之后就能再次执行或撤回。看列表、看详情、执行、取消、撤回之前都先做一次。
func settleInterrupted(ctx context.Context) {
	mine := []int64{}
	running.Range(func(k, _ any) bool { mine = append(mine, k.(int64)); return true })
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET status = $1, error = $2, finished_at = NOW(), updated_at = NOW()
		WHERE status IN ('probing', 'dry_running', 'running') AND updated_at < NOW() - $3::interval AND NOT (id = ANY($4::bigint[]))`,
		entity.MigrationJobFailed, msgJobInterrupted, jobStaleAfter, mine)
	if err != nil {
		hlog.CtxErrorf(ctx, "migration: 收尾中断的任务: %v", err)
	} else if n := tag.RowsAffected(); n > 0 {
		hlog.CtxWarnf(ctx, "migration: %d 个中断的任务改成失败", n)
	}
}

// heartbeat 任务执行期间定时刷新 updated_at，直到 ctx 结束。
func heartbeat(ctx context.Context, id int64) {
	t := time.NewTicker(jobHeartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET updated_at = NOW() WHERE id = $1 AND status IN ('probing', 'dry_running', 'running')`, id)
		}
	}
}

// CreateJob 新建任务：校验文件存在且是支持的格式。
func CreateJob(ctx context.Context, sourcePath, system, label string, operatorID int64, opts Options) (*Job, error) {
	sourcePath = strings.TrimSpace(sourcePath)
	if sourcePath == "" {
		return nil, errors.New("备份文件路径不能为空")
	}
	st, err := os.Stat(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("备份文件不可读: %w", err)
	}
	if st.IsDir() || !migrate.Ext(sourcePath) {
		return nil, errors.New("备份文件必须是 .sql / .sql.gz / .zip / .tar.gz")
	}
	if system != "" {
		if _, err := migrate.NewSource(migrate.System(system)); err != nil {
			return nil, err
		}
	}
	optJSON := jsonArg(opts)
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO migration_jobs (source_system, source_path, source_label, status, options, operator_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, NOW(), NOW()) RETURNING id`,
		system, sourcePath, trunc(label, 100), entity.MigrationJobCreated, optJSON, operatorID).Scan(&id); err != nil {
		return nil, err
	}
	return GetJob(ctx, id)
}

const jobSelect = `SELECT id, source_system, source_path, source_label, status, progress, options, probe, report, error, operator_id,
	COALESCE(to_char(started_at, 'YYYY-MM-DD HH24:MI:SS'), ''), COALESCE(to_char(finished_at, 'YYYY-MM-DD HH24:MI:SS'), ''), to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'),
	COALESCE(started_at, 'epoch')
	FROM migration_jobs`

func scanJob(row interface{ Scan(...any) error }) (*Job, error) {
	j := &Job{}
	var progress, options, probe, report []byte
	if err := row.Scan(&j.ID, &j.SourceSystem, &j.SourcePath, &j.SourceLabel, &j.Status, &progress, &options, &probe, &report, &j.Error, &j.OperatorID, &j.StartedAt, &j.FinishedAt, &j.CreatedAt, &j.startedAt); err != nil {
		return nil, err
	}
	_ = sonic.Unmarshal(progress, &j.Progress)
	_ = sonic.Unmarshal(options, &j.Options)
	_ = sonic.Unmarshal(probe, &j.Probe)
	_ = sonic.Unmarshal(report, &j.Report)
	return j, nil
}

// GetJob 单条。
func GetJob(ctx context.Context, id int64) (*Job, error) {
	return scanJob(globals.DB.Pool.QueryRow(ctx, jobSelect+` WHERE id = $1`, id))
}

// JobDetail 详情页用：任务本身，加上现在能不能撤回、为什么。
func JobDetail(ctx context.Context, id int64) (*Job, error) {
	settleInterrupted(ctx)
	j, err := GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	j.Rollback = CheckRollback(ctx, j)
	return j, nil
}

// ListJobs 最近的任务（新在前）。
func ListJobs(ctx context.Context, limit int) ([]*Job, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	settleInterrupted(ctx)
	rows, err := globals.DB.Pool.Query(ctx, jobSelect+` ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if out == nil {
		out = []*Job{}
	}
	return out, rows.Err()
}

// UpdateOptions 改导入口径（只允许未在跑的任务）。
func UpdateOptions(ctx context.Context, id int64, opts Options, label string) error {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET options = $2::jsonb, source_label = COALESCE(NULLIF($3, ''), source_label), updated_at = NOW()
		WHERE id = $1 AND status NOT IN ('probing', 'dry_running', 'running')`, id, jsonArg(opts), trunc(label, 100))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("任务正在执行，不能改口径")
	}
	return nil
}

// Mode 启动模式。
type Mode string

const (
	ModeProbe  Mode = "probe"
	ModeDryRun Mode = "dry_run"
	ModeRun    Mode = "run"
)

// Start 在后台启动探测 / 预演 / 导入。状态 CAS 保证同一任务不会并发跑；导入还要看同一来源有没有别的任务在写。
func Start(ctx context.Context, id int64, mode Mode, operatorID int64) error {
	settleInterrupted(ctx)
	j, err := GetJob(ctx, id)
	if err != nil {
		return errors.New("任务不存在")
	}
	var next string
	switch mode {
	case ModeProbe:
		next = entity.MigrationJobProbing
	case ModeDryRun:
		next = entity.MigrationJobDryRunning
	case ModeRun:
		next = entity.MigrationJobRunning
		if j.SourceSystem == "" {
			return errors.New("先探测识别来源系统")
		}
	default:
		return errors.New("未知模式")
	}
	err = pgx.BeginFunc(ctx, globals.DB.Pool, func(tx pgx.Tx) error {
		if mode == ModeRun {
			if err := gateSource(ctx, tx, id, j.SourceSystem); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `UPDATE migration_jobs SET status = $2, error = '', progress = '{}'::jsonb, started_at = clock_timestamp(), finished_at = NULL, updated_at = NOW()
			WHERE id = $1 AND status NOT IN ('probing', 'dry_running', 'running', 'rolled_back') RETURNING started_at`, id, next).Scan(&j.startedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("任务正在执行或已撤回")
		}
		return err
	})
	if err != nil {
		return err
	}
	bg, cancel := context.WithCancel(context.Background())
	h := &runHandle{cancel}
	running.Store(id, h)
	go func() {
		// 只摘自己的：状态一落库别人就能再次执行，那时这里已经是新的一次了
		defer running.CompareAndDelete(id, h)
		defer cancel()
		// 心跳跟着这一次执行走，不跟着取消走：取消以后读备份还要一会儿才停得下来，这期间别的进程不能当它中断了
		alive, stopHeartbeat := context.WithCancel(context.Background())
		defer stopHeartbeat()
		go heartbeat(alive, id)
		runJob(bg, j, mode, operatorID)
	}()
	return nil
}

// MarkCLIJob 命令行跑完后把任务标成已完成（报告由 CLI 打印，这里只收口状态）。
func MarkCLIJob(ctx context.Context, id int64) {
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET status = $2, finished_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = $3`,
		id, entity.MigrationJobSucceeded, entity.MigrationJobCreated)
}

// Cancel 取消正在执行的任务。发出取消就返回 true：手上那一条写完才停，停下以后状态变成「已取消」。
// 已写入的行保留并已登记，可以再次执行补齐，或者撤回。没有在执行、或者在别的服务进程里执行的返回 false；
// 执行它的进程已经不在了的，顺手收尾（见 settleInterrupted）。
func Cancel(ctx context.Context, id int64) bool {
	if v, ok := running.Load(id); ok {
		v.(*runHandle).cancel()
		return true
	}
	settleInterrupted(ctx)
	return false
}

// thisRun 任务还停在这一次执行上（$1 = 任务 id，$2 = 这一次的开始时间）。别的进程判它中断以后，任务可能已经
// 撤回、或者又执行了一次，晚到的旧一次不能再改它的状态。
const thisRun = ` WHERE id = $1 AND started_at = $2 AND status IN ('probing', 'dry_running', 'running')`

func setProgress(ctx context.Context, j *Job, stage string, done, total int) {
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET progress = $3::jsonb, updated_at = NOW()`+thisRun,
		j.ID, j.startedAt, jsonArg(map[string]any{"stage": stage, "done": done, "total": total, "at": time.Now().Format(time.RFC3339)}))
}

// finish 给这一次执行落终态。
func finish(ctx context.Context, j *Job, status string, patch map[string]any, errMsg string) {
	set := []string{"status = $3", "error = $4", "finished_at = NOW()", "updated_at = NOW()"}
	args := []any{j.ID, j.startedAt, status, trunc(errMsg, 2000)}
	n := 5
	for k, v := range patch {
		set = append(set, fmt.Sprintf("%s = $%d::jsonb", k, n))
		args = append(args, jsonArg(v))
		n++
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET `+strings.Join(set, ", ")+thisRun, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "migration job %d: 写结果 %s: %v", j.ID, status, err)
	} else if tag.RowsAffected() == 0 {
		hlog.CtxWarnf(ctx, "migration job %d: 这一次执行已经不算数了（被判中断后撤回或重新执行过），结果 %s 不写回", j.ID, status)
	}
}

// runJob stop 只是取消信号；写库（包括最后落状态）用不会被取消的 ctx，不然一取消状态就写不回去了。
func runJob(stop context.Context, j *Job, mode Mode, operatorID int64) {
	ctx := context.WithoutCancel(stop)
	defer func() {
		if r := recover(); r != nil {
			hlog.Errorf("migration job %d panic: %v", j.ID, r)
			finish(context.Background(), j, entity.MigrationJobFailed, nil, fmt.Sprintf("panic: %v", r))
		}
	}()
	// 探测总要做一遍（识别来源、拿表清单）
	probe, err := migrate.ProbeFile(j.SourcePath)
	if stop.Err() != nil {
		finish(ctx, j, entity.MigrationJobCancelled, nil, msgJobCancelled)
		return
	}
	if err != nil {
		finish(ctx, j, entity.MigrationJobFailed, nil, "探测失败: "+err.Error())
		return
	}
	system := migrate.System(j.SourceSystem)
	if system == "" {
		system = probe.System
	}
	probeView := map[string]any{
		"system": string(system), "tables": len(probe.Tables), "rows": probe.TotalRows, "bytes": probe.Bytes, "skip_bytes": probe.SkipBytes,
		"skip_tables": probe.SkipTables, "top_tables": topTables(probe, 30),
	}
	if system == "" {
		finish(ctx, j, entity.MigrationJobFailed, map[string]any{"probe": probeView}, "认不出来源系统（既不是魔方财务 3.x 也不是魔方业务系统 v10）")
		return
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET source_system = $2, probe = $3::jsonb, updated_at = NOW() WHERE id = $1`, j.ID, string(system), jsonArg(probeView))
	src, err := migrate.NewSource(system)
	if err != nil {
		finish(ctx, j, entity.MigrationJobFailed, nil, err.Error())
		return
	}
	ds, err := migrate.LoadFile(j.SourcePath, src)
	if stop.Err() != nil {
		finish(ctx, j, entity.MigrationJobCancelled, map[string]any{"probe": probeView}, msgJobCancelled)
		return
	}
	if err != nil {
		finish(ctx, j, entity.MigrationJobFailed, nil, "读取备份失败: "+err.Error())
		return
	}
	probeView["version"] = ds.Version
	probeView["meta"] = ds.Meta
	probeView["counts"] = map[string]int{
		"groups": len(ds.Groups), "clients": len(ds.Clients), "admins": len(ds.Admins), "categories": len(ds.Categories), "upstreams": len(ds.Upstreams),
		"servers": len(ds.Servers), "products": len(ds.Products), "hosts": len(ds.Hosts), "orders": len(ds.Orders), "invoices": len(ds.Invoices),
		"credit_logs": len(ds.CreditLogs), "transactions": len(ds.Transactions), "tickets": len(ds.Tickets), "promos": len(ds.PromoCodes), "articles": len(ds.Articles),
	}
	probeView["summary"] = summarize(ds)
	probeView["warnings"] = ds.Warnings
	label := j.SourceLabel
	if label == "" {
		label = strings.TrimSpace(map[migrate.System]string{migrate.SystemMofang3: "魔方财务", migrate.SystemZJMF10: "魔方业务管理系统"}[system] + " " + ds.Version)
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET source_label = $2 WHERE id = $1 AND source_label = ''`, j.ID, label)
	}
	if mode == ModeProbe {
		finish(ctx, j, entity.MigrationJobProbed, map[string]any{"probe": probeView}, "")
		return
	}
	opt := DefaultOptions()
	if raw, err := sonic.Marshal(j.Options); err == nil && len(j.Options) > 0 {
		_ = sonic.Unmarshal(raw, &opt)
	}
	opt.JobID = j.ID
	opt.OperatorID = operatorID
	opt.DryRun = mode == ModeDryRun
	opt.SourceLabel = label
	opt.Progress = func(stage string, done, total int) { setProgress(ctx, j, stage, done, total) }
	rep, runErr := Run(stop, ds, opt)
	status := entity.MigrationJobSucceeded
	if mode == ModeDryRun {
		status = entity.MigrationJobDryRunDone
	}
	errMsg := ""
	if runErr != nil {
		status = entity.MigrationJobFailed
		errMsg = runErr.Error()
		if errors.Is(runErr, context.Canceled) {
			status, errMsg = entity.MigrationJobCancelled, msgJobCancelled
		}
	}
	patch := map[string]any{"probe": probeView}
	if rep != nil {
		patch["report"] = rep
	}
	finish(ctx, j, status, patch, errMsg)
}

func topTables(p *migrate.Probe, n int) []map[string]any {
	tables := append([]migrate.ProbeTable(nil), p.Tables...)
	// 行数多的在前，跳过的表按字节排在最后
	for i := 0; i < len(tables); i++ {
		for k := i + 1; k < len(tables); k++ {
			if tables[k].Rows > tables[i].Rows {
				tables[i], tables[k] = tables[k], tables[i]
			}
		}
	}
	var out []map[string]any
	for i, t := range tables {
		if i >= n {
			break
		}
		out = append(out, map[string]any{"name": t.Name, "rows": t.Rows, "columns": t.Columns, "skipped": t.Skipped, "bytes": t.Bytes})
	}
	return out
}

// summarize 预检里给人看的口径：实例状态分布、密码方案、上游/服务器清单、余额合计。
func summarize(ds *migrate.Dataset) map[string]any {
	hostStatus := map[string]int{}
	for _, h := range ds.Hosts {
		hostStatus[h.Status]++
	}
	schemes := map[string]int{}
	total := "0"
	negative := 0
	for _, c := range ds.Clients {
		schemes[string(c.PasswordScheme)]++
		if !isZero(c.Credit) {
			total = money.Add(total, money.Normalize(c.Credit))
			if strings.HasPrefix(strings.TrimSpace(c.Credit), "-") {
				negative++
			}
		}
	}
	var upstreams, servers []map[string]any
	for _, u := range ds.Upstreams {
		upstreams = append(upstreams, map[string]any{"src_id": u.SrcID, "name": u.Name, "kind": u.Kind, "url": u.URL})
	}
	for _, s := range ds.Servers {
		servers = append(servers, map[string]any{"src_id": s.SrcID, "name": s.Name, "module": s.Module, "url": s.URL})
	}
	routes := map[string]int{}
	for _, p := range ds.Products {
		switch {
		case p.UpstreamSrcID > 0:
			routes["upstream"]++
		case p.Module != "":
			routes[p.Module]++
		default:
			routes["manual"]++
		}
	}
	return map[string]any{
		"host_status": hostStatus, "password_schemes": schemes, "balance_total": total, "balance_negative_clients": negative,
		"upstreams": upstreams, "servers": servers, "product_routes": routes,
	}
}
