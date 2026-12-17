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
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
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
}

// running 进程内正在跑的任务（一个任务同一时刻只跑一次；多副本部署靠状态 CAS）。
var running sync.Map // jobID → context.CancelFunc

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
	COALESCE(to_char(started_at, 'YYYY-MM-DD HH24:MI:SS'), ''), COALESCE(to_char(finished_at, 'YYYY-MM-DD HH24:MI:SS'), ''), to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
	FROM migration_jobs`

func scanJob(row interface{ Scan(...any) error }) (*Job, error) {
	j := &Job{}
	var progress, options, probe, report []byte
	if err := row.Scan(&j.ID, &j.SourceSystem, &j.SourcePath, &j.SourceLabel, &j.Status, &progress, &options, &probe, &report, &j.Error, &j.OperatorID, &j.StartedAt, &j.FinishedAt, &j.CreatedAt); err != nil {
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

// ListJobs 最近的任务（新在前）。
func ListJobs(ctx context.Context, limit int) ([]*Job, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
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

// Start 在后台启动探测 / 预演 / 导入。状态 CAS 保证同一任务不会并发跑。
func Start(ctx context.Context, id int64, mode Mode, operatorID int64) error {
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
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET status = $2, error = '', progress = '{}'::jsonb, started_at = NOW(), finished_at = NULL, updated_at = NOW()
		WHERE id = $1 AND status NOT IN ('probing', 'dry_running', 'running', 'rolled_back')`, id, next)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("任务正在执行或已撤回")
	}
	bg, cancel := context.WithCancel(context.Background())
	running.Store(id, cancel)
	go func() {
		defer running.Delete(id)
		defer cancel()
		runJob(bg, j, mode, operatorID)
	}()
	return nil
}

// MarkCLIJob 命令行跑完后把任务标成已完成（报告由 CLI 打印，这里只收口状态）。
func MarkCLIJob(ctx context.Context, id int64) {
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET status = $2, finished_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = $3`,
		id, entity.MigrationJobSucceeded, entity.MigrationJobCreated)
}

// Cancel 取消进程内正在跑的任务（尽力而为：已写入的行保留并已登记，可再跑或撤回）。
func Cancel(id int64) bool {
	if v, ok := running.Load(id); ok {
		v.(context.CancelFunc)()
		return true
	}
	return false
}

func setProgress(ctx context.Context, id int64, stage string, done, total int) {
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET progress = $2::jsonb, updated_at = NOW() WHERE id = $1`,
		id, jsonArg(map[string]any{"stage": stage, "done": done, "total": total, "at": time.Now().Format(time.RFC3339)}))
}

func finish(ctx context.Context, id int64, status string, patch map[string]any, errMsg string) {
	set := []string{"status = $2", "error = $3", "finished_at = NOW()", "updated_at = NOW()"}
	args := []any{id, status, trunc(errMsg, 2000)}
	n := 4
	for k, v := range patch {
		set = append(set, fmt.Sprintf("%s = $%d::jsonb", k, n))
		args = append(args, jsonArg(v))
		n++
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...)
}

