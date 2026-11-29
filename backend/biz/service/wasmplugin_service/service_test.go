package wasmplugin_service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

func buildExample(t *testing.T) []byte {
	out := filepath.Join(t.TempDir(), "fakepay.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "../../../docs/examples/wasm-plugin-go")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("skip: build example wasm failed: %v %s", err, b)
	}
	b, _ := os.ReadFile(out)
	return b
}

// 上传安装 → 列表 → 停用/启用 → 删除（真库 + local 环境允许未签名）。
func TestInstallEnableRemove(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	if !LocalDev() {
		t.Skip("需要 APP_PROJECT_ENV=local（未签名安装）")
	}
	ctx := context.Background()
	wasm := buildExample(t)
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM wasm_plugins WHERE slug = 'fakepay_wasm'`)
	plugin.Unregister("fakepay_wasm")

	if _, err := Install(ctx, []byte("not wasm"), "", "upload"); err == nil {
		t.Fatal("非 wasm 应失败")
	}
	row, err := Install(ctx, wasm, "", "upload")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	defer func() { _ = Remove(ctx, row.Id) }()
	if row.Slug != "fakepay_wasm" || row.Version != "1.0.0" || !plugin.IsExternal("fakepay_wasm") {
		t.Fatalf("row=%+v registered=%v", row, plugin.IsExternal("fakepay_wasm"))
	}
	if _, err := os.Stat(filepath.Join(Dir(), filepath.Base(row.Path))); err != nil {
		t.Fatalf("file missing: %v", err)
	}
	// 同名再装 = 升级（这里版本相同），id 不变
	row2, err := Install(ctx, wasm, "", "upload")
	if err != nil || row2.Id != row.Id {
		t.Fatalf("reinstall: %+v %v", row2, err)
	}
	items, err := List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ok bool
	for _, it := range items {
		if it.Slug == "fakepay_wasm" && it.Registered && !it.Signed && len(it.HostAllow) == 2 && it.Source == "upload" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("list: %+v", items)
	}
	// 通过注册表拿到的插件能真的跑：create + kv 落库
	p, _ := plugin.Get("fakepay_wasm")
	_ = globals.PluginManager // 可能为 nil：configOf 会回空配置 → 插件报「商户号未配置」
	if _, err := p.(plugin.PaymentPlugin).CreatePayment(ctx, plugin.PaymentRequest{OutTradeNo: "T1", Amount: "1.00"}); err == nil {
		t.Fatal("没配商户号应报错（证明 config 下发链路通）")
	}
	if err := SetEnabled(ctx, row.Id, false); err != nil || plugin.IsExternal("fakepay_wasm") {
		t.Fatalf("disable: %v", err)
	}
	if err := SetEnabled(ctx, row.Id, true); err != nil || !plugin.IsExternal("fakepay_wasm") {
		t.Fatalf("enable: %v", err)
	}
	if err := Remove(ctx, row.Id); err != nil || plugin.IsExternal("fakepay_wasm") {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(Dir(), filepath.Base(row.Path))); !os.IsNotExist(err) {
		t.Fatal("file should be removed")
	}
}
