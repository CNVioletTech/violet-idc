package service_instance_service

// 新购一次买几期（#124 exec-17）：上游下单只买得到一期，开通成功后要补一次续费同步，补到本地到期日。
//
//   - 买 3 期：补 2 期，上游到期和本地对齐；只买 1 期：不落任务、不多买；
//   - 上游余额不够：告警、任务留着重试；补上余额以后只买剩下的，不重复买；
//   - 上游不按到期管、读不到到期的，不乱买；
//   - 补到一半机器终止了、本地到期日改早了、换了主人或上游机器的，停下不再买；
//   - 老机器不自动补买，只由每天一次的检查告警。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

const termFakeName = "lcftermfake"

// termFake 转售渠道的假实现：开通只买一个月，之后按月续。
type termFake struct{}

var term struct {
	sync.Mutex
	due        map[string]time.Time
	renewed    map[string]int // 上游收了几期续费的钱
	hideOnOpen bool           // 开通、查状态都不带到期时间
	noExpiry   bool           // 上游不按到期管
	noMoney    bool           // 上游余额不够
	dropReply  bool           // 付款生效了，回包丢了
	reads      int
	step       func(time.Time) time.Time // 上游一期多长
	onRenew    func(n int)               // 上游每收一期的钱以后调一下，n 是这台一共收了几期
}

func resetTerm() {
	term.Lock()
	defer term.Unlock()
	term.due, term.renewed = map[string]time.Time{}, map[string]int{}
	term.hideOnOpen, term.noExpiry, term.noMoney, term.dropReply, term.reads = false, false, false, false, 0
	term.step, term.onRenew = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }, nil
}

func (*termFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: termFakeName, Type: plugin.TypeProvisioner, Title: "测试按月转售渠道", Version: "0"}
}
func (f *termFake) WithConfig(map[string]string) plugin.Plugin { return f }
func (*termFake) expiry(ext string) *plugin.UpstreamExpiry {
	if term.hideOnOpen {
		return nil
	}
	if term.noExpiry {
		return &plugin.UpstreamExpiry{NoExpiry: true}
	}
	return plugin.NewUpstreamExpiry(term.due[ext])
}
func (f *termFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	term.Lock()
	defer term.Unlock()
	ext := "term-" + req.InstanceNo
	term.due[ext] = term.step(time.Now())
	return &plugin.ProvisionResult{ExternalID: ext, Status: "active", UpstreamExpiry: f.expiry(ext)}, nil
}
func (*termFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*termFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*termFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*termFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (f *termFake) QueryStatus(_ context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	term.Lock()
	defer term.Unlock()
	return &plugin.ResourceStatus{Status: "running", UpstreamExpiry: f.expiry(ref.ExternalID)}, nil
}
func (*termFake) RenewUntil(ctx context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	term.Lock()
	defer term.Unlock()
	term.reads++
	if term.noExpiry {
		return &plugin.RenewOutcome{NoExpiry: true}, nil
	}
	due := term.due[ref.ExternalID]
	target.Tolerance = plugin.RenewToleranceExact
	return plugin.RenewOneByOne(ctx, due, target, plugin.MonthsStep(due, 1),
		func() (time.Time, error) { return term.due[ref.ExternalID], nil },
		func() error {
			if term.noMoney {
				return errors.New("上游余额支付失败（检查上游余额）")
			}
			term.renewed[ref.ExternalID]++
			term.due[ref.ExternalID] = term.step(term.due[ref.ExternalID])
			if term.onRenew != nil {
				term.onRenew(term.renewed[ref.ExternalID])
			}
			if term.dropReply {
				term.dropReply = false
				return errors.New("网络超时")
			}
			return nil
		})
}

func init() { plugin.Register(&termFake{}) }

// buyPeriods 走真实的新购开通入口，一次买 n 个 cycle。
func (f *chanFixture) buyPeriods(productID int64, cycle string, n int) *entity.ServiceInstance {
	f.t.Helper()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("TERM%d", time.Now().UnixNano())}
	item := &entity.OrderItem{ProductId: productID, ProductName: "渠道测试", SpecsSnapshot: map[string]any{},
		Quantity: n, UnitPrice: "1.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text(cycle)}
	if err := provisionNew(f.ctx, repo.NewServiceInstanceRepo(), ord, item); err != nil {
		f.t.Fatalf("provisionNew: %v", err)
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT id FROM service_instances WHERE product_id = $1 ORDER BY id DESC LIMIT 1`, productID).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	f.cleanup = append(f.cleanup, func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM service_instance_upstream_expiry WHERE service_instance_id = $1`, id)
	})
	f.waitProvisioned(id)
	return loadInstanceAnyState(f.ctx, id)
}

