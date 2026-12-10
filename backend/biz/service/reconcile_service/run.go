// Package reconcile_service 对账：把 docs/finance_reconcile.sql 的 5 项检查做成接口——
// 发起一次对账（异步执行，有运行状态）、历史记录、每项检查的结果和差异明细。
//
// 只读：业务表只有 SELECT，而且整轮跑在一个 REPEATABLE READ READ ONLY 事务里（写语句会直接报错）；
// 不修数据、不自动冲正。写的只有本包自己的运行记录（reconcile_runs / reconcile_diffs）。
// 结果与 make reconcile 一致：违规行数用的是脚本里的原句（见 checks.go 与 checks_test.go）。
package reconcile_service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	// DetailLimit 每项检查最多存多少行差异明细（违规行数照实记，明细超过时 truncated=true）。
	DetailLimit = 500
	// runTimeout 一轮对账最长跑多久；单条语句另有 statement_timeout。
	runTimeout = 10 * time.Minute
	// 跑着的一轮每 heartbeatEvery 刷一次 updated_at（心跳）。下次发起时，心跳停了超过 heartbeatLost
	// 的「运行中」视为进程中途退出（重启、发版），标成失败、马上能重新发起；不再像以前那样要等 30 分钟。
	// 心跳还在、但跑过了 runTimeout 加余量的，同样标失败（兜底）。
	heartbeatEvery = 15 * time.Second
	heartbeatLost  = time.Minute
	staleAfter     = runTimeout + time.Minute
)

