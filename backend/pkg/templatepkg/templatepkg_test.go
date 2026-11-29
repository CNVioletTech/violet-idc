package templatepkg

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodManifest = `{"key":"tech-blue","scope":"home","name":"科技蓝","version":"1.0.0","entry":"index.html"}`

// buildZip 用给定条目构造一个内存 zip
func buildZip(t *testing.T, files map[string]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	return zr
}

func TestInspectAcceptsValidPackage(t *testing.T) {
	zr := buildZip(t, map[string]string{
		"template.json": goodManifest,
		"index.html":    "<h1>hi</h1>",
		"assets/a.css":  "body{}",
	})
	mf, root, err := Inspect(zr, 1<<20)
	if err != nil {
		t.Fatalf("合法包被拒: %v", err)
	}
	if mf.Key != "tech-blue" || mf.Scope != "home" || root != "" {
		t.Fatalf("清单解析错误: %+v root=%q", mf, root)
	}
}

// 打包时常见的单层根目录应被自动剥离
func TestInspectStripsSingleRootDir(t *testing.T) {
	zr := buildZip(t, map[string]string{
		"tech-blue/template.json": goodManifest,
		"tech-blue/index.html":    "<h1>hi</h1>",
	})
	mf, root, err := Inspect(zr, 1<<20)
	if err != nil {
		t.Fatalf("带根目录的包被拒: %v", err)
	}
	if root != "tech-blue" || mf.Key != "tech-blue" {
		t.Fatalf("根目录未正确识别: root=%q", root)
	}
}

/* ==================== 攻击面 ==================== */

// zip-slip：条目试图写到目标目录之外。这是该功能最危险的漏洞——
// 成功即可覆盖系统文件（二进制/cron）导致 RCE。
func TestRejectsZipSlip(t *testing.T) {
	for _, evil := range []string{
		"../../../../etc/cron.d/pwned.txt",
		"..\\..\\windows\\system32\\evil.txt",
		"/etc/passwd.txt",
	} {
		zr := buildZip(t, map[string]string{
			"template.json": goodManifest,
			"index.html":    "x",
			evil:            "pwned",
		})
		_, _, err := Inspect(zr, 1<<20)
		if err == nil {
			t.Fatalf("目录穿越条目未被拦截: %s", evil)
		}
		if !errors.Is(err, ErrUnsafePath) && !errors.Is(err, ErrUnsafeType) {
			t.Fatalf("拦截了但错误类型不对 (%s): %v", evil, err)
		}
	}
}

// 可执行/脚本类型必须拒绝，避免被其它中间件当作可执行文件处理
func TestRejectsDangerousFileTypes(t *testing.T) {
	for _, bad := range []string{"shell.php", "a.jsp", "run.sh", "lib.so", "app.exe"} {
		zr := buildZip(t, map[string]string{
			"template.json": goodManifest,
			"index.html":    "x",
			bad:             "evil",
		})
		if _, _, err := Inspect(zr, 1<<20); !errors.Is(err, ErrUnsafeType) {
			t.Fatalf("危险类型未被拦截: %s (err=%v)", bad, err)
		}
	}
}

func TestRejectsMissingOrBadManifest(t *testing.T) {
	// 缺清单
	zr := buildZip(t, map[string]string{"index.html": "x"})
	if _, _, err := Inspect(zr, 1<<20); !errors.Is(err, ErrNoManifest) {
		t.Fatalf("缺少清单未被拦截: %v", err)
	}
	// 清单非法 JSON
	zr = buildZip(t, map[string]string{"template.json": "{oops", "index.html": "x"})
	if _, _, err := Inspect(zr, 1<<20); !errors.Is(err, ErrBadManifest) {
		t.Fatalf("非法清单未被拦截: %v", err)
	}
	// scope 非法
	zr = buildZip(t, map[string]string{
		"template.json": `{"key":"k","name":"n","scope":"evil"}`, "index.html": "x"})
	if _, _, err := Inspect(zr, 1<<20); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("非法 scope 未被拦截: %v", err)
	}
}

// zip 炸弹：解压总量超限必须拒绝
func TestRejectsOversizePackage(t *testing.T) {
	zr := buildZip(t, map[string]string{
		"template.json": goodManifest,
		"big.txt":       strings.Repeat("A", 4096),
	})
	if _, _, err := Inspect(zr, 1024); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("超大包未被拦截: %v", err)
	}
}

/* ==================== 解压 ==================== */

func TestExtractWritesOnlyInsideDest(t *testing.T) {
	dest := t.TempDir()
	zr := buildZip(t, map[string]string{
		"template.json": goodManifest,
		"index.html":    "<h1>hi</h1>",
		"assets/a.css":  "body{color:red}",
	})
	mf, root, err := Inspect(zr, 1<<20)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if err := Extract(zr, dest, root, 1<<20); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "index.html")); err != nil || !strings.Contains(string(b), "hi") {
		t.Fatalf("入口文件未正确写出: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "assets", "a.css")); err != nil {
		t.Fatalf("子目录资源未写出: %v", err)
	}
	if mf.Entry != "index.html" {
		t.Fatalf("entry 默认值错误: %s", mf.Entry)
	}
}

// 纵深防御：即使调用方跳过 Inspect 直接 Extract，恶意条目也不能落盘
func TestExtractIndependentlyBlocksTraversal(t *testing.T) {
	dest := t.TempDir()
	outside := filepath.Join(filepath.Dir(dest), "escaped.txt")
	_ = os.Remove(outside)

	zr := buildZip(t, map[string]string{
		"template.json":  goodManifest,
		"../escaped.txt": "pwned",
	})
	if err := Extract(zr, dest, "", 1<<20); err == nil {
		t.Fatal("Extract 未独立拦截目录穿越")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("文件被写到了目标目录之外")
	}
}
