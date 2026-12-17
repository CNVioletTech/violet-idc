package plugin

// 插件市场标了收费、插件清单里没写 requires_license 的第三方插件（复查 smart-4）：
// 运行时闸门只信清单（plugin.RuntimePaid），授权不可用时它照常在跑；插件管理页以前按市场口径
// （plugin.NeedsLicense）标 license_blocked，接口同时回 enabled=true、license_blocked=true，
// 页面显示「授权不可用，已停用」、顶上横幅也把它列进「已停用」，其实它照常在用。
// 现在 license_blocked 和运行时一个口径；开关关着、没有授权开不了的，照旧标出来让开关置灰。

import (
	"context"
	"net/http"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/license"
	pkgplugin "Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

type marketPaidPlugin struct {
	name string
	paid bool // 清单里的 RequiresLicense
}

func (p marketPaidPlugin) Manifest() pkgplugin.Manifest {
	return pkgplugin.Manifest{Name: p.name, Type: "t_mkt", Title: p.name, RequiresLicense: p.paid}
}

type marketStore map[string]pkgplugin.State

func (s marketStore) LoadAll(context.Context) (map[string]pkgplugin.State, error) { return s, nil }
func (s marketStore) Save(_ context.Context, st pkgplugin.State) error {
	s[st.Name] = st
	return nil
}

func TestListPlugins_LicenseBlockedFollowsRuntimeGate(t *testing.T) {
	const (
		onMkt  = "t_mkt_on"   // 市场标收费、清单没标，开着
		offMkt = "t_mkt_off"  // 市场标收费、清单没标，关着（用过）
		onMf   = "t_mkt_mfon" // 清单就标了收费，开着
	)
	for _, p := range []marketPaidPlugin{{onMkt, false}, {offMkt, false}, {onMf, true}} {
		if !pkgplugin.Replace(p) {
			t.Fatalf("register %s failed", p.name)
		}
		name := p.name
		t.Cleanup(func() { pkgplugin.Unregister(name) })
	}
	prevLookup := pkgplugin.PaidLookup
	pkgplugin.PaidLookup = func(slug string) (bool, bool) {
		switch slug {
		case onMkt, offMkt, onMf:
			return true, true
		}
		return false, false
	}
	t.Cleanup(func() { pkgplugin.PaidLookup = prevLookup })

	m, err := pkgplugin.NewManager(context.Background(), marketStore{
		onMkt:  {Name: onMkt, Enabled: true},
		offMkt: {Name: offMkt, Enabled: false, Config: map[string]string{"k": "v"}},
		onMf:   {Name: onMf, Enabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	prevPM := globals.PluginManager
	globals.PluginManager = m
	t.Cleanup(func() { globals.PluginManager = prevPM; license.SetStatusForTest(nil); license.SetGlobal(nil) })
	license.SetGlobal(nil)
	license.SetStatusForTest(&license.Status{State: license.StateUnavailable, Message: "授权不可用"})

	r := route.NewEngine(hconfig.NewOptions(nil))
	r.GET("/api/v1/admin/plugins", ListPlugins)
	w := ut.PerformRequest(r, http.MethodGet, "/api/v1/admin/plugins?type=t_mkt", nil)
	var out struct {
		Data struct {
			List []struct {
				Name           string `json:"name"`
				Enabled        bool   `json:"enabled"`
				SwitchedOn     bool   `json:"switched_on"`
				LicenseBlocked bool   `json:"license_blocked"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(w.Result().Body(), &out); err != nil {
		t.Fatalf("%v: %s", err, w.Result().Body())
	}
	type st struct{ enabled, switchedOn, blocked bool }
	got := map[string]st{}
	for _, p := range out.Data.List {
		got[p.Name] = st{p.Enabled, p.SwitchedOn, p.LicenseBlocked}
	}

	// 运行时照常在跑（清单没标收费），页面不能说它「已停用」
	if g, ok := got[onMkt]; !ok || !g.enabled || !g.switchedOn || g.blocked {
		t.Errorf("%s：清单没标收费、运行时照常生效，应 enabled=true、license_blocked=false，得到 %+v（列出=%v）", onMkt, g, ok)
	}
	// 关着、没有授权开不了：照旧标出来，开关置灰（allowToggle 按市场口径拒启用）
	if g, ok := got[offMkt]; !ok || g.enabled || g.switchedOn || !g.blocked {
		t.Errorf("%s：关着、没授权开不了，应 license_blocked=true，得到 %+v（列出=%v）", offMkt, g, ok)
	}
	// 清单就标了收费的：运行时真被挡，照旧标「已停用」
	if g, ok := got[onMf]; !ok || g.enabled || !g.switchedOn || !g.blocked {
		t.Errorf("%s：清单标了收费、运行时被挡，应 enabled=false、license_blocked=true，得到 %+v（列出=%v）", onMf, g, ok)
	}
}