// sweepStale 把已经死掉的「运行中」标成失败，免得永远占着（同一时刻只能有一轮在跑）。
func sweepStale(ctx context.Context) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE reconcile_runs SET status = 'failed', error = '运行中断（进程退出或超时），请重新发起',
		       finished_at = NOW(), updated_at = NOW()
		 WHERE status = 'running'
		   AND (updated_at < NOW() - make_interval(secs => $1) OR started_at < NOW() - make_interval(secs => $2))`,
		heartbeatLost.Seconds(), staleAfter.Seconds()); err != nil {
		hlog.CtxWarnf(ctx, "reconcile: 清理中断的对账失败: %v", err)
	}
}

// CheckResult 一项检查的结果（存在 reconcile_runs.summary 里）。
//
// 标题、说明、技术细节读的时候按编号从当前代码里补（fillText），老记录也显示新的白话文案；
// 存进 summary 的只有结果本身。
type CheckResult struct {
	No          int        `json:"no"`
	Key         string     `json:"key"`
	Title       string     `json:"title"`       // 白话标题
	Name        string     `json:"name"`        // 脚本里的检查名（技术名称）
	Description string     `json:"description"` // 白话说明：发生了什么、可能的原因
	RefType     string     `json:"ref_type"`
	Technical   *Technical `json:"technical,omitempty"`
	Violations  int64      `json:"violations"`   // 违规行数（与 make reconcile 一致）
	DetailCount int        `json:"detail_count"` // 存下来的明细行数
	Truncated   bool       `json:"truncated"`    // 明细超过 DetailLimit 只存了前面的
}

// fillText 按编号补上当前的标题、说明和技术细节。
func (r *CheckResult) fillText() {
	if c := CheckByNo(r.No); c != nil {
		t := c.Technical
		r.Key, r.Title, r.Name, r.Description, r.RefType, r.Technical = c.Key, c.Title, c.Name, c.Description, c.RefType, &t
	}
}

type diffRow struct {
	checkNo int
	refType string
	refID   int64
	detail  string
}

// Run 一次对账（接口返回的样子）。
type Run struct {
	Id              int64         `json:"id"`
	Status          string        `json:"status"` // running / succeeded / failed
	TriggeredBy     int64         `json:"triggered_by"`
	TriggeredName   string        `json:"triggered_name"`
	StartedAt       string        `json:"started_at"`
	FinishedAt      string        `json:"finished_at"`
	DurationMs      int64         `json:"duration_ms"`
	TotalViolations int64         `json:"total_violations"`
	Error           string        `json:"error"`
	Checks          []CheckResult `json:"checks"`
}

// StartResult 发起对账的结果。
type StartResult struct {
	Run
	AlreadyRunning bool `json:"already_running"` // 已有一轮在跑：没有新发起，返回的是正在跑的那一轮
}

// Fail 业务失败。
type Fail struct{ Code int }

var errAlreadyRunning = errors.New("already running")

// Start 发起一次对账（异步）。已有一轮在跑（多副本也算）时不新开，返回那一轮。
func Start(ctx context.Context, operatorID int64, operatorName string) (*StartResult, *Fail) {
	// 进程中途退出留下的「运行中」：心跳停了或者超时的标成失败，免得占着
	sweepStale(ctx)

	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO reconcile_runs (status, triggered_by, triggered_name, started_at, created_at, updated_at)
		VALUES ('running', $1, $2, NOW(), NOW(), NOW())
		ON CONFLICT (status) WHERE status = 'running' DO NOTHING
		RETURNING id`, operatorID, operatorName).Scan(&id)
	if err == pgx.ErrNoRows {
		var cur int64
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM reconcile_runs WHERE status = 'running' ORDER BY id DESC LIMIT 1`).Scan(&cur); err != nil {
			return nil, &Fail{Code: code.ReconcileStartFailed}
		}
		r, f := Get(ctx, cur)
		if f != nil {
			return nil, f
		}
		return &StartResult{Run: *r, AlreadyRunning: true}, nil
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "reconcile: start: %v", err)
		return nil, &Fail{Code: code.ReconcileStartFailed}
	}

	go execute(id)

	r, f := Get(ctx, id)
	if f != nil {
		return nil, f
	}
	return &StartResult{Run: *r}, nil
}

// RunSync 同步跑一轮（测试和命令行用）：返回对账记录 ID。
func RunSync(ctx context.Context, operatorID int64, operatorName string) (int64, error) {
	sweepStale(ctx)
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO reconcile_runs (status, triggered_by, triggered_name, started_at, created_at, updated_at)
		VALUES ('running', $1, $2, NOW(), NOW(), NOW())
		ON CONFLICT (status) WHERE status = 'running' DO NOTHING
		RETURNING id`, operatorID, operatorName).Scan(&id)
	if err == pgx.ErrNoRows {
		return 0, errAlreadyRunning
	}
	if err != nil {
		return 0, err
	}
	execute(id)
	return id, nil
}

// execute 后台跑一轮，结果写回 reconcile_runs。不论成败都要把状态从 running 改掉。
func execute(id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	started := time.Now()
	// 心跳：跑着就每 15 秒刷一次 updated_at，进程退出后心跳一停，下次发起就能认出来
	hbDone := make(chan struct{})
	defer close(hbDone)
	go func() {
		t := time.NewTicker(heartbeatEvery)
		defer t.Stop()
		for {
			select {
			case <-hbDone:
				return
			case <-t.C:
				_, _ = globals.DB.Pool.Exec(context.Background(),
					`UPDATE reconcile_runs SET updated_at = NOW() WHERE id = $1 AND status = 'running'`, id)
			}
		}
	}()

	finish := func(status, errText string, total int64, summary string) {
		if _, uerr := globals.DB.Pool.Exec(context.Background(), `
			UPDATE reconcile_runs
			   SET status = $2, error = $3, total_violations = $4, summary = $5::jsonb,
			       finished_at = NOW(), duration_ms = $6, updated_at = NOW()
			 WHERE id = $1`, id, status, errText, total, summary, time.Since(started).Milliseconds()); uerr != nil {
			hlog.Errorf("[ALERT] reconcile: 对账 %d 写回结果失败: %v", id, uerr)
		}
	}
	// 后台协程 panic 不能拖垮整个进程：这一轮标成失败
	defer func() {
		if r := recover(); r != nil {
			hlog.Errorf("[ALERT] reconcile: 对账 %d 异常中断: %v", id, r)
			finish("failed", fmt.Sprintf("对账异常中断: %v", r), 0, "[]")
		}
	}()

	results, diffs, err := scan(ctx)
	if err != nil {
		hlog.Errorf("reconcile: 对账 %d 失败: %v", id, err)
		msg := err.Error()
		if len([]rune(msg)) > 900 {
			msg = string([]rune(msg)[:900])
		}
		finish("failed", msg, 0, "[]")
		return
	}
	if err := saveDiffs(id, diffs); err != nil {
		hlog.Errorf("reconcile: 对账 %d 写差异明细失败: %v", id, err)
		finish("failed", "写差异明细失败: "+err.Error(), 0, "[]")
		return
	}
	var total int64
	for _, r := range results {
		total += r.Violations
	}
	summary, _ := sonic.MarshalString(results)
	finish("succeeded", "", total, summary)
}