// waitProvisioned 等开通任务成功、并且后面没有还在排队 / 执行的任务。
func (f *chanFixture) waitProvisioned(siID int64) {
	f.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var done, busy int
		_ = globals.DB.Pool.QueryRow(f.ctx, `
			SELECT COUNT(*) FILTER (WHERE verb = 'provision' AND status = 'succeeded'),
			       COUNT(*) FILTER (WHERE status IN ('queued', 'running'))
			  FROM provision_tasks WHERE service_instance_id = $1`, siID).Scan(&done, &busy)
		if done == 1 && busy == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.t.Fatalf("实例 %d 的任务 20 秒内没跑完", siID)
}

func (f *chanFixture) termTasks(siID int64) []entity.ProvisionTask {
	var out []entity.ProvisionTask
	list, _ := ListTasks(f.ctx, siID, 1, 50)
	for _, tk := range list {
		if tk.Verb == VerbRenew {
			out = append(out, tk)
		}
	}
	return out
}

func termState(ext string) (due time.Time, renewed int) {
	term.Lock()
	defer term.Unlock()
	return term.due[ext], term.renewed[ext]
}

func termSetup(t *testing.T) (*chanFixture, int64) {
	f := newLifecycleFixture(t)
	f.enablePlugin(termFakeName)
	resetTerm()
	return f, f.product(termFakeName, f.endpoint(termFakeName, true))
}

// 对照：只买 1 期，两边本来就同一天到期——不落续费同步任务、上游不多买、不告警。
func TestProvisionOnePeriodNoTopUp(t *testing.T) {
	f, pid := termSetup(t)
	before := moneyAlerts(t, alert.ScenarioProvisionFailed)
	si := f.buyPeriods(pid, "monthly", 1)
	ext := GetHost(f.ctx, si.Id).ExternalId
	if _, n := termState(ext); n != 0 {
		t.Fatalf("只买 1 期，上游不该再续：续了 %d 期", n)
	}
	if tks := f.termTasks(si.Id); len(tks) != 0 {
		t.Fatalf("只买 1 期不该落续费同步任务: %+v", tks)
	}
	if si.Status != repo.ServiceInstanceStatusActive || moneyAlerts(t, alert.ScenarioProvisionFailed) != before {
		t.Fatalf("单台正常开通应是运行中、不告警: status=%d", si.Status)
	}
}

func TestProvisionThreePeriodsTopsUpUpstream(t *testing.T) {
	f, pid := termSetup(t)
	si := f.buyPeriods(pid, "monthly", 3)
	ext := GetHost(f.ctx, si.Id).ExternalId
	due, n := termState(ext)
	tks := f.termTasks(si.Id)
	t.Logf("本地到期 %s；上游到期 %s，开通后补了 %d 期；续费同步任务 %d 条", time.Time(si.ExpiresAt).Format("2006-01-02"), due.Format("2006-01-02"), n, len(tks))
	if n != 2 || due.Before(time.Time(si.ExpiresAt).Add(-time.Hour)) {
		t.Fatalf("买了 3 期，上游应补 2 期、到期和本地对齐：补了 %d 期，上游到期 %s", n, due)
	}
	if len(tks) != 1 || tks[0].Status != entity.TaskStatusSucceeded || requestString(&tks[0], "trigger") != TriggerProvisionTerm {
		t.Fatalf("应有一条「新购补足期数」的续费同步任务、已完成: %+v", tks)
	}
	if renew, _ := anyToMap(tks[0].Result)["renew"].(map[string]any); renew == nil || anyToInt64(renew["periods"]) != 2 {
		t.Fatalf("任务结果应写着补了 2 期（站长在任务页看得到）: %v", tks[0].Result)
	}
	if TriggerLabels[TriggerProvisionTerm] == "" {
		t.Fatal("触发来源要有中文名")
	}
	// 后台记到的上游到期也跟着更新，不再标「上游先到期」
	if v := loadUpstreamExpiry(f.ctx, []int64{si.Id})[si.Id]; v.At == nil || v.First {
		t.Fatalf("补完以后不该再标上游先到期: %+v", v)
	}
	// 再跑几轮执行器：不会再买
	for i := 0; i < 3; i++ {
		RunProvisionTasks(f.ctx)
	}
	if _, again := termState(ext); again != 2 || len(f.termTasks(si.Id)) != 1 {
		t.Fatalf("不应重复买：上游共续 %d 期", again)
	}
}

