package order_service_test

// resellSpy 假的转售渠道：上游有自己的到期日，按月续，差不到 24 小时算够（和真的渠道一样）。记下开通、变配、续费
// 各收到什么；变配、续费可以设成失败，也可以设成到期以后不受理变配、读不到到期日。

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

const resellSpyName = "t_resell_spy"

type resellSpy struct{}

var resold struct {
	sync.Mutex
	calls []string
	specs map[string]any // 最后一次开通 / 变配收到的规格
	si    int64
	due   time.Time // si 这台在上游的到期日
	resellMode
}

type resellMode struct {
	failChange bool // 变配一律失败
	strict     bool // 到期以后不受理变配
	failRenew  bool // 续费连不上
	blind      bool // 读不到上游到期日
}

func resellLog(specs map[string]any, format string, args ...any) {
	resold.Lock()
	defer resold.Unlock()
	resold.calls = append(resold.calls, fmt.Sprintf(format, args...))
	if specs != nil {
		resold.specs = specs
	}
}

func (*resellSpy) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: resellSpyName, Type: plugin.TypeProvisioner, Title: "转售", Version: "0"}
}
func (*resellSpy) WithConfig(map[string]string) plugin.Plugin { return &resellSpy{} }
func (*resellSpy) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	resellLog(req.Specs, "开通")
	return &plugin.ProvisionResult{ExternalID: "r-" + req.InstanceNo, Status: "active"}, nil
}
func (*resellSpy) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*resellSpy) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*resellSpy) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*resellSpy) ChangePlan(_ context.Context, _ plugin.ResourceRef, specs map[string]any) error {
	resold.Lock()
	refuse := resold.failChange || (resold.strict && !resold.due.After(time.Now()))
	resold.Unlock()
	if refuse {
		resellLog(nil, "变配失败")
		return errors.New("上游拒绝了变配")
	}
	resellLog(specs, "变配")
	return nil
}
func (*resellSpy) Renew(_ context.Context, _ plugin.ResourceRef, _ string, n int) error {
	resellLog(nil, "按期数续 %d 期", n)
	resold.Lock()
	defer resold.Unlock()
	resold.due = resold.due.AddDate(0, n, 0)
	return nil
}
func (*resellSpy) RenewUntil(_ context.Context, _ plugin.ResourceRef, t plugin.RenewTarget) (*plugin.RenewOutcome, error) {
	resold.Lock()
	before, mode := resold.due, resold.resellMode
	resold.Unlock()
	switch {
	case mode.failRenew:
		return nil, errors.New("连不上上游")
	case mode.blind:
		return nil, fmt.Errorf("%w：读不到上游到期日", plugin.ErrNeedsManual)
	}
	n, due, err := plugin.RenewPeriods(before, t, plugin.MonthsStep(before, 1))
	if err != nil {
		return nil, err
	}
	if n > 0 {
		resellLog(nil, "续 %d 期", n)
		resold.Lock()
		resold.due = due
		resold.Unlock()
	}
	return &plugin.RenewOutcome{UpstreamBefore: before, UpstreamAfter: due, Periods: n}, nil
}
func (*resellSpy) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	resold.Lock()
	defer resold.Unlock()
	st := &plugin.ResourceStatus{Status: "running"}
	if !resold.blind {
		st.UpstreamExpiry = plugin.NewUpstreamExpiry(resold.due)
	}
	return st, nil
}

func init() { plugin.Register(&resellSpy{}) }

// reseller 启用假的转售渠道，返回一个用它开通的商品。
func (s *shop) reseller(base string) int64 {
	t := s.T
	t.Helper()
	if err := globals.InitPluginManager(s.Ctx); err != nil {
		t.Skipf("skip: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(s.Ctx, resellSpyName, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(s.Ctx, resellSpyName, false) })
	return s.Product(resellSpyName, map[string]any{"endpoint_id": s.Endpoint(resellSpyName)}, base)
}

// ready 等实例开出来。
func (s *shop) ready(si int64) {
	s.T.Helper()
	for i := 0; i < 100 && s.state(si).Status != 1; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if st := s.state(si).Status; st != 1 {
		s.T.Fatalf("没开出来 status=%d", st)
	}
}

func resellReset() {
	resold.Lock()
	defer resold.Unlock()
	resold.calls, resold.specs, resold.resellMode = nil, nil, resellMode{}
}

func resellSet(m resellMode) {
	resold.Lock()
	defer resold.Unlock()
	resold.resellMode = m
}

// resellLeft 记着的那台在上游还剩多久到期。
func resellLeft() time.Duration {
	resold.Lock()
	defer resold.Unlock()
	return time.Until(resold.due)
}

// upstreamEnds 上游的到期日 = 本地到期日 + gap。
func (s *shop) upstreamEnds(si int64, gap time.Duration) {
	due := s.state(si).Expires.Add(gap)
	resold.Lock()
	defer resold.Unlock()
	resold.si, resold.due = si, due
}

// walk 往前走 n 格、每格 step，每格跑一遍真实的到期任务；返回客户付过的时间没用完、上游却已经到期的格数。
func (s *shop) walk(si int64, n int, step time.Duration) (down int) {
	s.T.Helper()
	d := fmt.Sprintf("%d seconds", int(step.Seconds()))
	for i := 0; i < n; i++ {
		s.age(si, d)
		s.Exec(`UPDATE provision_tasks SET next_run_at = next_run_at - $2::interval, updated_at = updated_at - $2::interval,
			finished_at = finished_at - $2::interval WHERE service_instance_id = $1`, si, d)
		s.tick()
		s.idle(si)
		if resellLeft() <= 0 && s.state(si).Expires.After(time.Now()) {
			down++
		}
	}
	return down
}

// resellCalls 等上游收到 n 次调用（多等一会儿，看有没有多出来的），返回收到的。
func resellCalls(n int) []string {
	get := func() []string {
		resold.Lock()
		defer resold.Unlock()
		return append([]string(nil), resold.calls...)
	}
	for i := 0; i < 40 && len(get()) < n; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	return get()
}

// idle 等后台在跑的上游同步做完。
func (s *shop) idle(si int64) {
	s.T.Helper()
	for range 200 {
		if s.ID(`SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND status IN ('queued', 'running')`, si) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func resellSpecs() map[string]any {
	resold.Lock()
	defer resold.Unlock()
	return resold.specs
}

func sameJSON(t *testing.T, what string, got any, want string) {
	t.Helper()
	var a, b any
	raw, _ := sonic.ConfigStd.Marshal(got)
	if s, ok := got.(string); ok {
		raw = []byte(s)
	}
	_ = sonic.Unmarshal(raw, &a)
	_ = sonic.Unmarshal([]byte(want), &b)
	x, _ := sonic.ConfigStd.Marshal(a)
	y, _ := sonic.ConfigStd.Marshal(b)
	if string(x) != string(y) {
		t.Errorf("%s = %s，应为 %s", what, x, y)
	}
}
