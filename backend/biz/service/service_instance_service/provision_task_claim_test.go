package service_instance_service

// 执行器认领的洞之一：两轮认领撞上（代码审查 2026-12-10 renew-01）。
//
// renew-01「两轮认领撞上」：执行器一次认领一批任务（locked_at 都是认领那一刻）、再一条一条执行，回收「执行中」
// 又按认领时刻算 12 分钟。批里前面的任务慢，排在后面的还没轮到就被下一轮放回队列、再被另一轮认领执行；
// 原来那一轮执行到它时不核对库里还归不归自己，照样执行——续费同步两边并发，上游被续两期；开通任务在
// 不做幂等的通用上游被开两台（两次执行不重叠也一样）。
// 现在认领时写本次认领独有的令牌，执行前按令牌续一次租（locked_at 改成开始执行的时刻），拿不到就不执行；
// 写回结果也带令牌。
//
// 用「把 locked_at 改到 13 分钟前」模拟时间过去，和 TestInlineRenewStuckIsNotRunTwice 同一个手法；
// 只改还没开始执行的任务（开始执行时已续租，执行上限 10 分钟，不会被回收）。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const claimRaceName = "claimracefake"

// claimRaceFake 和真插件一样：续费先读上游到期日、够了不续；开通每调一次就在上游下一单（像通用上游，不做幂等）。
// 按 external_id（续费）或 instance_no（开通）可以卡住等放行，续费还可以读完到期日后慢一段再付款。
type claimRaceFake struct{}

var (
	crMu       sync.Mutex
	crDue      = map[string]time.Time{}
	crPaid     = map[string]int{}
	crBuys     = map[string]int{}
	crHold     = map[string]chan struct{}{}
	crSlow     time.Duration
	crFailProv bool
	crEnter    = make(chan string, 256) // 每次进 RenewUntil / Provision 报一次 key
)

func (*claimRaceFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: claimRaceName, Type: plugin.TypeProvisioner, Title: "claim", Version: "0"}
}
func (*claimRaceFake) WithConfig(map[string]string) plugin.Plugin { return &claimRaceFake{} }
func (*claimRaceFake) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	crMu.Lock()
	fail, hold := crFailProv, crHold[req.InstanceNo]
	crMu.Unlock()
	if fail {
		return nil, errors.New("上游超时")
	}
	crEnter <- req.InstanceNo
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	crMu.Lock()
	crBuys[req.InstanceNo]++
	n := crBuys[req.InstanceNo]
	crMu.Unlock()
	return &plugin.ProvisionResult{ExternalID: fmt.Sprintf("cr-%s-%d", req.InstanceNo, n), Status: "active"}, nil
}
func (*claimRaceFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*claimRaceFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*claimRaceFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*claimRaceFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*claimRaceFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*claimRaceFake) RenewUntil(ctx context.Context, ref plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	ext := ref.ExternalID
	crMu.Lock()
	due := crDue[ext]
	hold, slow := crHold[ext], crSlow
	crMu.Unlock()
	crEnter <- ext
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if slow > 0 {
		select {
		case <-time.After(slow):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	n, after, err := plugin.RenewPeriods(due, target, plugin.MonthsStep(due, 1))
	if err != nil {
		return nil, err
	}
	crMu.Lock()
	crDue[ext] = crDue[ext].AddDate(0, n, 0)
	crPaid[ext] += n
	crMu.Unlock()
	return &plugin.RenewOutcome{UpstreamBefore: due, Periods: n, UpstreamAfter: after}, nil
}

func init() { plugin.Register(&claimRaceFake{}) }

func crReset() {
	crMu.Lock()
	defer crMu.Unlock()
	crDue, crPaid, crBuys, crHold = map[string]time.Time{}, map[string]int{}, map[string]int{}, map[string]chan struct{}{}
	crSlow, crFailProv = 0, false
	for len(crEnter) > 0 {
		<-crEnter
	}
}

// crExt 实例开通时上游给的 external_id（第一次开通）。
func crExt(si *entity.ServiceInstance) string { return "cr-" + InstanceNoOf(si) + "-1" }

// crRetryRenew 客户续了 1 个月（本地 l0 → l0+1 月，上游还在 l0），当场同步失败落下的续费同步重试任务
// （与 recordInlineFailure 写的一样：failed、第 1 次），agoSecs 秒前到点。
func crRetryRenew(f *chanFixture, si *entity.ServiceInstance, l0 time.Time, agoSecs int) {
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, l0.AddDate(0, 1, 0))
	f.exec(`INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
	          next_run_at, request, result, last_error, actor_type, actor_id, started_at, created_at, updated_at)
	        VALUES ($1, 0, $2, 'renew', 'failed', 1, 5, NOW() - make_interval(secs => $3), $4::jsonb, '{"upstream_called": true}'::jsonb,
	                'upstream timeout', 'system', 0, NOW(), NOW(), NOW())`,
		si.Id, f.tenant, agoSecs, `{"trigger":"renew","billing_cycle":"monthly","periods":1,"prev_expires_at":"`+l0.Format(time.RFC3339)+`"}`)
}

// crWaitEnter 等 key 进入上游调用（别的 key 丢掉）。
func crWaitEnter(t *testing.T, key string, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case got := <-crEnter:
			if got == key {
				return
			}
		case <-deadline:
			t.Fatalf("没等到 %s 进入上游调用", key)
		}
	}
}