// 本地年付、上游按月买：补 11 期。
func TestProvisionAnnualOnMonthlyUpstream(t *testing.T) {
	f, pid := termSetup(t)
	si := f.buyPeriods(pid, "annually", 1)
	due, n := termState(GetHost(f.ctx, si.Id).ExternalId)
	if n != 11 || due.Before(time.Time(si.ExpiresAt).Add(-time.Hour)) {
		t.Fatalf("本地年付、上游按月：应补 11 期，补了 %d 期，上游到期 %s", n, due.Format("2006-01-02"))
	}
}

// 上游余额不够：第一次失败就告警，任务留着重试；补上余额后只买差的。
func TestProvisionTopUpNoBalanceAlertsAndRetries(t *testing.T) {
	f, pid := termSetup(t)
	term.Lock()
	term.noMoney = true
	term.Unlock()
	before := moneyAlerts(t, alert.ScenarioProvisionFailed)
	si := f.buyPeriods(pid, "monthly", 3)
	ext := GetHost(f.ctx, si.Id).ExternalId
	if si.Status != repo.ServiceInstanceStatusActive {
		t.Fatalf("机器已经开出来了，补期数失败不影响开通: status=%d", si.Status)
	}
	tks := f.termTasks(si.Id)
	if len(tks) != 1 || tks[0].Status != entity.TaskStatusFailed || tks[0].Attempts != 1 {
		t.Fatalf("余额不够应留一条待重试的任务: %+v", tks)
	}
	if got := moneyAlerts(t, alert.ScenarioProvisionFailed) - before; got != 1 {
		t.Fatalf("余额不够应告警一次，得到 %v 次", got)
	}
	nextRunIn(t, &tks[0], taskBackoff(1), "补期数失败")
	// 站长给上游充了值；这一次付款生效了但回包丢了
	term.Lock()
	term.noMoney, term.dropReply = false, true
	term.Unlock()
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, tks[0].Id)
	f.runTaskNow(tks[0].Id)
	if tk := f.task(tks[0].Id); tk.Status != entity.TaskStatusFailed {
		t.Fatalf("回包丢了这一次应记失败: %s", tk.Status)
	}
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, tks[0].Id)
	f.runTaskNow(tks[0].Id)
	if _, n := termState(ext); n != 2 || f.task(tks[0].Id).Status != entity.TaskStatusSucceeded {
		t.Fatalf("重试先读再续，总共只该买 2 期：买了 %d 期，任务 %s", n, f.task(tks[0].Id).Status)
	}
}

// 只买 1 期、上游一期比本地短一两天（固定 30 天对大月）：差不到 3 天，不为它多买一个月。
func TestProvisionOnePeriodShorterUpstreamMonthNoTopUp(t *testing.T) {
	f, pid := termSetup(t)
	term.Lock()
	term.step = func(t time.Time) time.Time { return t.AddDate(0, 1, 0).Add(-70 * time.Hour) }
	term.Unlock()
	si := f.buyPeriods(pid, "monthly", 1)
	if _, n := termState(GetHost(f.ctx, si.Id).ExternalId); n != 0 || len(f.termTasks(si.Id)) != 0 {
		t.Fatalf("只差 3 天以内，不该多买：补了 %d 期，任务 %d 条", n, len(f.termTasks(si.Id)))
	}
	// 对照：差了 4 天就是真的不够，要补
	term.Lock()
	term.step = func(t time.Time) time.Time { return t.AddDate(0, 1, -4) }
	term.Unlock()
	b := f.buyPeriods(pid, "monthly", 1)
	if _, n := termState(GetHost(f.ctx, b.Id).ExternalId); n != 1 {
		t.Fatalf("差了 4 天应补 1 期，补了 %d 期", n)
	}
}

