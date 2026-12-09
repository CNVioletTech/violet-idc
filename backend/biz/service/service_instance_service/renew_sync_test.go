package service_instance_service

// 2.5.0.5 续费同步的「当场同步上限」（和 main 的 B4 修复对齐）：上游一直不回时，当场那次在 renewInlineTimeout 到点就停，
// 按普通失败落成重试任务；重试时拿锁、重读本地到期日，再问上游（这里假上游第二次回「已经够了」），不重复续。
// 请求的 ctx 断了也不打断当场同步、照样能落任务。
// 用一个进程内的假渠道（实现 plugin.RenewerUntil），不连任何上游。执行器回收重跑、并发、真插件的场景见
// plugins/provisioner/renew_platform_test.go。

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

const renewHangFakeName = "renewhangfake"

// renewHangFake 第一次 RenewUntil 一直不回（直到 ctx 结束），之后回「上游已经够了」。
type renewHangFake struct {
	mu      sync.Mutex
	calls   int
	targets []time.Time
}

var renewHang = &renewHangFake{}

func init() { plugin.Register(renewHang) }

func (*renewHangFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: renewHangFakeName, Type: plugin.TypeProvisioner, Title: "续费同步测试渠道", Version: "0"}
}
func (*renewHangFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*renewHangFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*renewHangFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*renewHangFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*renewHangFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*renewHangFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (f *renewHangFake) RenewUntil(ctx context.Context, _ plugin.ResourceRef, target plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.targets = append(f.targets, target.Until)
	f.mu.Unlock()
	if n == 1 {
		<-ctx.Done() // 上游一直不回
		return nil, ctx.Err()
	}
	return &plugin.RenewOutcome{UpstreamBefore: target.Until, UpstreamAfter: target.Until}, nil
}

func TestRenewInlineTimeoutFallsBackToTask(t *testing.T) {
	fx := setupFixture(t, 1)
	defer fx.cleanup()
	ctx := context.Background()
	if globals.PluginManager == nil {
		if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
			t.Skipf("skip: 插件管理器初始化失败: %v", err)
		}
	}
	if err := globals.PluginManager.SetEnabled(ctx, renewHangFakeName, true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), renewHangFakeName, false) }()
	pool := globals.DB.Pool
	if _, err := pool.Exec(ctx, `UPDATE service_instances SET extra = jsonb_build_object('provisioner', $2::text, 'external_id', 'ext-hang') WHERE id = $1`,
		fx.instanceId, renewHangFakeName); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM provision_tasks WHERE service_instance_id = $1`, fx.instanceId)
	}()

	old := renewInlineTimeout
	renewInlineTimeout = 300 * time.Millisecond
	defer func() { renewInlineTimeout = old }()

	si := loadInstanceAnyState(ctx, fx.instanceId)
	reqCtx, cancel := context.WithCancel(ctx)
	cancel() // 请求已经断了：当场同步照样做到上限、照样落任务
	start := time.Now()
	SyncRenew(reqCtx, si, "monthly", 1, time.Time(si.ExpiresAt).AddDate(0, -1, 0), 0)
	took := time.Since(start)
	if took < 250*time.Millisecond || took > 5*time.Second {
		t.Fatalf("当场同步应在上限（300ms）到点停下、不被请求取消提前打断，实际 %s", took)
	}

	// 落了重试任务，后台马上重试一次：重试拿锁、重读本地到期日再问上游，上游回已经够了 → 成功、续 0 期
	var status string
	var periods float64
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var res map[string]any
		err := pool.QueryRow(ctx, `SELECT status, COALESCE(result, '{}'::jsonb) FROM provision_tasks
			WHERE service_instance_id = $1 AND verb = 'renew' ORDER BY id DESC LIMIT 1`, fx.instanceId).Scan(&status, &res)
		if err == nil && status == "succeeded" {
			if m, ok := res["renew"].(map[string]any); ok {
				periods, _ = m["periods"].(float64)
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status != "succeeded" || periods != 0 {
		t.Fatalf("超时后应落重试任务并在重试时成功（续 0 期）: status=%q periods=%v", status, periods)
	}
	renewHang.mu.Lock()
	calls, targets := renewHang.calls, append([]time.Time(nil), renewHang.targets...)
	renewHang.mu.Unlock()
	if calls != 2 || !targets[1].Equal(time.Time(si.ExpiresAt)) {
		t.Fatalf("应当场 1 次 + 重试 1 次，目标都是本地到期日: calls=%d targets=%v 本地=%s", calls, targets, time.Time(si.ExpiresAt))
	}
}
