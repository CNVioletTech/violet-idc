package plugin

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/pkg/license"
)

type gateStore struct{ states map[string]State }

func (s *gateStore) LoadAll(context.Context) (map[string]State, error) {
	out := map[string]State{}
	for k, v := range s.states {
		out[k] = v
	}
	return out, nil
}
func (s *gateStore) Save(_ context.Context, st State) error { s.states[st.Name] = st; return nil }

type gatePlugin struct{ mf Manifest }

func (p gatePlugin) Manifest() Manifest { return p.mf }

func registerForTest(t *testing.T, mf Manifest) {
	t.Helper()
	mu.Lock()
	old, had := registry[mf.Name]
	registry[mf.Name] = gatePlugin{mf: mf}
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		if had {
			registry[mf.Name] = old
		} else {
			delete(registry, mf.Name)
		}
		mu.Unlock()
	})
}

func grant(features ...string) {
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: features})
}

// 收费插件运行时的闸（接口约定 4.2）：库里开着 并且 授权有效且证书里有它，才算生效。
func TestRuntimeLicenseGate(t *testing.T) {
	const paid, free = "zz_gate_paid", "zz_gate_free"
	registerForTest(t, Manifest{Name: paid, Type: TypePayment, Title: "收费的", RequiresLicense: true})
	registerForTest(t, Manifest{Name: free, Type: TypePayment, Title: "免费的"})
	store := &gateStore{states: map[string]State{
		paid: {Name: paid, Enabled: true, Config: map[string]string{"k": "v"}},
		free: {Name: free, Enabled: true},
	}}
	m, err := NewManager(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { license.SetStatusForTest(nil); license.SetGlobal(nil) })

	// 没启用授权 = 没买：收费插件开着也不生效；免费插件不受影响
	license.SetGlobal(nil)
	license.SetStatusForTest(nil)
	if m.IsEnabled(paid) || !m.SwitchedOn(paid) || !m.IsSuspended(paid) {
		t.Fatalf("没启用授权时收费插件应停用（开关不动）: enabled=%v switched=%v suspended=%v",
			m.IsEnabled(paid), m.SwitchedOn(paid), m.IsSuspended(paid))
	}
	if !m.IsEnabled(free) || m.IsSuspended(free) {
		t.Fatal("免费插件不该受授权影响")
	}
	if got := m.OffReason(paid); got != "授权不可用，已停用" {
		t.Fatalf("停用原因: %q", got)
	}
	if sus := m.SuspendedPlugins(); len(sus) != 1 || sus[0].Name != paid || sus[0].Title != "收费的" {
		t.Fatalf("停用清单应只有收费的那个: %+v", sus)
	}

	// 证书有效且 features 里有它：生效
	grant(paid)
	if !m.IsEnabled(paid) || m.IsSuspended(paid) || len(m.SuspendedPlugins()) != 0 {
		t.Fatal("授权有效且证书里有它时应生效")
	}
	if p := m.FirstEnabled(TypePayment); p == nil {
		t.Fatal("FirstEnabled 应取得到")
	}

	// 证书有效但没买它
	grant("something_else")
	if m.IsEnabled(paid) {
		t.Fatal("证书里没有它时不该生效")
	}

	// 证书失效（过期 / 吊销 / 域名不符）：立刻停；库里的开关和配置一点没动
	license.SetStatusForTest(&license.Status{State: license.StateUnavailable, Features: []string{paid}})
	if m.IsEnabled(paid) {
		t.Fatal("证书失效后收费插件应停用")
	}
	if !store.states[paid].Enabled || store.states[paid].Config["k"] != "v" || m.Config(paid)["k"] != "v" {
		t.Fatalf("停用只是一道闸，不该改库里的开关和配置: %+v", store.states[paid])
	}

	// 证书恢复：自动恢复，不用谁再点一遍
	grant(paid)
	if !m.IsEnabled(paid) {
		t.Fatal("证书恢复后应自动恢复")
	}

	// 宽限中（连不上授权服务器、证书没过期）：照用
	license.SetStatusForTest(&license.Status{State: license.StateGrace, Features: []string{paid}})
	if !m.IsEnabled(paid) {
		t.Fatal("宽限中应照用")
	}

	// 管理员自己关掉：不生效，也不算「因为授权停用」
	if err := m.SetEnabled(context.Background(), paid, false); err != nil {
		t.Fatal(err)
	}
	license.SetStatusForTest(nil)
	if m.IsEnabled(paid) || m.IsSuspended(paid) || m.OffReason(paid) != "未启用" {
		t.Fatal("管理员关掉的插件就是未启用")
	}
	// 关着但存过配置：算「用过」，后台要列出来
	if !m.HasRecord(paid) || m.HasRecord(free+"_nope") {
		t.Fatal("HasRecord：开过或存过配置才算用过")
	}
}

// 运行时只认清单自己标的收费，不认市场目录临时改的标记；内置免费名单永远免费。
func TestRuntimeGateIgnoresCatalog(t *testing.T) {
	old := PaidLookup
	t.Cleanup(func() { PaidLookup = old; license.SetStatusForTest(nil); license.SetGlobal(nil) })
	license.SetGlobal(nil)
	license.SetStatusForTest(nil)
	PaidLookup = func(string) (bool, bool) { return true, true } // 目录把什么都标成收费

	plain := Manifest{Name: "zz_gate_plain"}
	if !NeedsLicense(plain) {
		t.Fatal("前提：目录标了收费时 NeedsLicense 为真（列表 / 启用按钮用）")
	}
	if RuntimePaid(plain) || !Licensed(plain) {
		t.Fatal("清单没标收费的插件，运行时不该因为目录的标记被停掉")
	}
	if RuntimePaid(Manifest{Name: "alipay", RequiresLicense: true}) {
		t.Fatal("内置免费名单里的插件永远不算收费")
	}
	if !RuntimePaid(Manifest{Name: "zz_gate_x", RequiresLicense: true}) {
		t.Fatal("清单标了收费的就是收费")
	}
	// 没注册的名字：不由这道闸管
	if !licensedByName("zz_gate_not_registered") {
		t.Fatal("没注册的名字不该被闸拦（交给各处「插件不存在」的判断）")
	}
}

// 注册商、邮箱服务商授权不可用时也只挡新单（复查 smart-2，和开通类 Q71 一样），说法要写明已有的照常。
func TestNewOnlyGateCoversRegistrarAndMail(t *testing.T) {
	for _, c := range []struct {
		typ     Type
		newOnly bool
		short   string
		long    string
	}{
		{TypeProvisioner, true, "授权不可用，已暂停新开通", "已开通的实例照常"},
		{TypeRegistrar, true, "授权不可用，已暂停新注册和转入", "已有域名照常续费"},
		{TypeMailProvider, true, "授权不可用，已暂停新开通", "已开通的邮箱照常续费"},
		{TypePayment, false, "授权不可用，已停用", "已停用"},
	} {
		m := Manifest{Name: "zz_" + string(c.typ), Type: c.typ, RequiresLicense: true}
		if NewOnlyGate(m) != c.newOnly || SuspendedShort(m) != c.short {
			t.Errorf("%s：只挡新单=%v 短说法=%q", c.typ, NewOnlyGate(m), SuspendedShort(m))
		}
		if got := SuspendedReasonOf(m); !strings.Contains(got, c.long) {
			t.Errorf("%s：后台说法 %q 应写明 %q", c.typ, got, c.long)
		}
	}
}