// 补期数失败、还在等重试时，开通的收尾又做了一遍（进程死在半路）：不再落第二条，也不会多买。
func TestProvisionTopUpTaskEnqueuedOnce(t *testing.T) {
	f, pid := termSetup(t)
	noMoney(true)
	si := f.buyPeriods(pid, "monthly", 3)
	for i := 0; i < 3; i++ {
		if id := enqueueUpstreamTerm(f.ctx, si.Id, 0); id != 0 {
			t.Errorf("重做收尾又落了一条 #%d", id)
		}
	}
	noMoney(false)
	tks := f.termTasks(si.Id)
	for _, tk := range tks {
		f.runDue(tk.Id)
	}
	if _, n := termState(GetHost(f.ctx, si.Id).ExternalId); len(tks) != 1 || n != 2 {
		t.Fatalf("应只有 1 条任务、一共补 2 期：%d 条，%d 期", len(tks), n)
	}
}

// runDue 让一条等重试的任务马上到点，跑完这一次。
func (f *chanFixture) runDue(id int64) *entity.ProvisionTask {
	f.t.Helper()
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	return f.task(id)
}

// secondTenant 另一个客户（过户的新主人）。
func (f *chanFixture) secondTenant() int64 {
	f.t.Helper()
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, fmt.Sprintf("lcf-u2-%d", time.Now().UnixNano()))
	id := f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcf2') RETURNING id`, uid)
	f.cleanup = append([]func(){func() {
		f.exec(`DELETE FROM tenants WHERE id = $1`, id)
		f.exec(`DELETE FROM users WHERE id = $1`, uid)
	}}, f.cleanup...) // 实例删了以后才删得掉
	return id
}

