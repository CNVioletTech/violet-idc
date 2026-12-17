package globals

import (
	"context"
	"errors"
	"strings"
	"testing"

	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"
)

// 开通类收费插件授权失效后只挡新开通（主人 12-14 定 Q71，照支付插件「只挡新发起、回调退款照常」）：
//   - 新开通问 ProvisionerForEndpoint：授权不可用时取不到，原因写「授权不可用，已暂停新开通」；
//   - 已开通实例的操作问 ProvisionerForExisting：只看开关，授权不可用照样取得到；
//   - 管理员自己关掉插件的，两边都取不到；免费的开通插件两边一样；授权恢复后新开通自动恢复。
//
// 不连库：全局配置（endpoint=0）这条路整条走得通；接入点那条路只看闸门是不是在读库之前拦住。

type gateMemStore struct{ states map[string]plugin.State }

func (s *gateMemStore) LoadAll(context.Context) (map[string]plugin.State, error) {
	out := map[string]plugin.State{}
	for k, v := range s.states {
		out[k] = v
	}
	return out, nil
}
func (s *gateMemStore) Save(_ context.Context, st plugin.State) error {
	s.states[st.Name] = st
	return nil
}

// gateProvisioner 模拟第三方（外部 / WASM）开通插件：标成外部插件，测试完能注销。
type gateProvisioner struct{ mf plugin.Manifest }

func (p *gateProvisioner) Manifest() plugin.Manifest { return p.mf }
func (*gateProvisioner) ExternalPlugin() bool        { return true }
func (*gateProvisioner) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "x", Status: "active"}, nil
}
func (*gateProvisioner) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*gateProvisioner) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*gateProvisioner) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*gateProvisioner) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*gateProvisioner) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func TestPaidProvisionerOnlyBlocksNewProvisioning(t *testing.T) {
	const paid, free = "zz_q71_paid_prov", "zz_q71_free_prov"
	plugin.Replace(&gateProvisioner{mf: plugin.Manifest{Name: paid, Type: plugin.TypeProvisioner, Title: "第三方收费开通", RequiresLicense: true}})
	plugin.Replace(&gateProvisioner{mf: plugin.Manifest{Name: free, Type: plugin.TypeProvisioner, Title: "免费开通"}})
	t.Cleanup(func() { plugin.Unregister(paid); plugin.Unregister(free) })

	store := &gateMemStore{states: map[string]plugin.State{
		paid: {Name: paid, Enabled: true},
		free: {Name: free, Enabled: true},
	}}
	m, err := plugin.NewManager(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	oldPM, oldDB := PluginManager, DB
	PluginManager, DB = m, nil
	t.Cleanup(func() {
		PluginManager, DB = oldPM, oldDB
		license.SetStatusForTest(nil)
	})
	ctx := context.Background()

	newOK := func(name string) error { _, err := ProvisionerForEndpoint(ctx, name, 0); return err }
	oldOK := func(name string) error { _, err := ProvisionerForExisting(ctx, name, 0); return err }

	// 1. 授权不可用（被吊销 / 断网太久）：新开通挡住，已开通的照常
	license.SetStatusForTest(&license.Status{State: license.StateUnavailable, Features: []string{paid}})
	err = newOK(paid)
	if err == nil || !errors.Is(err, ErrProvisionerUnavailable) || !strings.Contains(err.Error(), "暂停新开通") {
		t.Fatalf("授权不可用时新开通应被挡、原因写「暂停新开通」，得到 %v", err)
	}
	if err := oldOK(paid); err != nil {
		t.Fatalf("授权不可用时已开通实例的操作应照常，得到 %v", err)
	}
	if _, ok := ProvisionerPluginForEndpoint(ctx, paid, 0); ok {
		t.Fatal("ProvisionerPluginForEndpoint 是给新开通用的，授权不可用时应取不到")
	}
	if _, ok := ProvisionerPluginForExisting(ctx, paid, 0); !ok {
		t.Fatal("ProvisionerPluginForExisting 授权不可用时应取得到")
	}
	// 接入点那条路：闸门在读库之前——新开通直接报「渠道不可用」，已开通的过了闸门才去读库（这里没库）
	if _, err := ProvisionerForEndpoint(ctx, paid, 42); !errors.Is(err, ErrProvisionerUnavailable) {
		t.Fatalf("接入点开通：授权不可用应在读库前挡住，得到 %v", err)
	}
	if _, err := ProvisionerForExisting(ctx, paid, 42); err == nil || errors.Is(err, ErrProvisionerUnavailable) {
		t.Fatalf("接入点已开通实例：应过了授权这一关（没库所以读接入点失败），得到 %v", err)
	}
	// 免费开通插件不受影响
	if newOK(free) != nil || oldOK(free) != nil {
		t.Fatal("免费的开通插件两边都应取得到")
	}
	// 库里的开关一个没动
	if !m.SwitchedOn(paid) || !m.IsSuspended(paid) {
		t.Fatal("授权闸门不该改库里的开关")
	}
	// 后台列表 / 启动日志的说法：只停新开通
	if got := m.OffReason(paid); got != "授权不可用，已暂停新开通" {
		t.Fatalf("开通类停用原因: %q", got)
	}
	if p, _ := plugin.Get(paid); !strings.Contains(plugin.SuspendedReasonOf(p.Manifest()), "已开通的实例照常") {
		t.Fatalf("后台列表的说法应写明已开通的实例照常: %q", plugin.SuspendedReasonOf(p.Manifest()))
	}

	// 2. 没启用授权 / 没激活：同上
	license.SetStatusForTest(nil)
	if newOK(paid) == nil || oldOK(paid) != nil {
		t.Fatal("没授权时：新开通挡、已开通照常")
	}

	// 3. 授权恢复且证书里有它：新开通自动恢复，不用再点启用
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{paid}})
	if newOK(paid) != nil || oldOK(paid) != nil {
		t.Fatal("授权恢复后两边都应取得到")
	}

	// 4. 管理员自己把插件关了：两边都取不到（和以前一样）
	if err := m.SetEnabled(ctx, paid, false); err != nil {
		t.Fatal(err)
	}
	if newOK(paid) == nil || oldOK(paid) == nil {
		t.Fatal("插件被关掉后两边都不该取得到")
	}
	if got := m.OffReason(paid); got != "未启用" {
		t.Fatalf("关掉的插件原因应是「未启用」: %q", got)
	}
}
