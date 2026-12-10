package delivery_service

// 测已保存的接入点复用开通链路缓存的插件实例，不再每次新登录（复查 S2）；
// 每次都得重新登录上游的插件，定时探测默认不跑，只保留手动测试。

import (
	"context"
	"sync/atomic"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// sessFake 有登录态的假插件：每个实例第一次探测时「登录」一次，之后复用令牌。
type sessFake struct {
	name     string
	loggedIn atomic.Bool
}

var sessLogins atomic.Int64

func (p *sessFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypeProvisioner, Title: "sess", Version: "0"}
}
func (p *sessFake) WithConfig(map[string]string) plugin.Plugin { return &sessFake{name: p.name} }
func (p *sessFake) ProbeEndpoint(context.Context) error {
	if p.loggedIn.CompareAndSwap(false, true) {
		sessLogins.Add(1)
	}
	return nil
}
func (*sessFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*sessFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*sessFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*sessFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*sessFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*sessFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{}, nil
}

// loginFake 探测每次都得重新登录的假插件（像老魔方财务）。
type loginFake struct{ sessFake }

var loginProbes atomic.Int64

func (p *loginFake) WithConfig(map[string]string) plugin.Plugin {
	return &loginFake{sessFake{name: p.name}}
}
func (*loginFake) ProbeEndpoint(context.Context) error { loginProbes.Add(1); return nil }
func (*loginFake) ProbeLogsInEachTime() bool           { return true }

const (
	sessFakeName  = "rvsessfake"
	loginFakeName = "rvloginfake"
)

func init() {
	plugin.Register(&sessFake{name: sessFakeName})
	plugin.Register(&loginFake{sessFake{name: loginFakeName}})
}

func enableFake(t *testing.T, f *fixture, name string) {
	t.Helper()
	if err := globals.PluginManager.SetEnabled(f.ctx, name, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), name, false) })
}

func TestProbeSavedEndpointReusesSession(t *testing.T) {
	f := setup(t)
	enableFake(t, f, sessFakeName)
	ep := f.endpoint(sessFakeName, "sess", map[string]string{"base_url": "https://127.0.0.1:8443"})

	before := sessLogins.Load()
	for i := 0; i < 3; i++ {
		if r, fl := TestEndpoint(f.ctx, ep); fl != nil || !r.OK {
			t.Fatalf("手动测试连接: %+v %+v", r, fl)
		}
	}
	// 手动测试刚推进过 last_probe_at，拨回去让定时探测认领到
	if _, err := globals.DB.Pool.Exec(f.ctx, `UPDATE provisioner_endpoint_health SET last_probe_at = NOW() - INTERVAL '1 day' WHERE endpoint_id = $1`, ep); err != nil {
		t.Fatal(err)
	}
	if n := runScheduledProbes(f.ctx, []int64{ep}); n != 1 {
		t.Fatalf("定时探测应探 1 个，得到 %d", n)
	}
	// 开通链路拿到的就是探测用的那个实例（同一份令牌）
	inst, err := globals.ProvisionerForEndpoint(f.ctx, sessFakeName, ep)
	if err != nil {
		t.Fatal(err)
	}
	if !inst.(*sessFake).loggedIn.Load() {
		t.Fatal("探测用的应是开通链路缓存的实例（它已登录过）")
	}
	if got := sessLogins.Load() - before; got != 1 {
		t.Fatalf("三次手动测试 + 一次定时探测应只登录 1 次（复用缓存实例的令牌），得到 %d 次", got)
	}

	// 还没保存的配置照旧用新副本（不碰缓存）
	before = sessLogins.Load()
	if _, fl := TestConfig(f.ctx, sessFakeName, map[string]string{"base_url": "https://127.0.0.1:8443"}, 0); fl != nil {
		t.Fatal(fl)
	}
	if got := sessLogins.Load() - before; got != 1 {
		t.Fatalf("测试还没保存的配置应用新副本（新登录一次），得到 %d 次", got)
	}
}

func TestScheduledProbeSkipsLoginEachTimePlugins(t *testing.T) {
	f := setup(t)
	enableFake(t, f, loginFakeName)
	ep := f.endpoint(loginFakeName, "login", map[string]string{"base_url": "https://127.0.0.1:8443"})
	setLoginProbe := func(v string) {
		if _, err := globals.DB.Pool.Exec(f.ctx, `
			INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
			VALUES ($1, $2, '', '', false, '交付', 'text', 0)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, deleted_at = NULL`, ProbeLoginKey, v); err != nil {
			t.Fatal(err)
		}
	}
	setLoginProbe("0")
	t.Cleanup(func() { setLoginProbe("0") })

	before := loginProbes.Load()
	if n := runScheduledProbes(f.ctx, []int64{ep}); n != 0 || loginProbes.Load() != before {
		t.Fatalf("每次都得登录的插件，定时探测默认不应跑: 探了 %d 个，登录 %d 次", n, loginProbes.Load()-before)
	}
	var claimed int
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM provisioner_endpoint_health WHERE endpoint_id = $1`, ep).Scan(&claimed)
	if claimed != 0 {
		t.Fatal("跳过的接入点不应被认领（否则接入点页上会显示一次没发生的定时探测）")
	}
	// 手动测试照常
	if r, fl := TestEndpoint(f.ctx, ep); fl != nil || !r.OK || loginProbes.Load() != before+1 {
		t.Fatalf("手动测试连接应照常探测: %+v %+v", r, fl)
	}
	// 打开开关后定时探测也跑（手动测试刚推进过 last_probe_at，先把它拨回去）
	setLoginProbe("1")
	if _, err := globals.DB.Pool.Exec(f.ctx, `UPDATE provisioner_endpoint_health SET last_probe_at = NOW() - INTERVAL '1 day' WHERE endpoint_id = $1`, ep); err != nil {
		t.Fatal(err)
	}
	if n := runScheduledProbes(f.ctx, []int64{ep}); n != 1 {
		t.Fatalf("delivery.endpoint_probe_login=1 时定时探测应跑，得到 %d", n)
	}
}
