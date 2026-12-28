package migration_service

// 取消和中断：停下以后状态要落到终态，写进去的能补齐、也能撤回。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// manyClients n 位各有 10 元余额的老客户，够慢，来得及取消。
func (fx *jobFx) manyClients(n int64) oldSite {
	s := oldSite{}
	for i := int64(1); i <= n; i++ {
		s.clients = append(s.clients, oldClient{id: i, username: fmt.Sprintf("%s_%d", fx.tag, i), email: fx.mail(fmt.Sprint("c", i)), credit: "10.00"})
	}
	return s
}

// imported 这批老客户现在落了几个、合计余额、登记过期初余额的有几个。
func (fx *jobFx) imported() (clients int, total string, booked int) {
	clients = fx.count(`SELECT COUNT(*) FROM tenants t JOIN users u ON u.id = t.user_id WHERE u.username LIKE $1 || '%'`, fx.tag)
	fx.one(&total, `SELECT COALESCE(SUM(a.balance), 0)::numeric(12,2)::text FROM asset_accounts a JOIN tenants t ON t.id = a.tenant_id JOIN users u ON u.id = t.user_id WHERE u.username LIKE $1 || '%'`, fx.tag)
	booked = fx.count(`SELECT COUNT(*) FROM migration_links WHERE source_system = 'mofang3' AND source_table = 'client_balance' AND source_id BETWEEN $1 AND $2`, fx.base, fx.base+100)
	return
}

