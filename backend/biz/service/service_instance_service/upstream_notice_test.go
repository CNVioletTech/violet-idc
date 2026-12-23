package service_instance_service

// 上游要站长处理的事发运营提醒，不只写日志（#124 exec-17、exec-19）：上游先到期、新购补足上游期数转待人工。
// 同一台机器同一件事处理好之前只提醒一次，同一轮的合成一条；正常的机器不提醒。过户改归属那一种在 biz/handler/vmops 测。
// 需要真实 PostgreSQL。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const (
	evExpiresFirst = "upstream.expires_first"
	evTermFailed   = "upstream.term_failed"
	evMoveFailed   = "upstream.transfer_failed"
)

type opsNotice struct{ subject, content string }

// opsNotices 通知记录里提到这台机器的运营提醒（发给管理员的，tenant_id = 0；一条提醒可能有几个渠道，按正文合并）。
// 提醒是后台发的：等到至少 want 条再多看一会儿，免得漏掉多发的。
func (f *chanFixture) opsNotices(event string, siID int64, want int) []opsNotice {
	f.t.Helper()
	read := func() (out []opsNotice) {
		rows, err := globals.DB.Pool.Query(f.ctx, `
			SELECT subject, content FROM notification_logs
			 WHERE event = $1 AND tenant_id = 0 AND content LIKE '%' || $2 || '%'
			 GROUP BY subject, content, date_trunc('second', created_at) ORDER BY MIN(id)`, event, fmt.Sprintf("实例 %d「", siID))
		if err != nil {
			f.t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var n opsNotice
			if err := rows.Scan(&n.subject, &n.content); err != nil {
				f.t.Fatal(err)
			}
			out = append(out, n)
		}
		return out
	}
	for deadline := time.Now().Add(3 * time.Second); want > 0 && len(read()) < want && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	return read()
}

func (f *chanFixture) wantNotices(what, event string, siID int64, want int) []opsNotice {
	f.t.Helper()
	got := f.opsNotices(event, siID, want)
	if len(got) != want {
		f.t.Fatalf("%s：实例 %d 的运营提醒应有 %d 条，得到 %d 条：%+v", what, siID, want, len(got), got)
	}
	return got
}

