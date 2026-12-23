package order_service_test

// 升配生效时上游要收到变配：付过差价的、差价为 0 的都一样。

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

const planSpyName = "t_plan_spy"

// planSpy 假的开通渠道，记下收到的变配。
type planSpy struct{}

var planSpyGot struct {
	sync.Mutex
	specs []map[string]any
}

func (*planSpy) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: planSpyName, Type: plugin.TypeProvisioner, Title: "记变配", Version: "0"}
}
func (*planSpy) WithConfig(map[string]string) plugin.Plugin { return &planSpy{} }
func (*planSpy) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "m-" + req.InstanceNo, Status: "active"}, nil
}
func (*planSpy) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*planSpy) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*planSpy) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*planSpy) ChangePlan(_ context.Context, _ plugin.ResourceRef, specs map[string]any) error {
	planSpyGot.Lock()
	defer planSpyGot.Unlock()
	planSpyGot.specs = append(planSpyGot.specs, specs)
	return nil
}
func (*planSpy) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&planSpy{}) }

func TestUpgradeReachesUpstream(t *testing.T) {
	s := newShop(t, "upstream")
	if err := globals.InitPluginManager(s.Ctx); err != nil {
		t.Skipf("skip: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(s.Ctx, planSpyName, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(s.Ctx, planSpyName, false) })
	pid := s.Product(planSpyName, map[string]any{"endpoint_id": s.Endpoint(planSpyName)}, "10")
	s.SelectSpec(pid, "cpu", "2", "8")
	s.SelectSpec(pid, "node", "a", "b") // 不影响价钱的规格
	s.priceItem(s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid), "cpu", "per_unit", "10")

	si := s.buy(pid, map[string]any{"cpu": "2", "node": "a"}, 1)
	for i := 0; i < 50 && s.state(si).Status != 1; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if st := s.state(si).Status; st != 1 {
		t.Fatalf("没开出来 status=%d", st)
	}
	for _, c := range []struct {
		name, key, val string
		free           bool
	}{
		{"付差价的升配", "cpu", "8", false},
		{"同价换规格（差价为 0）", "node", "b", true},
	} {
		planSpyGot.Lock()
		planSpyGot.specs = nil
		planSpyGot.Unlock()
		oid, amt, rc := s.upgradeOrder(si, map[string]any{c.key: c.val})
		if rc != code.Success || (oid == 0) != c.free {
			t.Fatalf("%s：code=%d 订单=%d 应付=%q", c.name, rc, oid, amt)
		}
		if oid > 0 {
			s.mustPay(oid)
		}
		var got []map[string]any
		for i := 0; i < 30 && len(got) == 0; i++ {
			planSpyGot.Lock()
			got = append(got, planSpyGot.specs...)
			planSpyGot.Unlock()
			time.Sleep(50 * time.Millisecond)
		}
		if s.spec(si, c.key) != c.val {
			t.Errorf("%s：本地 %s=%s", c.name, c.key, s.spec(si, c.key))
		}
		if len(got) != 1 || got[0][c.key] != c.val {
			t.Errorf("%s：上游收到变配 %d 次 %v，应正好 1 次、带新规格", c.name, len(got), got)
		}
	}
}