// crEntered 在 d 内 key 有没有再进入上游调用。
func crEntered(key string, d time.Duration) bool {
	deadline := time.After(d)
	for {
		select {
		case got := <-crEnter:
			if got == key {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func taskStatusOf(ctx context.Context, siID int64, verb string) string {
	var st string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM provision_tasks WHERE service_instance_id = $1 AND verb = $2 ORDER BY id DESC LIMIT 1`, siID, verb).Scan(&st)
	return st
}

// 两轮认领撞上：第 1 轮一次认领 A、B，A 的上游很慢；过了 12 分钟 B 被回收、第 3 轮认领 B 并执行（上游也慢）；
// 这时 A 回来了，第 1 轮接着执行内存列表里的 B——B 已经不归它了，不能再执行。
func TestReclaimedBatchTaskNotRunTwice(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	crReset()
	a := f.buyActive(f.product(claimRaceName, ep)) // 排在前面、上游很慢
	b := f.buyActive(f.product(claimRaceName, ep)) // 排在后面、会被回收的一台
	extA, extB := crExt(a), crExt(b)

	l0 := time.Now().Add(240 * time.Hour).Truncate(time.Second)
	holdA, holdB := make(chan struct{}), make(chan struct{})
	crMu.Lock()
	crDue[extA], crDue[extB] = l0, l0
	crHold[extA], crHold[extB] = holdA, holdB
	crMu.Unlock()
	crRetryRenew(f, a, l0, 10)
	crRetryRenew(f, b, l0, 9)

	done1 := make(chan int, 1)
	go func() { done1 <- RunProvisionTasks(ctx) }() // 第 1 轮：认领 A、B，先执行 A（卡住）
	crWaitEnter(t, extA, 10*time.Second)
	if st := taskStatusOf(ctx, b.Id, "renew"); st != entity.TaskStatusRunning {
		t.Fatalf("第 1 轮应已认领 B（在它内存里的列表上排队），B 现在是 %s", st)
	}
	// 过了 13 分钟：B 还没开始执行，locked_at 仍是认领那一刻
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - INTERVAL '13 minutes' WHERE service_instance_id = $1 AND verb = 'renew'`, b.Id)
	RunProvisionTasks(ctx) // 第 2 轮：认领不到 B，回收它
	if st := taskStatusOf(ctx, b.Id, "renew"); st != entity.TaskStatusQueued {
		t.Fatalf("B 应被回收成 queued，得到 %s", st)
	}
	done3 := make(chan int, 1)
	go func() { done3 <- RunProvisionTasks(ctx) }() // 第 3 轮：认领 B 并执行（上游慢，卡在付款前）
	crWaitEnter(t, extB, 10*time.Second)

	close(holdA) // A 回来了：第 1 轮接着处理内存列表里的 B
	second := crEntered(extB, 2*time.Second)
	close(holdB)
	<-done1
	<-done3

	crMu.Lock()
	paid, due := crPaid[extB], crDue[extB]
	crMu.Unlock()
	t.Logf("B 被第 1 轮再执行一次：%v；上游一共续了 %d 期，上游到期 %s，本地到期 %s",
		second, paid, due.Format("2006-01-02"), l0.AddDate(0, 1, 0).Format("2006-01-02"))
	if second || paid != 1 {
		t.Fatalf("本地只续了 1 个月，上游应只续 1 期；实际续了 %d 期（被回收的任务原来那一轮又执行了一次：%v）", paid, second)
	}
	if tk := f.latestTask(b.Id, entity.TaskVerbRenew); tk.Status != entity.TaskStatusSucceeded || tk.Attempts != 2 {
		t.Fatalf("B 的任务应由第 3 轮执行成功（第 2 次），得到 %s attempts=%d %s", tk.Status, tk.Attempts, tk.LastError)
	}
}

// 自然时序：不安排两轮的先后，上游每次续费读完到期日 300ms 后才付款。第 1 轮一次认领 4 条，做到第 2 条时
// 过了回收阈值（还没开始执行的第 3、4 条被回收），下一轮认领它们接着做——每条都只能被续 1 期。
func TestBatchTailNaturalTimingRenewsOnce(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	crReset()
	var (
		sis  []*entity.ServiceInstance
		exts []string
		ids  []int64
	)
	for i := 0; i < 4; i++ {
		si := f.buyActive(f.product(claimRaceName, ep))
		sis, exts, ids = append(sis, si), append(exts, crExt(si)), append(ids, si.Id)
	}
	crReset()
	l0 := time.Now().Add(240 * time.Hour).Truncate(time.Second)
	crMu.Lock()
	for _, e := range exts {
		crDue[e] = l0
	}
	crSlow = 300 * time.Millisecond
	crMu.Unlock()
	for i, si := range sis {
		crRetryRenew(f, si, l0, 20-i)
	}

	done1 := make(chan int, 1)
	go func() { done1 <- RunProvisionTasks(ctx) }() // 第 1 轮：一次认领 4 条
	crWaitEnter(t, exts[0], 10*time.Second)
	crWaitEnter(t, exts[1], 10*time.Second) // 第 1 轮做到第 2 条
	time.Sleep(50 * time.Millisecond)
	// 「过了 12 分钟」：还停在认领时刻的（没开始执行的）改到 13 分钟前。第 4 条一定还没开始，拿它的 locked_at 当认领时刻
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - INTERVAL '13 minutes'
	         WHERE status = 'running' AND verb = 'renew' AND service_instance_id = ANY($1)
	           AND locked_at <= (SELECT locked_at FROM provision_tasks WHERE service_instance_id = $2 AND verb = 'renew')`, ids, ids[3])
	RunProvisionTasks(ctx) // 下一分钟：回收
	done3 := make(chan int, 1)
	go func() { done3 <- RunProvisionTasks(ctx) }() // 再下一分钟：认领回收的那几条
	<-done1
	<-done3

	crMu.Lock()
	defer crMu.Unlock()
	doubled := 0
	for i, e := range exts {
		t.Logf("第 %d 条：上游续了 %d 期（本地 1 期）", i+1, crPaid[e])
		if crPaid[e] != 1 {
			doubled++
		}
	}
	if doubled > 0 {
		t.Fatalf("自然时序下 4 条里有 %d 条上游续的期数不是 1", doubled)
	}
	for i, id := range ids {
		if tk := f.latestTask(id, entity.TaskVerbRenew); tk.Status != entity.TaskStatusSucceeded {
			t.Errorf("第 %d 条任务应成功，得到 %s %s", i+1, tk.Status, tk.LastError)
		}
	}
}

// 同一根因落在开通任务上：两次执行不重叠也会在通用上游开出第二台机器。
func TestReclaimedProvisionNotOrderedTwice(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	pid := f.product(claimRaceName, ep)
	crReset()
	// 客户付款后开通：接入点这时停着，任务第 1 次失败（没发到上游）、1 分钟后重试。
	// 不能用「上游超时」做第 1 次失败：发到过上游的开通失败直接转待人工、不再自动重试（2.6.3.1 A2）
	f.exec(`UPDATE provisioner_endpoints SET enabled = false WHERE id = $1`, ep)
	a := f.buy(pid)
	b := f.buy(pid)
	f.waitTask(a.Id)
	f.waitTask(b.Id)
	f.exec(`UPDATE provisioner_endpoints SET enabled = true WHERE id = $1`, ep)
	noA, noB := InstanceNoOf(a), InstanceNoOf(b)
	holdA := make(chan struct{})
	crMu.Lock()
	crHold[noA] = holdA // 渠道恢复了但上游很慢：A 这一单一直不回
	crMu.Unlock()
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() - INTERVAL '10 seconds' WHERE service_instance_id = $1 AND verb = 'provision'`, a.Id)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() - INTERVAL '9 seconds' WHERE service_instance_id = $1 AND verb = 'provision'`, b.Id)

	done1 := make(chan int, 1)
	go func() { done1 <- RunProvisionTasks(ctx) }() // 第 1 轮：认领 A、B，先做 A（卡住）
	crWaitEnter(t, noA, 10*time.Second)
	f.exec(`UPDATE provision_tasks SET locked_at = NOW() - INTERVAL '13 minutes' WHERE service_instance_id = $1 AND verb = 'provision'`, b.Id)
	RunProvisionTasks(ctx) // 回收 B
	RunProvisionTasks(ctx) // 认领 B 并开通完
	crMu.Lock()
	buysAfter3 := crBuys[noB]
	crMu.Unlock()
	close(holdA) // A 回来了；第 1 轮接着处理内存里的 B
	<-done1

	crMu.Lock()
	buys := crBuys[noB]
	crMu.Unlock()
	t.Logf("第 3 轮开通完 B：上游下单 %d 次；第 1 轮接着处理后一共 %d 次", buysAfter3, buys)
	if buysAfter3 != 1 || buys != 1 {
		t.Fatalf("B 应只在上游下 1 单，实际 %d 单（多出来的是没人管的第二台机器）", buys)
	}
	if st := instanceStatus(ctx, b.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("B 应已开通，status=%d", st)
	}
}
