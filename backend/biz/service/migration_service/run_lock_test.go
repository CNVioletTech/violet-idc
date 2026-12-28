package migration_service

// 同一来源同时只准一个任务在写；旧的一次执行收尾时不能盖掉后来的状态。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/interop/migrate"
)

// 同一份备份建两个任务、先后脚点执行：第二个当场拒绝，已有客户的期初余额只入一次；头一个跑完以后能再执行。
func TestSecondImportOfSameSourceRefused(t *testing.T) {
	fx := newJobFx(t)
	s := fx.manyClients(40)
	for _, c := range s.clients {
		fx.newLocalClient(c.username+"_here", c.email, "")
	}
	var ids []int64
	for range 2 {
		j, err := CreateJob(fx.ctx, fx.write(s), "mofang3", "双跑", 1, DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, j.ID)
	}
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM migration_jobs WHERE id = ANY($1)`, ids) })
	if err := Start(fx.ctx, ids[0], ModeRun, 1); err != nil {
		t.Fatal(err)
	}
	if err := Start(fx.ctx, ids[1], ModeRun, 1); err == nil || !strings.Contains(err.Error(), "正在导入") {
		t.Errorf("同来源已经有任务在导入，第二个应当拒绝，得到 %v", err)
	}
	if err := Start(fx.ctx, ids[1], ModeDryRun, 1); err != nil {
		t.Errorf("预演不写库，不该拦：%v", err)
	}
	for _, id := range ids {
		fx.wait(id)
	}
	if n, total, booked := fx.imported(); total != "400.00" || booked != 40 {
		t.Errorf("40 位客户各该入 10 元一次：客户 %d，余额合计 %s，登记 %d", n, total, booked)
	}
	fx.start(ids[1], ModeRun)
	if _, total, _ := fx.imported(); total != "400.00" {
		t.Errorf("再跑一个不该重复入账，余额合计 %s", total)
	}
}

// 命令行导入直接调 Run，任务上没有「导入中」状态：它在写的时候后台点执行要拒绝，反过来也一样。
func TestCommandLineImportSharesGate(t *testing.T) {
	fx := newJobFx(t)
	src, _ := migrate.NewSource(migrate.SystemMofang3)
	ds, err := migrate.LoadFile(fx.write(fx.site()), src)
	if err != nil {
		t.Fatal(err)
	}
	j, err := CreateJob(fx.ctx, fx.write(fx.site()), "mofang3", "后台", 1, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	var other int64
	fx.one(&other, `INSERT INTO migration_jobs (source_system, status) VALUES ('mofang3', 'running') RETURNING id`)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM migration_jobs WHERE id IN ($1, $2)`, other, j.ID)
	})
	opt := DefaultOptions()
	opt.OperatorID = 1

	if _, err := Run(fx.ctx, ds, opt); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("#%d 正在导入", other)) {
		t.Errorf("后台有任务在导入，命令行应当拒绝，得到 %v", err)
	}
	if fx.link("client", 1) != 0 {
		t.Error("拒绝以后什么都不该写")
	}
	opt.DryRun = true
	if _, err := Run(fx.ctx, ds, opt); err != nil {
		t.Errorf("预演不拦：%v", err)
	}
	fx.exec(`UPDATE migration_jobs SET status = 'failed' WHERE id = $1`, other)

	opt.DryRun = false
	tried := false
	opt.Progress = func(stage string, _, _ int) {
		if stage == "hosts" {
			tried = true
			if err := Start(fx.ctx, j.ID, ModeRun, 1); err == nil || !strings.Contains(err.Error(), "正在进行") {
				t.Errorf("命令行正在写，后台应当拒绝，得到 %v", err)
			}
		}
	}
	if _, err := Run(fx.ctx, ds, opt); err != nil || !tried {
		t.Fatalf("上一次被拒绝以后锁要放掉：%v（试过 %v）", err, tried)
	}
	if got, _ := GetJob(fx.ctx, j.ID); got.Status != "created" {
		t.Errorf("被拒绝的任务状态不该变，得到 %s", got.Status)
	}
	fx.start(j.ID, ModeRun) // 命令行写完，锁放掉，后台能执行
}

// 占来源要一直拿着一条连接，池里只有一条的话后面再也拿不到第二条，导入会一直卡住：开跑前就说清楚。
func TestImportRefusedWithSingleConnection(t *testing.T) {
	fx := newJobFx(t)
	src, _ := migrate.NewSource(migrate.SystemMofang3)
	ds, err := migrate.LoadFile(fx.write(fx.site()), src)
	if err != nil {
		t.Fatal(err)
	}
	opt := DefaultOptions()
	opt.OperatorID = 1
	testsupport.OneConn(t)
	if _, err := Run(fx.ctx, ds, opt); err == nil || !strings.Contains(err.Error(), "连接数") {
		t.Errorf("只有一条连接应当直接拒绝，得到 %v", err)
	}
	if fx.link("client", 1) != 0 {
		t.Error("拒绝以后什么都不该写")
	}
}