// noticeSetup 清掉提醒记录；别的测试留下的「刚提醒过」不影响这里。
func noticeSetup(t *testing.T) (*chanFixture, int64) {
	f, pid := termSetup(t)
	f.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('ops_noticed_at', NOW() - INTERVAL '2 hours') WHERE result ? 'ops_noticed_at'`)
	f.cleanup = append(f.cleanup, func() {
		f.exec(`DELETE FROM notification_logs WHERE event IN ($1, $2)`, evExpiresFirst, evTermFailed)
	})
	return f, pid
}

// setExpiry 把一台机器改成「上游 up 后到期、本地 local 后到期」。
func (f *chanFixture) setExpiry(siID int64, up, local time.Duration) {
	f.t.Helper()
	now := time.Now()
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, siID, now.Add(local))
	RecordUpstreamExpiry(f.ctx, siID, &plugin.UpstreamExpiry{At: now.Add(up)}, entity.UpstreamExpiryFromPull)
}

func TestUpstreamExpiresFirstNoticesOpsOnce(t *testing.T) {
	f, pid := noticeSetup(t)
	const day = 24 * time.Hour
	mk := func(up, local time.Duration) int64 {
		id := f.buyPeriods(pid, "monthly", 1).Id
		f.setExpiry(id, up, local)
		return id
	}
	a, b := mk(3*day, 60*day), mk(-2*day, 58*day)
	far, same, later := mk(20*day, 60*day), mk(3*day, 3*day+10*time.Hour), mk(5*day, 3*day)

	CheckUpstreamExpiringSoon(f.ctx)
	got := f.wantNotices("第一次查到", evExpiresFirst, a, 1)[0]
	t.Logf("标题：%s\n正文：\n%s", got.subject, got.content)
	if !strings.Contains(got.content, fmt.Sprintf("实例 %d「", b)) {
		t.Errorf("同一轮查到的应合成一条：%s", got.content)
	}
	if strings.Contains(got.subject+got.content, "{") {
		t.Errorf("还有没替换的变量：%+v", got)
	}
	// 对照：还早的、两边只差几小时的、上游更晚的，都不提醒
	for _, id := range []int64{far, same, later} {
		f.wantNotices("正常的机器", evExpiresFirst, id, 0)
	}

	// 第二天、第三天还没处理：不再提醒
	CheckUpstreamExpiringSoon(f.ctx)
	CheckUpstreamExpiringSoon(f.ctx)
	f.wantNotices("没处理，第二天", evExpiresFirst, a, 1)

	// 又多一台：只说新的这台，老的带一句还有几台
	c := mk(day, 60*day)
	CheckUpstreamExpiringSoon(f.ctx)
	n := f.wantNotices("新增一台", evExpiresFirst, c, 1)[0]
	if strings.Contains(n.content, fmt.Sprintf("实例 %d「", a)) || !strings.Contains(n.content, "还没处理好") {
		t.Errorf("新的提醒只列新的，并说明还有老的没处理好：%s", n.content)
	}

	// 站长到上游续了一期（够 7 天以上）：记号清掉；下一期快到又没续上，要重新提醒
	f.setExpiry(a, 30*day, 60*day)
	CheckUpstreamExpiringSoon(f.ctx)
	f.wantNotices("续上了", evExpiresFirst, a, 1)
	f.setExpiry(a, 5*day, 60*day)
	CheckUpstreamExpiringSoon(f.ctx)
	f.wantNotices("续过一期又快到了", evExpiresFirst, a, 2)
}

// 约了降配又提前续过费的机器，上游先只盖过眼前、等降配做完才续满（held_renew.go），比本地早是正常的，不报；
// 盖不到该盖的那天、降配都做完了还没续满的，是真漏了续，照报。
func TestUpstreamExpiringSoonHeldRenew(t *testing.T) {
	f, pid := noticeSetup(t)
	const day = 24 * time.Hour
	now := time.Now()
	// at 降配生效的那天；0 = 降配已经在本地生效。changing 上游的变配还没做完。
	mk := func(up, local, from, at time.Duration, changing bool) int64 {
		id := f.buyPeriods(pid, "monthly", 1).Id
		f.setExpiry(id, up, local)
		f.exec(`UPDATE service_instances SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('pending_defer', jsonb_build_object('owed_from', $2::timestamptz)) WHERE id = $1`, id, now.Add(from))
		if at != 0 {
			f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{pending_defer}', extra->'pending_defer' || jsonb_build_object('at', $2::timestamptz, 'since', 's1'))
				|| '{"pending_specs":{"cpu":1},"pending_since":"s1"}' WHERE id = $1`, id, now.Add(at))
		}
		if changing {
			f.exec(`INSERT INTO provision_tasks (service_instance_id, verb, status, next_run_at) VALUES ($1, $2, 'queued', NOW() + interval '1 hour')`, id, VerbChangePlan)
		}
		return id
	}
	for _, c := range []struct {
		name string
		id   int64
		want bool
	}{
		{"等降配生效，上游盖过了生效那天", mk(5*day, 35*day, 3*day, 3*day, false), false},
		{"等降配生效，先续的那一期没续成，上游盖不到生效那天", mk(2*day, 65*day, 5*day, 5*day, false), true},
		{"上游的变配还没做完，上游还有两天", mk(2*day, 30*day, -day, 0, true), false},
		{"变配卡住，上游只剩几小时", mk(8*time.Hour, 30*day, -day, 0, true), true},
		{"变配卡住，上游已经到期", mk(-2*day, 30*day, -3*day, 0, true), true},
		{"降配都做完了还没续满", mk(3*day, 30*day, -day, 0, false), true},
	} {
		hit := false
		for _, it := range CheckUpstreamExpiringSoon(f.ctx) {
			hit = hit || it.InstanceID == c.id
		}
		if hit != c.want {
			t.Errorf("%s：报=%v，应为 %v", c.name, hit, c.want)
		}
	}
}

// failTerm 买 3 期、上游没钱，一直失败到转待人工，返回实例和任务。
func (f *chanFixture) failTerm(pid int64) (siID, taskID int64) {
	f.t.Helper()
	si := f.buyPeriods(pid, "monthly", 3)
	tks := f.termTasks(si.Id)
	if len(tks) != 1 {
		f.t.Fatalf("应有一条补足期数的任务：%+v", tks)
	}
	f.exhaust(tks[0].Id)
	return si.Id, tks[0].Id
}