// 本地年付、上游按月买，补到第 3 期时本地变了：每续一期之前重看一眼，不该再买的停下，任务里写明停在第几期、为什么。
func TestProvisionTopUpStopsMidway(t *testing.T) {
	f, pid := termSetup(t)
	other := f.secondTenant()
	for _, c := range []struct {
		name, sql string
		args      []any
		bought    int    // 这一次一共买了几期
		status    string // 任务
		why       string // 停下的原因里要有的字；空 = 不该停
		retried   int    // 站长看过以后点重试，一共买到几期
	}{
		{name: "正常的照样补满", bought: 11, status: entity.TaskStatusSucceeded},
		{name: "暂停着的照样补满", sql: `UPDATE service_instances SET status = 2, suspended_at = NOW() WHERE id = $1`, bought: 11, status: entity.TaskStatusSucceeded},
		{name: "客户又续了费", sql: `UPDATE service_instances SET expires_at = expires_at + INTERVAL '1 month' WHERE id = $1`, bought: 11, status: entity.TaskStatusSucceeded},
		{name: "终止了", sql: `UPDATE service_instances SET status = 4 WHERE id = $1`, bought: 3, status: entity.TaskStatusCancelled, why: "终止"},
		{name: "到期日改早了、上游已经够", sql: `UPDATE service_instances SET expires_at = purchased_at + INTERVAL '3 months' WHERE id = $1`, bought: 3, status: entity.TaskStatusSucceeded, why: "到期"},
		{name: "到期日改早了、上游还不够", sql: `UPDATE service_instances SET expires_at = purchased_at + INTERVAL '8 months' WHERE id = $1`, bought: 3, status: entity.TaskStatusFailed, why: "到期", retried: 7},
		{name: "过户了", sql: `UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, args: []any{other}, bought: 3, status: entity.TaskStatusFailed, why: "客户", retried: 11},
		{name: "换了上游机器", sql: `UPDATE service_instance_hosts SET external_id = external_id || '-new' WHERE service_instance_id = $1`, bought: 3, status: entity.TaskStatusFailed, why: "渠道"},
	} {
		t.Run(c.name, func(t *testing.T) {
			resetTerm()
			noMoney(true)
			si := f.buyPeriods(pid, "annually", 1)
			ext := GetHost(f.ctx, si.Id).ExternalId
			id := f.termTasks(si.Id)[0].Id
			before := moneyAlerts(t, alert.ScenarioProvisionFailed)
			term.Lock()
			term.noMoney = false
			term.onRenew = func(n int) {
				if n == 3 && c.sql != "" {
					f.exec(c.sql, append([]any{si.Id}, c.args...)...)
				}
			}
			term.Unlock()
			tk := f.runDue(id)
			due, n := termState(ext)
			renew, _ := anyToMap(tk.Result)["renew"].(map[string]any)
			t.Logf("上游一共收了 %d 期，到期 %s；任务 %s %d/%d %q，结果 %v", n, due.Format("2006-01-02"), tk.Status, tk.Attempts, tk.MaxAttempts, tk.LastError, renew)
			if n != c.bought || tk.Status != c.status {
				t.Fatalf("应买 %d 期、任务 %s：买了 %d 期，任务 %s", c.bought, c.status, n, tk.Status)
			}
			if anyToInt64(renew["periods"]) != int64(c.bought) {
				t.Errorf("任务结果应写着续了 %d 期：%v", c.bought, renew)
			}
			why, _ := renew["stop_reason"].(string)
			if c.why == "" {
				if why != "" || renew["stopped_at"] != nil {
					t.Errorf("没有停下，不该写停下的原因：%v", renew)
				}
			} else if !strings.Contains(why, c.why) || anyToInt64(renew["stopped_at"]) != 4 {
				t.Errorf("应写明续到第 4 期时停下、原因带「%s」：%v", c.why, renew)
			}
			// 上游还差期数、要人看的才告警；停得对的不打扰人
			want := 0.0
			if c.status == entity.TaskStatusFailed {
				want = 1
				if tk.Attempts < tk.MaxAttempts || !strings.Contains(tk.LastError, "第 4 期") {
					t.Errorf("应直接转待人工、不自动接着买，写明停在第 4 期：%d/%d %q", tk.Attempts, tk.MaxAttempts, tk.LastError)
				}
			}
			if got := moneyAlerts(t, alert.ScenarioProvisionFailed) - before; got != want {
				t.Errorf("应告警 %v 次，得到 %v 次", want, got)
			}
			if at := loadUpstreamExpiry(f.ctx, []int64{si.Id})[si.Id].At; at == nil || at.Sub(due).Abs() > time.Second {
				t.Errorf("后台记的上游到期应是已经续到的 %s：%v", due, at)
			}
			if c.retried > 0 {
				f.retry(id)
				if _, n := termState(ext); n != c.retried || f.task(id).Status != entity.TaskStatusSucceeded {
					t.Errorf("站长点重试后应按现在的到期日补到 %d 期：%d 期，任务 %s", c.retried, n, f.task(id).Status)
				}
			}
		})
	}
}

// 客户一次续好几期，当场同步到一半时也一样：终止了就停、占位任务作废；过户了停下转待人工。
func TestInlineRenewStopsMidway(t *testing.T) {
	f, pid := termSetup(t)
	other := f.secondTenant()
	for _, c := range []struct {
		name, sql string
		args      []any
		bought    int
		status    string
	}{
		{"正常续满", "", nil, 6, entity.TaskStatusSucceeded},
		{"终止了", `UPDATE service_instances SET status = 4 WHERE id = $1`, nil, 2, entity.TaskStatusCancelled},
		{"过户了", `UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, []any{other}, 2, entity.TaskStatusFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			resetTerm()
			si := f.buyPeriods(pid, "monthly", 1)
			prev := time.Time(si.ExpiresAt)
			f.exec(`UPDATE service_instances SET expires_at = expires_at + INTERVAL '6 months' WHERE id = $1`, si.Id)
			before := moneyAlerts(t, alert.ScenarioProvisionFailed)
			term.Lock()
			term.onRenew = func(n int) {
				if n == 2 && c.sql != "" {
					f.exec(c.sql, append([]any{si.Id}, c.args...)...)
				}
			}
			term.Unlock()
			out := SyncRemoteByID(f.ctx, si.Id, SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, BillingCycle: "monthly", Periods: 6, PrevExpires: prev})
			_, n := termState(GetHost(f.ctx, si.Id).ExternalId)
			tks := f.termTasks(si.Id)
			if len(tks) != 1 {
				t.Fatalf("应只有占位那一条任务：%+v", tks)
			}
			tk := tks[0]
			renew, _ := anyToMap(tk.Result)["renew"].(map[string]any)
			t.Logf("上游收了 %d 期；任务 %s %q，结果 %v；返回 %+v", n, tk.Status, tk.LastError, renew, out)
			if n != c.bought || tk.Status != c.status || anyToInt64(renew["periods"]) != int64(c.bought) {
				t.Fatalf("应续 %d 期、任务 %s、结果写着期数", c.bought, c.status)
			}
			manual := c.status == entity.TaskStatusFailed
			if out.Done == manual || manual && tk.Attempts < tk.MaxAttempts {
				t.Errorf("只有还差期数的要人处理：%+v %d/%d", out, tk.Attempts, tk.MaxAttempts)
			}
			if got := moneyAlerts(t, alert.ScenarioProvisionFailed) - before; (got > 0) != manual {
				t.Errorf("告警 %v 次", got)
			}
		})
	}
}