// 命令行正在写的时候，后台不能撤回同一来源的任务：撤回删掉的客户和商品，命令行那边正拿着编号往上挂东西。
func TestRollbackRefusedWhileCommandLineImports(t *testing.T) {
	fx := newJobFx(t)
	src, _ := migrate.NewSource(migrate.SystemMofang3)
	ds, err := migrate.LoadFile(fx.write(fx.site()), src)
	if err != nil {
		t.Fatal(err)
	}
	j, err := CreateJob(fx.ctx, fx.write(fx.site()), "mofang3", "后台", 1, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM migration_jobs WHERE id = $1`, j.ID) })
	fx.start(j.ID, ModeRun)

	opt := DefaultOptions()
	opt.OperatorID = 1
	tried := false
	opt.Progress = func(string, int, int) {
		if tried {
			return
		}
		tried = true
		if _, err := Rollback(fx.ctx, j.ID, 1); err == nil || !strings.Contains(err.Error(), "正在进行") {
			t.Errorf("命令行正在写，撤回应当拒绝，得到 %v", err)
		}
	}
	if _, err := Run(fx.ctx, ds, opt); err != nil || !tried {
		t.Fatalf("命令行导入：%v（试过 %v）", err, tried)
	}
	if fx.link("client", 1) == 0 {
		t.Error("被拒绝的撤回不该删东西")
	}
	if _, err := Rollback(fx.ctx, j.ID, 1); err != nil {
		t.Errorf("命令行写完，锁放掉，应当能撤回：%v", err)
	}
}

// 新建任务时来源可以留空、执行时再识别：还不知道是哪个来源的，按可能是同一个来源算。
func TestSourceGateMatchesUnknownSource(t *testing.T) {
	fx := newJobFx(t)
	for _, c := range []struct {
		running, mine string
		refused       bool
	}{
		{"mofang3", "mofang3", true},
		{"", "mofang3", true},
		{"mofang3", "", true},
		{"zjmf10", "mofang3", false},
	} {
		var other int64
		fx.one(&other, `INSERT INTO migration_jobs (source_system, status) VALUES ($1, 'running') RETURNING id`, c.running)
		tx, err := globals.DB.Pool.Begin(fx.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := gateSource(fx.ctx, tx, 0, c.mine); (err != nil) != c.refused {
			t.Errorf("「%s」在导入，「%s」点执行：应当拒绝=%v，得到 %v", c.running, c.mine, c.refused, err)
		}
		_ = tx.Rollback(fx.ctx)
		fx.exec(`DELETE FROM migration_jobs WHERE id = $1`, other)
	}
}

// 登记期初余额时发现别的任务刚登记过：整笔不入。
func TestBalanceNotBookedTwiceOnClash(t *testing.T) {
	fx := newJobFx(t)
	local := fx.newLocalClient(fx.tag+"mine", fx.mail("a"), "")
	src, _ := migrate.NewSource(migrate.SystemMofang3)
	s := fx.site()
	s.clients = s.clients[:1] // 只有一位客户：进度回调正好在写他之前来一次
	ds, err := migrate.LoadFile(fx.write(s), src)
	if err != nil {
		t.Fatal(err)
	}
	opt := DefaultOptions()
	opt.OperatorID = 1
	clashed := 0
	opt.Progress = func(stage string, _, _ int) {
		if stage == "clients" { // 另一个任务抢先登记了他的期初余额
			clashed++
			fx.exec(`INSERT INTO migration_links (job_id, source_system, source_table, source_id, target_table, target_id, kind) VALUES (1, 'mofang3', 'client_balance', $1, 'asset_accounts', $2, 'balance')`, fx.base+1, fx.account(local))
		}
	}
	rep, err := Run(fx.ctx, ds, opt)
	if err != nil {
		t.Fatal(err)
	}
	if clashed != 1 {
		t.Fatalf("前提不成立：回调来了 %d 次", clashed)
	}
	if got := fx.balance(local); got != "0.00" {
		t.Errorf("别的任务已经登记过，这次一分都不该入，得到 %s", got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM asset_transactions WHERE account_id = $1`, fx.account(local)); n != 0 {
		t.Errorf("不该留下流水，得到 %d 条", n)
	}
	noted := false
	for _, is := range rep.Issues {
		noted = noted || is.Entity == "balances" && is.SrcID == fx.base+1
	}
	if !noted || rep.BalanceCount != 0 {
		t.Errorf("要在报告里说明、不算进入账数：%+v 入账 %d", rep.Issues, rep.BalanceCount)
	}
}

// 旧的一次执行（在别的进程里取消后还没停稳）这时才收尾：任务已经撤回、或者已经是新的一次在跑，都不能盖掉。
func TestStaleRunDoesNotOverwriteStatus(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	t.Run("已经撤回", func(t *testing.T) {
		m := newMigratedSite(t)
		old, _ := GetJob(m.ctx, m.job.ID)
		if _, err := Rollback(m.ctx, m.job.ID, 1); err != nil {
			t.Fatal(err)
		}
		runJob(stopped, old, ModeRun, 1)
		if j, _ := GetJob(m.ctx, m.job.ID); j.Status != "rolled_back" || j.Report["rolled_back"] == nil {
			t.Errorf("应当还是已撤回，得到 %s", j.Status)
		}
	})
	t.Run("新的一次在跑", func(t *testing.T) {
		fx := newJobFx(t)
		j := fx.run(fx.site(), ModeDryRun)
		t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM migration_jobs WHERE id = $1`, j.ID) })
		fx.exec(`UPDATE migration_jobs SET status = 'dry_running', started_at = NOW() + interval '1 second' WHERE id = $1`, j.ID)
		old := *j
		runJob(stopped, &old, ModeDryRun, 1)
		if got, _ := GetJob(fx.ctx, j.ID); got.Status != "dry_running" {
			t.Errorf("新的一次还在跑，得到 %s", got.Status)
		}
	})
	t.Run("对照：还是这一次就照常收尾", func(t *testing.T) {
		fx := newJobFx(t)
		j := fx.run(fx.site(), ModeDryRun)
		t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM migration_jobs WHERE id = $1`, j.ID) })
		fx.exec(`UPDATE migration_jobs SET status = 'dry_running' WHERE id = $1`, j.ID)
		runJob(stopped, j, ModeDryRun, 1)
		if got, _ := GetJob(fx.ctx, j.ID); got.Status != "cancelled" {
			t.Errorf("应当落成已取消，得到 %s", got.Status)
		}
	})
}