// exhaust 一直推到次数用完。开通收尾时「马上执行」的那次可能来得晚、先抢到了：等它跑完再推。
func (f *chanFixture) exhaust(taskID int64) {
	f.t.Helper()
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); {
		tk := f.task(taskID)
		if tk.Status == entity.TaskStatusFailed && tk.Attempts >= tk.MaxAttempts {
			return
		}
		f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1 AND status = 'failed'`, taskID)
		if c := claimTask(f.ctx, taskID); c != nil {
			executeTask(f.ctx, c)
			continue
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.t.Fatalf("任务 %d 一直没用完次数", taskID)
}

func noMoney(v bool) {
	term.Lock()
	term.noMoney = v
	term.Unlock()
}

func TestUpstreamTermFailedNoticesOpsOnce(t *testing.T) {
	f, pid := noticeSetup(t)
	good := f.buyPeriods(pid, "monthly", 3).Id // 对照：正常补上的
	noMoney(true)
	si := f.buyPeriods(pid, "monthly", 3)
	task := f.termTasks(si.Id)[0].Id

	// 还会自动重试的先不打扰
	RequeueAndNoticeTasks(f.ctx)
	f.wantNotices("第一次失败，还在自动重试", evTermFailed, si.Id, 0)

	f.exhaust(task)
	other, _ := f.failTerm(pid)
	closed, closedTask := f.failTerm(pid)
	f.exec(`INSERT INTO provision_task_reviews (task_id, closed_at, closed_by) VALUES ($1, NOW(), 1)`, closedTask)
	f.cleanup = append(f.cleanup, func() { f.exec(`DELETE FROM provision_task_reviews WHERE task_id = $1`, closedTask) })
	for i := 0; i < 3; i++ {
		RequeueAndNoticeTasks(f.ctx)
	}
	got := f.wantNotices("转待人工", evTermFailed, si.Id, 1)[0]
	t.Logf("标题：%s\n正文：\n%s", got.subject, got.content)
	if !strings.Contains(got.content, fmt.Sprintf("实例 %d「", other)) || !strings.Contains(got.content, fmt.Sprintf("#%d", task)) {
		t.Errorf("同一轮的应合成一条、写明任务号：%s", got.content)
	}
	if strings.Contains(got.subject+got.content, "{") {
		t.Errorf("还有没替换的变量：%+v", got)
	}
	f.wantNotices("管理员已经关闭的", evTermFailed, closed, 0)
	f.wantNotices("正常补上的", evTermFailed, good, 0)

	// 上游一直没钱、又来一台：一小时内不另发，攒到下一条
	next, _ := f.failTerm(pid)
	RequeueAndNoticeTasks(f.ctx)
	f.wantNotices("刚发过一条", evTermFailed, next, 0)
	f.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('ops_noticed_at', NOW() - INTERVAL '2 hours') WHERE result ? 'ops_noticed_at'`)
	RequeueAndNoticeTasks(f.ctx)
	if n := f.wantNotices("过了一小时", evTermFailed, next, 1)[0]; strings.Contains(n.content, fmt.Sprintf("实例 %d「", si.Id)) {
		t.Errorf("提醒过的不再列：%s", n.content)
	}

	// 管理员点了重试又失败：算新的一次，再提醒一次
	f.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('ops_noticed_at', NOW() - INTERVAL '2 hours') WHERE result ? 'ops_noticed_at'`)
	f.retry(task)
	f.exhaust(task)
	RequeueAndNoticeTasks(f.ctx)
	RequeueAndNoticeTasks(f.ctx)
	f.wantNotices("重试又失败", evTermFailed, si.Id, 2)

	// 充了值再重试：补上了，不再提醒
	noMoney(false)
	f.retry(task)
	if tk := f.task(task); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("充值后重试应成功：%s %s", tk.Status, tk.LastError)
	}
	RequeueAndNoticeTasks(f.ctx)
	f.wantNotices("已经补上", evTermFailed, si.Id, 2)
}

// retry 管理员在任务页点「重试」，等这一次跑完。
func (f *chanFixture) retry(taskID int64) {
	f.t.Helper()
	if err := RetryTaskByID(f.ctx, taskID, TaskActor{Type: entity.ActorAdmin, ID: 1}); err != nil {
		f.t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if tk := f.task(taskID); tk.Attempts > 0 && tk.Status != entity.TaskStatusRunning {
			return
		}
	}
	f.t.Fatalf("任务 %d 重试没跑完", taskID)
}

// moveFake 按客户归属开通、过户时上游改归属一直失败的假渠道。
type moveFake struct{ termFake }

const moveFakeName = "lcfmovefake"

func (*moveFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: moveFakeName, Type: plugin.TypeProvisioner, Title: "测试过户渠道", Version: "0"}
}
func (f *moveFake) WithConfig(map[string]string) plugin.Plugin { return f }
func (*moveFake) OwnedByCustomer() bool                        { return true }
func (*moveFake) ChangeOwner(context.Context, plugin.ResourceRef, int64, string) (plugin.OwnerChange, error) {
	return plugin.OwnerChange{}, fmt.Errorf("%w：上游改归属失败", plugin.ErrNeedsManual)
}

func init() { plugin.Register(&moveFake{}) }

// 渠道停用时失败、提醒过，渠道恢复后系统自动重排又失败：是新的一次，要再提醒；没处理的那几轮不重复提醒。
func TestTransferNoticesAgainAfterAutoRequeue(t *testing.T) {
	f, _ := noticeSetup(t)
	f.cleanup = append(f.cleanup, func() { f.exec(`DELETE FROM notification_logs WHERE event = $1`, evMoveFailed) })
	f.enablePlugin(moveFakeName)
	pid := f.product(moveFakeName, f.endpoint(moveFakeName, true))
	failed := func() (siID, taskID int64) {
		siID = f.buyPeriods(pid, "monthly", 1).Id
		return siID, f.id(`INSERT INTO provision_tasks (service_instance_id, verb, status, attempts, max_attempts, last_error, finished_at, next_run_at, request, result)
			VALUES ($1, 'transfer', 'failed', 5, 5, '开通渠道不可用：接入点停用', NOW(), NOW(),
			        jsonb_build_object('trigger', 'transfer', 'provisioner', $2::text, 'from_tenants', '[]'::jsonb), '{}'::jsonb) RETURNING id`, siID, moveFakeName)
	}
	a, task := failed()
	b, closed := failed() // 对照：站长已经关闭的，不重排、不再提醒
	hourLater := func() {
		f.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('ops_noticed_at', NOW() - INTERVAL '2 hours') WHERE result ? 'ops_noticed_at'`)
	}
	channel := func(on bool) {
		if err := globals.PluginManager.SetEnabled(f.ctx, moveFakeName, on); err != nil {
			t.Fatal(err)
		}
	}

	channel(false)
	for i := 0; i < 3; i++ { // 没处理：提醒一次，之后不再发
		RequeueAndNoticeTasks(f.ctx)
		hourLater()
	}
	f.wantNotices("渠道停用", evMoveFailed, a, 1)
	f.wantNotices("渠道停用", evMoveFailed, b, 1)
	f.exec(`INSERT INTO provision_task_reviews (task_id, closed_at, closed_by) VALUES ($1, NOW(), 1)`, closed)
	f.cleanup = append(f.cleanup, func() { f.exec(`DELETE FROM provision_task_reviews WHERE task_id = $1`, closed) })

	channel(true)
	if n := RequeueRecoveredChannelTasks(f.ctx); n != 1 {
		t.Fatalf("渠道恢复，只有没关闭的那条要重排：重排了 %d 条", n)
	}
	f.exhaust(task)
	if tk := f.task(task); !strings.Contains(tk.LastError, "上游改归属失败") {
		t.Fatalf("前置：这一次应是上游自己失败：%s", tk.LastError)
	}
	time.Sleep(1200 * time.Millisecond) // opsNotices 把同一秒、一样的内容合成一条
	for i := 0; i < 3; i++ {
		RequeueAndNoticeTasks(f.ctx)
		hourLater()
	}
	f.wantNotices("重排以后又失败", evMoveFailed, a, 2)
	f.wantNotices("已经关闭的", evMoveFailed, b, 1)
}