func runJob(ctx context.Context, j *Job, mode Mode, operatorID int64) {
	defer func() {
		if r := recover(); r != nil {
			hlog.Errorf("migration job %d panic: %v", j.ID, r)
			finish(context.Background(), j.ID, entity.MigrationJobFailed, nil, fmt.Sprintf("panic: %v", r))
		}
	}()
	// 探测总要做一遍（识别来源、拿表清单）
	probe, err := migrate.ProbeFile(j.SourcePath)
	if err != nil {
		finish(ctx, j.ID, entity.MigrationJobFailed, nil, "探测失败: "+err.Error())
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
		finish(ctx, j.ID, entity.MigrationJobFailed, map[string]any{"probe": probeView}, "认不出来源系统（既不是魔方财务 3.x 也不是魔方业务系统 v10）")
		return
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE migration_jobs SET source_system = $2, probe = $3::jsonb, updated_at = NOW() WHERE id = $1`, j.ID, string(system), jsonArg(probeView))
	src, err := migrate.NewSource(system)
	if err != nil {
		finish(ctx, j.ID, entity.MigrationJobFailed, nil, err.Error())
		return
	}
	ds, err := migrate.LoadFile(j.SourcePath, src)
	if err != nil {
		finish(ctx, j.ID, entity.MigrationJobFailed, nil, "读取备份失败: "+err.Error())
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
		finish(ctx, j.ID, entity.MigrationJobProbed, map[string]any{"probe": probeView}, "")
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
	opt.Progress = func(stage string, done, total int) { setProgress(ctx, j.ID, stage, done, total) }
	rep, runErr := Run(ctx, ds, opt)
	status := entity.MigrationJobSucceeded
	if mode == ModeDryRun {
		status = entity.MigrationJobDryRunDone
	}
	errMsg := ""
	if runErr != nil {
		status = entity.MigrationJobFailed
		errMsg = runErr.Error()
		if errors.Is(runErr, context.Canceled) {
			errMsg = "已取消（已写入的部分保留并已登记，可再次执行补齐或撤回）"
		}
	}
	patch := map[string]any{"probe": probeView}
	if rep != nil {
		patch["report"] = rep
	}
	finish(ctx, j.ID, status, patch, errMsg)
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

// Rollback 撤回一批：删掉该任务新建的行（倒序），反向调账，登记删除。
func Rollback(ctx context.Context, id int64, operatorID int64) (map[string]int, error) {
	j, err := GetJob(ctx, id)
	if err != nil {
		return nil, errors.New("任务不存在")
	}
	if j.Status == entity.MigrationJobRunning || j.Status == entity.MigrationJobDryRunning || j.Status == entity.MigrationJobProbing {
		return nil, errors.New("任务正在执行")
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, source_table, source_id, target_table, target_id, kind FROM migration_links WHERE job_id = $1 ORDER BY id DESC`, id)
	if err != nil {
		return nil, err
	}
	type link struct {
		id                    int64
		srcTable, targetTable string
		srcID, targetID       int64
		kind                  string
	}
	var links []link
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.id, &l.srcTable, &l.srcID, &l.targetTable, &l.targetID, &l.kind); err != nil {
			rows.Close()
			return nil, err
		}
		links = append(links, l)
	}
	rows.Close()
	deleted := map[string]int{}
	assetRepo := repo.NewAssetRepo()
	for _, l := range links {
		switch l.kind {
		case LinkBalance:
			// 反向调账：把当初入的余额扣回去。入账时 reason + " | " + remark 落在 asset_transactions.description，
			// remark 是 "<系统>:client#<来源id>"，按它找回当时的金额
			var amount string
			_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(amount::text, '0') FROM asset_transactions
				WHERE account_id = $1 AND description LIKE '%' || $2 AND description NOT LIKE '%rollback:%' ORDER BY id DESC LIMIT 1`,
				l.targetID, fmt.Sprintf("%s:%s#%d", j.SourceSystem, "client", l.srcID)).Scan(&amount)
			if amount != "" && !isZero(amount) {
				remark := fmt.Sprintf("rollback:%s:client#%d", j.SourceSystem, l.srcID)
				if assetRepo.AdminAdjustAssetAccount(ctx, &repo.AdjustAggregateReq{AccountId: l.targetID, Amount: money.Sub("0", money.Normalize(amount)), OperatorID: operatorID, Reason: "撤回迁移期初余额", Remark: &remark}) {
					deleted["balances"]++
				}
			}
		case LinkCreated:
			table := l.targetTable
			switch table {
			case "service_instances":
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_upstream_expiry WHERE service_instance_id = $1`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_customer_notes WHERE service_instance_id = $1`, l.targetID)
			case "orders":
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM order_items WHERE order_id = $1`, l.targetID)
			case "tickets":
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM ticket_replies WHERE ticket_id = $1`, l.targetID)
			case "products":
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, l.targetID)
			case "tenants":
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM transaction_records WHERE tenant_id = $1`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_accounts WHERE tenant_id = $1`, l.targetID)
				_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM legacy_records WHERE tenant_id = $1`, l.targetID)
			}
			if !safeTable(table) {
				continue
			}
			var uid int64
			if table == "tenants" {
				_ = globals.DB.Pool.QueryRow(ctx, `SELECT user_id FROM tenants WHERE id = $1`, l.targetID).Scan(&uid)
			}
			if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM `+table+` WHERE id = $1`, l.targetID); err == nil {
				deleted[table]++
			}
			// 租户删掉后再删用户（tenants.user_id 有外键，反过来会被拒）
			if uid > 0 {
				if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1 AND extra->>'source' = $2`, uid, j.SourceSystem); err == nil {
					deleted["users"]++
				}
			}
		}
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM migration_links WHERE id = $1`, l.id)
	}
	// 占位商品 / 默认分类：没有别的东西引用时一并清掉
	for _, code := range []string{"mig-" + j.SourceSystem + "-unknown"} {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products p WHERE p.code = $1 AND NOT EXISTS (SELECT 1 FROM order_items oi WHERE oi.product_id = p.id)`, code)
	}
	// 兜底分类被删过再重建时编码带 -rN 后缀（writer.freeCategoryCode）
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories c WHERE (c.code = $1 OR left(c.code, length($1) + 2) = $1 || '-r')
		AND NOT EXISTS (SELECT 1 FROM products p WHERE p.category_id = c.id)`, "mig-"+j.SourceSystem+"-default")
	finish(ctx, id, entity.MigrationJobRolledBack, map[string]any{"report": map[string]any{"rolled_back": deleted, "at": time.Now().Format(time.RFC3339)}}, "")
	return deleted, nil
}

// safeTable 回滚只允许删这些表（表名来自登记，不来自请求，但仍白名单兜底）。
func safeTable(t string) bool {
	switch t {
	case "customer_groups", "admins", "product_categories", "provisioner_endpoints", "products", "tenants", "service_instances",
		"orders", "ticket_categories", "tickets", "legacy_records", "kb_articles", "announcements", "coupon_templates",
		"reseller_levels", "resellers":
		return true
	}
	return false
}