// 补期任务还在等重试时本地就变了：终止的不再买；到期日改早的按新的算；暂停着的照样补。
func TestProvisionTopUpRetryFollowsInstance(t *testing.T) {
	f, pid := termSetup(t)
	for _, c := range []struct {
		name, sql string
		want      int
	}{
		{"终止了", `UPDATE service_instances SET status = 4 WHERE id = $1`, 0},
		{"部分退款，到期日改回一个月内", `UPDATE service_instances SET expires_at = purchased_at + INTERVAL '20 days' WHERE id = $1`, 0},
		{"暂停中", `UPDATE service_instances SET status = 2, suspended_at = NOW() WHERE id = $1`, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			noMoney(true)
			si := f.buyPeriods(pid, "monthly", 3)
			f.exec(c.sql, si.Id)
			noMoney(false)
			tk := f.runDue(f.termTasks(si.Id)[0].Id)
			if _, n := termState(GetHost(f.ctx, si.Id).ExternalId); n != c.want {
				t.Fatalf("应补 %d 期，补了 %d 期；任务 %s %q", c.want, n, tk.Status, tk.LastError)
			}
		})
	}
}

// 上游不按到期管、或者读不到到期：只买 1 期的不落任务、不告警；读不到但买了 3 期的照样去补。
func TestProvisionTopUpUnknownExpiry(t *testing.T) {
	f, pid := termSetup(t)
	before := moneyAlerts(t, alert.ScenarioProvisionFailed)
	term.Lock()
	term.noExpiry = true
	term.Unlock()
	a := f.buyPeriods(pid, "monthly", 3)
	if tks := f.termTasks(a.Id); len(tks) != 0 {
		t.Fatalf("上游不按到期管，不用补: %+v", tks)
	}
	term.Lock()
	term.noExpiry, term.hideOnOpen = false, true
	term.Unlock()
	b := f.buyPeriods(pid, "monthly", 1)
	if tks := f.termTasks(b.Id); len(tks) != 0 {
		t.Fatalf("只买 1 期、读不到上游到期的，不落任务: %+v", tks)
	}
	c := f.buyPeriods(pid, "monthly", 3)
	if _, n := termState(GetHost(f.ctx, c.Id).ExternalId); n != 2 {
		t.Fatalf("买了 3 期、开通时没带上游到期的，也要补：补了 %d 期", n)
	}
	if got := moneyAlerts(t, alert.ScenarioProvisionFailed) - before; got != 0 {
		t.Fatalf("都是正常情况，不该告警: %v", got)
	}
}

