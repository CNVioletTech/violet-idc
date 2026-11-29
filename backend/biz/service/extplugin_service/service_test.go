package extplugin_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/extplugin/extplugintest"
	"Printf/backend_template/pkg/plugin"
)

// 登记 → 列表 → 刷新 → 停用 → 删除，走真库（连不上跳过）。
func TestAddRefreshRemove(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM external_plugins WHERE slug = 'fakepay'`)
	plugin.Unregister("fakepay")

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
	// 内置插件名不能被外部顶掉
	fake.Manifest["name"] = "alipay"
	if _, err := Add(ctx, srv.URL, "s3cret-0123456789"); err == nil {
		t.Fatal("内置名应被拒")
	}
}
