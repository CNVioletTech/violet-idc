package delivery_service

// #100 第 4 项（#40 调研第四节第 2 条）：列上游位置、列上游镜像、导入镜像，对已保存且启用的接入点用开通链路缓存的
// 那一份插件实例（和 probeSaved 一样），不再每次新建副本新登录一次。魔方云这类「新登录可能顶掉旧令牌」的上游，
// 少一次新登录就少一次把开通用的令牌顶掉的机会。接入点停用（缓存里没有实例）时照旧新建副本。

import (
	"context"
	"sync/atomic"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// catFake 有登录态的假插件：每个实例第一次调上游（列位置 / 列镜像）时「登录」一次，之后复用令牌。
type catFake struct {
	sessFake
}

var catLogins atomic.Int64

const catFakeName = "rvcatfake"

func (p *catFake) login() {
	if p.loggedIn.CompareAndSwap(false, true) {
		catLogins.Add(1)
	}
}
func (p *catFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypeProvisioner, Title: "cat", Version: "0",
		ProductParamSchema: []plugin.ConfigField{{Key: "region", Label: "区域", Type: plugin.FieldSelect, Remote: true, Placement: plugin.PlacementZone}}}
}
func (p *catFake) WithConfig(map[string]string) plugin.Plugin {
	return &catFake{sessFake{name: p.name}}
}
func (p *catFake) Options(context.Context, string, map[string]string) ([]plugin.Option, error) {
	p.login()
	return []plugin.Option{{Value: "1", Label: "香港"}}, nil
}
func (p *catFake) ListImages(context.Context, map[string]string) ([]plugin.UpstreamImage, error) {
	p.login()
	return []plugin.UpstreamImage{{ID: "101", Name: "Debian 12 x64"}}, nil
}

func init() { plugin.Register(&catFake{sessFake{name: catFakeName}}) }

func TestCatalogCallsReuseCachedSession(t *testing.T) {
	f := setup(t)
	enableFake(t, f, catFakeName)
	ep := f.endpoint(catFakeName, "cat", map[string]string{"base_url": "https://127.0.0.1:8443"})

	before := catLogins.Load()
	for i := 0; i < 2; i++ {
		if r, fl := UpstreamLocations(f.ctx, ep, "region", nil); fl != nil || len(r.List) != 1 {
			t.Fatalf("列上游位置: %+v %+v", r, fl)
		}
		if list, fl := PreviewUpstreamImages(f.ctx, ep); fl != nil || len(list) != 1 {
			t.Fatalf("列上游镜像: %+v %+v", list, fl)
		}
	}
	if got := catLogins.Load() - before; got != 1 {
		t.Fatalf("两次列位置 + 两次列镜像应只登录 1 次（用开通链路缓存的实例），得到 %d 次", got)
	}
	inst, err := globals.ProvisionerForEndpoint(f.ctx, catFakeName, ep)
	if err != nil {
		t.Fatal(err)
	}
	if !inst.(*catFake).loggedIn.Load() {
		t.Fatal("列位置、列镜像用的应是开通链路缓存的那个实例（它已登录过）")
	}

	// 接入点停用：缓存里没有实例，照旧新建副本（新登录一次）
	if _, err := globals.DB.Pool.Exec(f.ctx, `UPDATE provisioner_endpoints SET enabled = false WHERE id = $1`, ep); err != nil {
		t.Fatal(err)
	}
	before = catLogins.Load()
	if r, fl := UpstreamLocations(f.ctx, ep, "region", nil); fl != nil || len(r.List) != 1 {
		t.Fatalf("停用后列上游位置: %+v %+v", r, fl)
	}
	if got := catLogins.Load() - before; got != 1 {
		t.Fatalf("停用的接入点应新建副本列位置（登录 1 次），得到 %d 次", got)
	}
}
