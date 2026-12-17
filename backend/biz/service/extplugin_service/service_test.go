package extplugin_service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/extplugin/extplugintest"
	"Printf/backend_template/pkg/plugin"
)

// builtinName 测试自己注册的一个「内置」插件的名字，用来测「内置插件名不能被外部插件顶掉」。
//
// 以前这里用的是 alipay：可这个测试包没引入 plugins/payment，alipay 根本没注册，Add 不会按内置名拒绝；
// 库里恰好有上次留下的 external_plugins.slug='alipay' 行时，Add 撞唯一键失败，断言碰巧过了，
// 登记成功的那行又不删，下一次还是脏库——干净库上必挂、脏库上假过（第二轮复查 r2smart-2）。
// 现在自己注册一个内置插件、自己清登记行，不靠库里有什么。
const builtinName = "extplugin_test_builtin"

type builtinStub struct{}

func (builtinStub) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: builtinName, Type: plugin.TypePayment, Title: "测试用内置插件", Version: "1.0.0"}
}

var registerBuiltinOnce sync.Once

// 这个测试登记过的 slug：开跑前清一遍（上次中途挂掉留下的），跑完再清一遍。
func cleanExternalRows(ctx context.Context) {
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM external_plugins WHERE slug IN ('fakepay', $1)`, builtinName)
	plugin.Unregister("fakepay")
	plugin.Unregister(builtinName)
}

// 登记 → 列表 → 刷新 → 停用 → 删除，走真库（连不上跳过）。
func TestAddRefreshRemove(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	registerBuiltinOnce.Do(func() { plugin.Register(builtinStub{}) })
	cleanExternalRows(ctx)
	defer cleanExternalRows(ctx)

	fake, srv := extplugintest.New("s3cret-0123456789")
	defer srv.Close()

	if _, err := Add(ctx, srv.URL, "wrong-0123456789"); err == nil {
		t.Fatal("错误密钥应登记失败")
	}
	row, err := Add(ctx, srv.URL, "s3cret-0123456789")
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM external_plugins WHERE id = $1`, row.Id)
	defer plugin.Unregister("fakepay")
	if row.Slug != "fakepay" || row.Version != "1.0.0" || !plugin.IsExternal("fakepay") {
		t.Fatalf("row = %+v registered=%v", row, plugin.IsExternal("fakepay"))
	}
	if _, err := Add(ctx, srv.URL, "s3cret-0123456789"); err == nil {
		t.Fatal("重复登记应失败")
	}
	items, err := List(ctx)
	if err != nil || len(items) == 0 {
		t.Fatalf("list: %v %d", err, len(items))
	}
	var found bool
	for _, it := range items {
		if it.Slug == "fakepay" && it.Registered && it.Health == "online" && len(it.Capabilities) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("list item wrong: %+v", items)
	}
	// 远端升版本 → 刷新后清单版本跟着走
	fake.Manifest["version"] = "1.1.0"
	mf, err := Refresh(ctx, row.Id)
	if err != nil || mf.Version != "1.1.0" {
		t.Fatalf("refresh: %+v %v", mf, err)
	}
	if p, _ := plugin.Get("fakepay"); p.Manifest().Version != "1.1.0" {
		t.Fatalf("registry not replaced: %s", p.Manifest().Version)
	}
	// 远端换了标识 → 拒绝
	fake.Manifest["name"] = "otherpay"
	if _, err := Refresh(ctx, row.Id); err == nil {
		t.Fatal("标识变了应拒绝")
	}
	fake.Manifest["name"] = "fakepay"
	if err := SetEnabled(ctx, row.Id, false); err != nil || plugin.IsExternal("fakepay") {
		t.Fatalf("disable: %v", err)
	}
	if err := SetEnabled(ctx, row.Id, true); err != nil || !plugin.IsExternal("fakepay") {
		t.Fatalf("enable: %v", err)
	}
	if st, err := Health(ctx, row.Id); err != nil || st != "online" {
		t.Fatalf("health: %s %v", st, err)
	}
	if err := Remove(ctx, row.Id); err != nil || plugin.IsExternal("fakepay") {
		t.Fatalf("remove: %v", err)
	}
	// 内置插件名不能被外部顶掉：库里没有同名登记行（开头清过），拒绝只能是因为撞了内置名，不能是撞唯一键
	fake.Manifest["name"] = builtinName
	_, err = Add(ctx, srv.URL, "s3cret-0123456789")
	var e *Error
	if err == nil || !errors.As(err, &e) || e.Code != code.ExtPluginNameTaken || !strings.Contains(err.Error(), "内置插件") {
		t.Fatalf("和内置插件同名应按「内置插件」拒绝，得到 %v", err)
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM external_plugins WHERE slug = $1`, builtinName).Scan(&n); err != nil || n != 0 {
		t.Fatalf("被拒的登记不该落库：%d 行 %v", n, err)
	}
	if p, ok := plugin.Get(builtinName); !ok || plugin.IsExternal(builtinName) || p.Manifest().Title != "测试用内置插件" {
		t.Fatalf("内置插件被外部插件顶掉了")
	}
}