// scan 在一个只读快照里跑 5 项检查：违规行数用脚本原句，明细用同一个条件取前 DetailLimit 行。
func scan(ctx context.Context) ([]CheckResult, []diffRow, error) {
	tx, err := globals.DB.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck // 只读事务，回滚即结束
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '300s'`); err != nil {
		return nil, nil, err
	}
	results := make([]CheckResult, 0, len(Checks))
	var diffs []diffRow
	for _, c := range Checks {
		r := CheckResult{No: c.No, Key: c.Key, Name: c.Name, RefType: c.RefType}
		var name string
		if err := tx.QueryRow(ctx, c.CountSQL).Scan(&name, &r.Violations); err != nil {
			return nil, nil, wrap(c, err)
		}
		if r.Violations > 0 {
			rows, err := tx.Query(ctx, c.DetailSQL, DetailLimit)
			if err != nil {
				return nil, nil, wrap(c, err)
			}
			for rows.Next() {
				d := diffRow{checkNo: c.No, refType: c.RefType}
				if err := rows.Scan(&d.refID, &d.detail); err != nil {
					rows.Close()
					return nil, nil, wrap(c, err)
				}
				diffs = append(diffs, d)
				r.DetailCount++
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, nil, wrap(c, err)
			}
			r.Truncated = int64(r.DetailCount) < r.Violations
		}
		results = append(results, r)
	}
	return results, diffs, nil
}

func wrap(c Check, err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return errors.New("检查" + strconv.Itoa(c.No) + " 执行失败: " + pe.Message)
	}
	return errors.New("检查" + strconv.Itoa(c.No) + " 执行失败: " + err.Error())
}

func saveDiffs(runID int64, diffs []diffRow) error {
	if len(diffs) == 0 {
		return nil
	}
	rows := make([][]any, 0, len(diffs))
	for _, d := range diffs {
		rows = append(rows, []any{runID, d.checkNo, d.refType, d.refID, d.detail})
	}
	_, err := globals.DB.Pool.CopyFrom(context.Background(), pgx.Identifier{"reconcile_diffs"},
		[]string{"run_id", "check_no", "ref_type", "ref_id", "detail"}, pgx.CopyFromRows(rows))
	return err
}

// ==================== 查询 ====================

const runCols = `id, status, triggered_by, triggered_name, started_at, finished_at, duration_ms, total_violations, summary::text, error`

func scanRun(row pgx.Row) (*Run, error) {
	r := &Run{Checks: []CheckResult{}}
	var started time.Time
	var finished *time.Time
	var summary string
	if err := row.Scan(&r.Id, &r.Status, &r.TriggeredBy, &r.TriggeredName, &started, &finished,
		&r.DurationMs, &r.TotalViolations, &summary, &r.Error); err != nil {
		return nil, err
	}
	r.StartedAt = started.Local().Format("2006-01-02 15:04:05")
	if finished != nil {
		r.FinishedAt = finished.Local().Format("2006-01-02 15:04:05")
	}
	_ = sonic.UnmarshalString(summary, &r.Checks)
	if r.Checks == nil {
		r.Checks = []CheckResult{}
	}
	if r.Status == "running" && len(r.Checks) == 0 {
		// 还在跑：先把检查项列出来，前端可以画出 5 行占位
		for _, c := range Checks {
			r.Checks = append(r.Checks, CheckResult{No: c.No})
		}
	}
	for i := range r.Checks {
		r.Checks[i].fillText()
	}
	return r, nil
}

// Get 一次对账的详情（含每项检查的结果）。
func Get(ctx context.Context, id int64) (*Run, *Fail) {
	r, err := scanRun(globals.DB.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM reconcile_runs WHERE id = $1`, id))
	if err != nil {
		return nil, &Fail{Code: code.ReconcileRunNotFound}
	}
	return r, nil
}