// 老机器（升级前就开好的）不自动补买；每天的检查只告警，列出 7 天内上游先到期的。
func TestUpstreamExpiringSoonAlertsOnly(t *testing.T) {
	f, pid := termSetup(t)
	mk := func(upstream, local time.Duration) (int64, string) {
		si := f.buyPeriods(pid, "monthly", 1)
		ext := GetHost(f.ctx, si.Id).ExternalId
		now := time.Now()
		term.Lock()
		term.due[ext] = now.Add(upstream)
		term.Unlock()
		f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, now.Add(local))
		RecordUpstreamExpiry(f.ctx, si.Id, &plugin.UpstreamExpiry{At: now.Add(upstream)}, entity.UpstreamExpiryFromPull)
		return si.Id, ext
	}
	day := 24 * time.Hour
	soon, soonExt := mk(3*day, 60*day)
	gone, _ := mk(-2*day, 58*day)
	far, _ := mk(20*day, 60*day)              // 还早，先不提醒
	close, _ := mk(3*day, 3*day+10*time.Hour) // 只差几个小时：两边算法、时区不同的常态
	ok, _ := mk(5*day, 3*day)                 // 上游更晚
	ended, _ := mk(3*day, 60*day)
	f.exec(`UPDATE service_instances SET status = 4 WHERE id = $1`, ended)

	before := moneyAlerts(t, alert.ScenarioUpstreamExpiresFirst)
	hit := map[int64]bool{}
	for _, it := range CheckUpstreamExpiringSoon(f.ctx) {
		hit[it.InstanceID] = true
	}
	if !hit[soon] || !hit[gone] {
		t.Fatalf("7 天内上游先到期、上游已经到期的都要报: %v", hit)
	}
	if hit[far] || hit[close] || hit[ok] || hit[ended] {
		t.Fatalf("还早的、只差几小时的、上游更晚的、已终止的不该报: %v", hit)
	}
	if got := moneyAlerts(t, alert.ScenarioUpstreamExpiresFirst) - before; got != 1 {
		t.Fatalf("合成一条告警，得到 %v 条", got)
	}
	for i := 0; i < 2; i++ {
		RunProvisionTasks(f.ctx)
	}
	if _, n := termState(soonExt); n != 0 || len(f.termTasks(soon)) != 0 {
		t.Fatalf("老机器不能自动补买：续了 %d 期", n)
	}
}

// 主机同步：一直失败的机器不能占住名额，其余机器要轮得到（上游到期日靠它刷新）。
func TestAutoSyncHostsFailedOnesDoNotStarveOthers(t *testing.T) {
	f, pid := termSetup(t)
	good := f.buyPeriods(pid, "monthly", 1)
	bad := []int64{f.buyPeriods(pid, "monthly", 1).Id, f.buyPeriods(pid, "monthly", 1).Id, f.buyPeriods(pid, "monthly", 1).Id}
	// 坏的三台：接入点没了，每次都失败；而且比好的那台更久没同步
	f.exec(`UPDATE service_instance_hosts SET endpoint_id = 999999999 WHERE service_instance_id = ANY($1)`, bad)
	f.exec(`UPDATE service_instance_hosts SET last_synced_at = NOW() - INTERVAL '900 days', updated_at = NOW() - INTERVAL '900 days' WHERE service_instance_id = ANY($1)`, bad)
	f.exec(`UPDATE service_instance_hosts SET last_synced_at = NOW() - INTERVAL '800 days', updated_at = NOW() - INTERVAL '800 days' WHERE service_instance_id = $1`, good.Id)
	var stale int
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM service_instance_hosts h JOIN service_instances s ON s.id = h.service_instance_id
		WHERE s.deleted_at IS NULL AND h.last_synced_at IS NULL AND h.provision_status = 'active'`).Scan(&stale)
	synced := func() bool {
		var ok bool
		_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT last_synced_at > NOW() - INTERVAL '1 hour' FROM service_instance_hosts WHERE service_instance_id = $1`, good.Id).Scan(&ok)
		return ok
	}
	rounds := 0
	for ; rounds < 4+stale && !synced(); rounds++ {
		AutoSyncHosts(f.ctx, 30*time.Minute, 2)
	}
	if !synced() {
		t.Fatalf("跑了 %d 轮、每轮 2 台，好的那台一直没轮到", rounds)
	}
	// 失败的照样不算同步过：后台看得到它多久没同步上了
	var last time.Time
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT last_synced_at FROM service_instance_hosts WHERE service_instance_id = $1`, bad[0]).Scan(&last)
	if time.Since(last) < 24*time.Hour {
		t.Fatal("同步失败的不能把同步时间记成现在")
	}
}