// cancelHalfway 执行，写进去几个以后取消，返回停下后的任务。
func (fx *jobFx) cancelHalfway(s oldSite) *Job {
	fx.t.Helper()
	j, err := CreateJob(fx.ctx, fx.write(s), "mofang3", "取消测试", 1, DefaultOptions())
	if err != nil {
		fx.t.Fatal(err)
	}
	if err := Start(fx.ctx, j.ID, ModeRun, 1); err != nil {
		fx.t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		if _, _, n := fx.imported(); n >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !Cancel(fx.ctx, j.ID) {
		fx.t.Fatal("取消没有发出去")
	}
	j = fx.wait(j.ID)
	n, total, booked := fx.imported()
	if n < 3 || n >= len(s.clients) {
		fx.t.Fatalf("前提不成立：应当停在中间，写了 %d 个", n)
	}
	if booked != n || total != fmt.Sprintf("%d.00", n*10) {
		fx.t.Errorf("停下时每个客户都要完整：客户 %d，登记余额 %d，余额合计 %s", n, booked, total)
	}
	return j
}

func TestCancelThenFinish(t *testing.T) {
	fx := newJobFx(t)
	s := fx.manyClients(30)
	j := fx.cancelHalfway(s)
	if j.Status != "cancelled" || j.Error == "" || j.FinishedAt == "" {
		t.Fatalf("取消后应当是「已取消」，得到 %s %q", j.Status, j.Error)
	}
	if n, _ := j.Report["counts"].(map[string]any)["clients"].(map[string]any)["created"].(float64); n < 3 {
		t.Errorf("报告里要有已经写进去的数量：%v", j.Report["counts"])
	}
	if !j.Rollback.Allowed {
		t.Errorf("取消后应当能撤回：%+v", j.Rollback)
	}
	fx.start(j.ID, ModeRun)
	if n, total, _ := fx.imported(); n != 30 || total != "300.00" {
		t.Errorf("接着执行应当补齐且不重复入账：客户 %d，余额 %s", n, total)
	}
}

func TestCancelThenRollback(t *testing.T) {
	fx := newJobFx(t)
	j := fx.cancelHalfway(fx.manyClients(30))
	if _, err := Rollback(fx.ctx, j.ID, 1); err != nil {
		t.Fatal(err)
	}
	if n, _, booked := fx.imported(); n != 0 || booked != 0 {
		t.Errorf("撤回后还剩客户 %d、登记 %d", n, booked)
	}
}

func TestCancelDryRunAndProbe(t *testing.T) {
	fx := newJobFx(t)
	j, err := CreateJob(fx.ctx, fx.write(fx.site()), "mofang3", "取消测试", 1, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if Cancel(fx.ctx, j.ID) {
		t.Error("没有在执行的任务，取消应当返回 false")
	}
	for _, mode := range []Mode{ModeProbe, ModeDryRun} {
		if err := Start(fx.ctx, j.ID, mode, 1); err != nil {
			t.Fatal(err)
		}
		Cancel(fx.ctx, j.ID)
		if got := fx.wait(j.ID); got.Status != "cancelled" {
			t.Errorf("%s 取消后应当是「已取消」，得到 %s", mode, got.Status)
		}
	}
	// 什么都没写过：不用撤回，能直接执行
	if got, _ := JobDetail(fx.ctx, j.ID); got.Rollback.ReasonCode != RollbackReasonNothingWritten {
		t.Errorf("得到 %+v", got.Rollback)
	}
	fx.start(j.ID, ModeRun)
}

// 执行到一半服务重启：任务留在「执行中」，再打开页面时要自动收尾，之后能补齐也能撤回。
func TestInterruptedJobIsSettled(t *testing.T) {
	for _, next := range []string{"补齐", "撤回"} {
		t.Run(next, func(t *testing.T) {
			fx := newJobFx(t)
			j := fx.run(fx.site(), ModeRun)
			fx.interrupted(j.ID, "running", time.Hour)
			list, err := ListJobs(fx.ctx, 200)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range list {
				if v.ID == j.ID && (v.Status != "failed" || v.Error != msgJobInterrupted) {
					t.Errorf("中断的任务应当收尾成失败并写明原因，得到 %s %q", v.Status, v.Error)
				}
			}
			if next == "补齐" {
				fx.start(j.ID, ModeRun)
			} else if _, err := Rollback(fx.ctx, j.ID, 1); err != nil {
				t.Error(err)
			}
		})
	}
	t.Run("直接点取消也能收尾", func(t *testing.T) {
		fx := newJobFx(t)
		j := fx.run(fx.site(), ModeDryRun)
		fx.interrupted(j.ID, "dry_running", time.Hour)
		if Cancel(fx.ctx, j.ID) {
			t.Error("没有在跑，应当返回 false")
		}
		if got, _ := GetJob(fx.ctx, j.ID); got.Status != "failed" {
			t.Errorf("得到 %s", got.Status)
		}
	})
	t.Run("别的服务进程正在跑的不动", func(t *testing.T) {
		fx := newJobFx(t)
		j := fx.run(fx.site(), ModeDryRun)
		fx.interrupted(j.ID, "dry_running", jobStaleAfter/2)
		if got, _ := JobDetail(fx.ctx, j.ID); got.Status != "dry_running" || got.Rollback.ReasonCode != RollbackReasonBusy {
			t.Errorf("心跳还新的不该收尾，得到 %s %+v", got.Status, got.Rollback)
		}
	})
	t.Run("本进程正在跑的不动", func(t *testing.T) {
		fx := newJobFx(t)
		j := fx.run(fx.site(), ModeDryRun)
		h := &runHandle{func() {}}
		running.Store(j.ID, h)
		defer running.Delete(j.ID)
		fx.interrupted(j.ID, "dry_running", time.Hour)
		settleInterrupted(fx.ctx)
		if got, _ := GetJob(fx.ctx, j.ID); got.Status != "dry_running" {
			t.Errorf("得到 %s", got.Status)
		}
	})
}

// interrupted 把任务改成「执行中、最后一次心跳在 ago 以前」。updated_at 有触发器，改写时要绕开。
func (fx *jobFx) interrupted(id int64, status string, ago time.Duration) {
	fx.t.Helper()
	tx, err := globals.DB.Pool.Begin(fx.ctx)
	if err != nil {
		fx.t.Fatal(err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	if _, err := tx.Exec(fx.ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		fx.t.Skipf("skip: 这个库账号不能绕开触发器: %v", err)
	}
	if _, err := tx.Exec(fx.ctx, `UPDATE migration_jobs SET status = $2, updated_at = NOW() - $3::interval, finished_at = NULL WHERE id = $1`, id, status, ago); err != nil {
		fx.t.Fatal(err)
	}
	if err := tx.Commit(fx.ctx); err != nil {
		fx.t.Fatal(err)
	}
}
