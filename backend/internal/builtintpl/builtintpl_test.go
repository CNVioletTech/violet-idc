package builtintpl

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Printf/backend_template/pkg/templatepkg"

	"github.com/bytedance/sonic"
)

// TestEmbeddedManifests 内置模板的清单必须自洽：scope 在白名单内、入口文件真的存在。
// 这三条错了只会在启动时打一行 WARN，站点静悄悄少一套模板——留个测试当门闩。
func TestEmbeddedManifests(t *testing.T) {
	found := 0
	err := fs.WalkDir(assets, assetsRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "template.json" {
			return err
		}
		found++
		dir := strings.TrimSuffix(p, "/template.json")
		raw, err := assets.ReadFile(p)
		if err != nil {
			t.Fatalf("读取 %s: %v", p, err)
		}
		var mf templatepkg.Manifest
		if err := sonic.Unmarshal(raw, &mf); err != nil {
			t.Fatalf("%s 解析失败: %v", p, err)
		}
		if !templatepkg.ValidScopes[mf.Scope] {
			t.Errorf("%s scope=%q 不在 ValidScopes 内", p, mf.Scope)
		}
		// 目录结构必须是 assets/<scope>/<key>，否则安装出来的 asset_path 与磁盘对不上
		if want := assetsRoot + "/" + mf.Scope + "/" + mf.Key; dir != want {
			t.Errorf("%s 目录应为 %s，实际 %s", p, want, dir)
		}
		entry := mf.Entry
		if entry == "" {
			entry = "index.html"
		}
		if _, err := assets.ReadFile(dir + "/" + entry); err != nil {
			t.Errorf("%s 入口文件 %s 不存在", p, entry)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历内置模板失败: %v", err)
	}
	if found == 0 {
		t.Fatal("一套内置模板都没有：embed 路径写错了？")
	}
}

// TestWriteTreeReplaces 重装时必须先清空目录：上个版本删掉的文件不能留在磁盘上。
func TestWriteTreeReplaces(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "shop", "default")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dest, "stale.html")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeTree(assetsRoot+"/shop/default", dest); err != nil {
		t.Fatalf("writeTree: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("旧文件 stale.html 应被清掉，err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "index.html")); err != nil {
		t.Errorf("入口文件未写出: %v", err)
	}
}

// TestDefaultShopTemplate_FixedSingleQuantity 官网默认商店模板：商品页去掉数量输入框、下单和加车固定 1；
// 购物车列头改叫「期数」而不是「数量」（#124 webc1-01 e）。
func TestDefaultShopTemplate_FixedSingleQuantity(t *testing.T) {
	prodRaw, err := assets.ReadFile(assetsRoot + "/shop/default/product.html")
	if err != nil {
		t.Fatalf("读取 product.html: %v", err)
	}
	prod := string(prodRaw)
	for _, bad := range []string{`id="qty"`, `id="qtyShow"`, `data-i18n="product.qty"`} {
		if strings.Contains(prod, bad) {
			t.Errorf("product.html 不应再包含 %s", bad)
		}
	}
	if strings.Count(prod, "quantity: 1") < 3 {
		t.Errorf("product.html 试算/下单/加车应固定 quantity: 1，实际出现 %d 次", strings.Count(prod, "quantity: 1"))
	}

	cartRaw, err := assets.ReadFile(assetsRoot + "/shop/default/cart.html")
	if err != nil {
		t.Fatalf("读取 cart.html: %v", err)
	}
	cart := string(cartRaw)
	if strings.Contains(cart, `data-i18n="product.qty"`) {
		t.Errorf("cart.html 列头不应再使用 product.qty（数量）")
	}
	if !strings.Contains(cart, "期数") {
		t.Errorf("cart.html 列头应改叫「期数」")
	}
}
