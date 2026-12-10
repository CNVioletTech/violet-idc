package reconcile_service

// 对账的集成测试：真实 PostgreSQL（APP_DATABASE_URL），连不上库或表没迁移就跳过。
// 每项检查各造一条违规数据，跑一轮：违规行数比造之前多 1、差异明细里有造的那一行；
// 业务表一行都没被改（只读）。数据带随机后缀，结束时清理。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestReconcileRunFindsInjectedViolations(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	var one int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM reconcile_runs LIMIT 1`).Scan(&one); err != nil && !strings.Contains(err.Error(), "no rows") {
		t.Skipf("skip: 对账的表还没迁移: %v", err)
	}
	// 别的进程留下的「运行中」会挡住同步运行
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE reconcile_runs SET status = 'failed', error = 'test cleanup', updated_at = NOW() WHERE status = 'running'`); err != nil {
		t.Fatal(err)
	}

	baseline := runAndLoad(t, ctx)

	sfx := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)
	var clean []string
	defer func() {
		for i := len(clean) - 1; i >= 0; i-- {
			if _, err := globals.DB.Pool.Exec(ctx, clean[i]); err != nil {
				t.Errorf("清理失败 %s: %v", clean[i], err)
			}
		}
	}()
	q := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	userID := q(`INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, "rec_u_"+sfx)
	clean = append(clean, fmt.Sprintf(`DELETE FROM users WHERE id = %d`, userID))
	tenantID := q(`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, userID, "对账测试"+sfx)
	clean = append(clean, fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tenantID))
	acct := func(balance string) int64 {
		id := q(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount, total_recharged, total_consumed, credit_limit, priority, status)
			VALUES ($1, 'cash', 'CNY', '对账测试', $2::numeric, 0, 0, 0, 0, 1, 1) RETURNING id`, tenantID, balance)
		// 倒序执行：先删流水再删账户（流水有外键指向账户）
		clean = append(clean, fmt.Sprintf(`DELETE FROM asset_accounts WHERE id = %d`, id), fmt.Sprintf(`DELETE FROM asset_transactions WHERE account_id = %d`, id))
		return id
	}
	at := func(acc int64, typ, amount, before, after string, ts time.Time) int64 {
		return q(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, description, created_at)
			VALUES ($1, $2, $3::numeric, $4::numeric, $5::numeric, '对账测试', $6) RETURNING id`, acc, typ, amount, before, after, ts)
	}
	t0 := time.Now().Add(-time.Hour)
	// 检查1：链断裂（第二条的变动前余额 90 接不上上一条的 100）
	a1 := acct("80")
	at(a1, "credit", "100", "0", "100", t0)
	brk := at(a1, "debit", "10", "90", "80", t0.Add(time.Minute))
	// 检查2：账户余额 70 ≠ 最后一条流水的 50
	a2 := acct("70")
	at(a2, "credit", "50", "0", "50", t0)
	// 检查3：入账却让余额变少
	a3 := acct("50")
	dir := at(a3, "credit", "50", "100", "50", t0)
	// 检查4：成功的收款单没有交易流水
	pay := q(`INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, status, paid_at, created_at, updated_at)
		VALUES ($1, $2, 'pay', 12, 'alipay', 1, NOW(), NOW(), NOW()) RETURNING id`, "REC"+sfx, tenantID)
	clean = append(clean, fmt.Sprintf(`DELETE FROM payments WHERE id = %d`, pay))
	// 检查5：退款流水记成了正数
	tr := q(`INSERT INTO transaction_records (tenant_id, type, amount, description) VALUES ($1, 'refund', 5, '对账测试') RETURNING id`, tenantID)
	clean = append(clean, fmt.Sprintf(`DELETE FROM transaction_records WHERE tenant_id = %d`, tenantID))

	fp := fingerprint(t, ctx)
	got := runAndLoad(t, ctx)
	if fp2 := fingerprint(t, ctx); fp2 != fp {
		t.Fatalf("对账改了业务数据：\n前 %s\n后 %s", fp, fp2)
	}
	want := map[int]struct {
		ref int64
	}{1: {brk}, 2: {a2}, 3: {dir}, 4: {pay}, 5: {tr}}
	for _, c := range got.Checks {
		b := baselineOf(baseline, c.No)
		if c.Violations != b+1 {
			t.Errorf("检查%d：造之前 %d 条，造了 1 条，现在 %d 条", c.No, b, c.Violations)
		}
		d, f := Diffs(ctx, got.Id, c.No, 1, 200)
		if f != nil {
			t.Fatalf("检查%d 明细: %d", c.No, f.Code)
		}
		found := false
		for _, row := range d.List {
			if row.RefId == want[c.No].ref {
				found = true
			}
		}
		if !found && !c.Truncated {
			t.Errorf("检查%d 的差异明细里没有造的那一行 %d: %+v", c.No, want[c.No].ref, d.List)
		}
		if !c.Truncated && int64(c.DetailCount) != c.Violations {
			t.Errorf("检查%d：明细 %d 行 ≠ 违规 %d 行", c.No, c.DetailCount, c.Violations)
		}
	}
	if got.Status != "succeeded" || got.FinishedAt == "" {
		t.Fatalf("对账应已完成: %+v", got)
	}
}

func TestReconcileSingleRunning(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	var one int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM reconcile_runs LIMIT 1`).Scan(&one); err != nil && !strings.Contains(err.Error(), "no rows") {
		t.Skipf("skip: 对账的表还没迁移: %v", err)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE reconcile_runs SET status = 'failed', error = 'test cleanup', updated_at = NOW() WHERE status = 'running'`)
	// 有一轮在跑：再发起不新开，返回那一轮
	var running int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO reconcile_runs (status, triggered_name, started_at) VALUES ('running', 'test', NOW()) RETURNING id`).Scan(&running); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM reconcile_runs WHERE id = $1`, running) }()
	r, f := Start(ctx, 0, "test")
	if f != nil || !r.AlreadyRunning || r.Id != running {
		t.Fatalf("已有一轮在跑时应返回那一轮: %+v %+v", r, f)
	}
	if _, err := RunSync(ctx, 0, "test"); err != errAlreadyRunning {
		t.Fatalf("同步运行也应被挡住: %v", err)
	}
	// 心跳停了 1 分钟以上的「运行中」（进程重启、发版）：不用等，下次发起时马上标失败（复查建议 5）
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE reconcile_runs SET updated_at = NOW() - interval '2 minutes', started_at = NOW() - interval '2 minutes' WHERE id = $1`, running)
	rh, fh := Start(ctx, 0, "test")
	if fh != nil || rh.AlreadyRunning || rh.Id == running {
		t.Fatalf("心跳停了的那一轮应马上被标失败、开新的一轮: %+v %+v", rh, fh)
	}
	if st, _ := Get(ctx, running); st.Status != "failed" {
		t.Fatalf("心跳停了的那一轮应为失败: %+v", st)
	}
	for i := 0; i < 100; i++ {
		if g, _ := Get(ctx, rh.Id); g != nil && g.Status != "running" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM reconcile_diffs WHERE run_id = $1`, rh.Id)
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM reconcile_runs WHERE id = $1`, rh.Id)
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE reconcile_runs SET status = 'running', error = '', updated_at = NOW() WHERE id = $1`, running)

	// 卡了很久的「运行中」（心跳还在刷、但跑过了时限）：下次发起时同样标成失败
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE reconcile_runs SET started_at = NOW() - interval '2 hours' WHERE id = $1`, running)
	r2, f2 := Start(ctx, 0, "test")
	if f2 != nil || r2.AlreadyRunning || r2.Id == running {
		t.Fatalf("卡住的那一轮应被标失败并开新的一轮: %+v %+v", r2, f2)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM reconcile_diffs WHERE run_id = $1`, r2.Id)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM reconcile_runs WHERE id = $1`, r2.Id)
	}()
	if st, _ := Get(ctx, running); st.Status != "failed" || st.Error == "" {
		t.Fatalf("卡住的那一轮应为失败: %+v", st)
	}
	// 等后台那一轮跑完
	for i := 0; i < 100; i++ {
		if g, _ := Get(ctx, r2.Id); g != nil && g.Status != "running" {
			if g.Status != "succeeded" {
				t.Fatalf("后台对账失败: %+v", g)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("后台对账 10 秒还没跑完")
}

func runAndLoad(t *testing.T, ctx context.Context) *Run {
	t.Helper()
	id, err := RunSync(ctx, 0, "test")
	if err != nil {
		t.Fatalf("对账: %v", err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM reconcile_diffs WHERE run_id = $1`, id)
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM reconcile_runs WHERE id = $1`, id)
	})
	r, f := Get(ctx, id)
	if f != nil {
		t.Fatalf("读对账结果: %d", f.Code)
	}
	if r.Status != "succeeded" {
		t.Fatalf("对账失败: %s", r.Error)
	}
	if len(r.Checks) != 5 {
		t.Fatalf("应有 5 项检查结果: %+v", r.Checks)
	}
	return r
}

func baselineOf(r *Run, no int) int64 {
	for _, c := range r.Checks {
		if c.No == no {
			return c.Violations
		}
	}
	return 0
}

// fingerprint 四张业务表的行数与内容摘要（对账前后应完全一样）。
func fingerprint(t *testing.T, ctx context.Context) string {
	t.Helper()
	var out []string
	for _, tb := range []string{"asset_accounts", "asset_transactions", "payments", "transaction_records"} {
		var s string
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) || ':' || COALESCE(md5(string_agg(t::text, '|' ORDER BY t::text)), '') FROM `+tb+` t`).Scan(&s); err != nil {
			t.Fatalf("摘要 %s: %v", tb, err)
		}
		out = append(out, tb+"="+s)
	}
	return strings.Join(out, " ")
}