// ListResp 历史记录。
type ListResp struct {
	List  []Run `json:"list"`
	Count int64 `json:"count"`
}

// List 历史记录（新的在前）。
func List(ctx context.Context, status string, page, limit int) (*ListResp, *Fail) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	resp := &ListResp{List: []Run{}}
	where, args := "", []any{}
	if status != "" {
		where, args = " WHERE status = $1", append(args, status)
	}
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM reconcile_runs`+where, args...).Scan(&resp.Count); err != nil {
		return resp, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+runCols+` FROM reconcile_runs`+where+
		` ORDER BY id DESC LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), args...)
	if err != nil {
		return resp, nil
	}
	defer rows.Close()
	for rows.Next() {
		if r, err := scanRun(rows); err == nil {
			resp.List = append(resp.List, *r)
		}
	}
	return resp, nil
}

// Diff 一行差异明细。
type Diff struct {
	Id      int64          `json:"id"`
	CheckNo int            `json:"check_no"`
	RefType string         `json:"ref_type"`
	RefId   int64          `json:"ref_id"`
	Detail  map[string]any `json:"detail"`
}

// DiffsResp 差异明细分页。
type DiffsResp struct {
	List      []Diff `json:"list"`
	Count     int64  `json:"count"`      // 存下来的明细行数
	Truncated bool   `json:"truncated"`  // 违规行数比存下来的多（每项最多存 DetailLimit 行）
	Violation int64  `json:"violations"` // 这一项的违规行数（与 make reconcile 一致）
}

// Diffs 某次对账某项检查的差异明细。
func Diffs(ctx context.Context, runID int64, checkNo, page, limit int) (*DiffsResp, *Fail) {
	run, f := Get(ctx, runID)
	if f != nil {
		return nil, f
	}
	if CheckByNo(checkNo) == nil {
		return nil, &Fail{Code: code.ReconcileCheckInvalid}
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	resp := &DiffsResp{List: []Diff{}}
	for _, c := range run.Checks {
		if c.No == checkNo {
			resp.Truncated, resp.Violation = c.Truncated, c.Violations
		}
	}
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM reconcile_diffs WHERE run_id = $1 AND check_no = $2`, runID, checkNo).Scan(&resp.Count); err != nil {
		return resp, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, check_no, ref_type, ref_id, detail::text FROM reconcile_diffs
		 WHERE run_id = $1 AND check_no = $2 ORDER BY id
		 LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), runID, checkNo)
	if err != nil {
		return resp, nil
	}
	defer rows.Close()
	for rows.Next() {
		var d Diff
		var raw string
		if rows.Scan(&d.Id, &d.CheckNo, &d.RefType, &d.RefId, &raw) != nil {
			continue
		}
		d.Detail = map[string]any{}
		_ = sonic.UnmarshalString(raw, &d.Detail)
		resp.List = append(resp.List, d)
	}
	return resp, nil
}
