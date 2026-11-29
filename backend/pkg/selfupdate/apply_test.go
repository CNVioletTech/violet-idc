package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makePkg 造一个 .tar.gz 升级包。
func makePkg(t *testing.T, dir string, files map[string]struct {
	content string
	mode    int64
}) string {
	t.Helper()
	path := filepath.Join(dir, "pkg.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, spec := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: name, Mode: spec.mode, Size: int64(len(spec.content)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(spec.content)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return path
}

type file = struct {
	content string
	mode    int64
}

// 正常升级：备份保留、新版本就位。
func TestApplyReplacesAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "smart")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := makePkg(t, dir, map[string]file{
		"smart":     {"#!/bin/sh\necho new\n", 0o755},
		"README.md": {"说明", 0o644}, // 非可执行文件应被忽略
	})

	orig := smokeTest
	smokeTest = func(string) error { return nil }
	defer func() { smokeTest = orig }()

	backup, err := Apply(pkg, target)
	if err != nil {
		t.Fatalf("升级失败: %v", err)
	}
	got, _ := os.ReadFile(target)
	if !strings.Contains(string(got), "new") {
		t.Errorf("目标文件没换成新版本: %q", got)
	}
	old, err := os.ReadFile(backup)
	if err != nil {
		t.Fatalf("备份不存在: %v", err)
	}
	if !strings.Contains(string(old), "old") {
		t.Errorf("备份内容不对: %q", old)
	}
	// 新版本起不来时要能退回去
	if err := Rollback(backup, target); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	got2, _ := os.ReadFile(target)
	if !strings.Contains(string(got2), "old") {
		t.Errorf("回滚后应是旧版本: %q", got2)
	}
}

// 自检失败时，正在运行的程序绝对不能被动过。
func TestApplyKeepsCurrentWhenSmokeFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "smart")
	os.WriteFile(target, []byte("原始程序"), 0o755)
	pkg := makePkg(t, dir, map[string]file{"smart": {"新程序", 0o755}})

	orig := smokeTest
	smokeTest = func(string) error { return fmt.Errorf("exec format error") }
	defer func() { smokeTest = orig }()

	if _, err := Apply(pkg, target); err == nil {
		t.Fatal("自检失败竟然还是升级了")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "原始程序" {
		t.Fatalf("自检失败后当前程序被改动了: %q", got)
	}
}

// 路径穿越：包里写 ../../etc/x 不能落到目标目录外面。
func TestApplyRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "smart")
	os.WriteFile(target, []byte("原始"), 0o755)
	pkg := makePkg(t, dir, map[string]file{
		"../../../../tmp/evil-selfupdate-probe": {"恶意", 0o755},
	})
	orig := smokeTest
	smokeTest = func(string) error { return nil }
	defer func() { smokeTest = orig }()

	// basename 化之后它会变成一个普通候选文件，
	// 关键是**不能写到 /tmp**
	_, _ = Apply(pkg, target)
	if _, err := os.Stat("/tmp/evil-selfupdate-probe"); err == nil {
		os.Remove("/tmp/evil-selfupdate-probe")
		t.Fatal("路径穿越成功了：文件被写到了目标目录之外")
	}
}

func TestApplyRejectsPackageWithoutExecutable(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "smart")
	os.WriteFile(target, []byte("原始"), 0o755)
	pkg := makePkg(t, dir, map[string]file{"README.md": {"只有文档", 0o644}})
	if _, err := Apply(pkg, target); err == nil {
		t.Fatal("没有可执行文件的包竟然通过了")
	}
}

// 多个可执行文件且都不叫已知名字时，宁可失败也不要瞎猜。
func TestApplyRefusesAmbiguousPackage(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "smart")
	os.WriteFile(target, []byte("原始"), 0o755)
	pkg := makePkg(t, dir, map[string]file{
		"tool-a": {"a", 0o755}, "tool-b": {"b", 0o755},
	})
	_, err := Apply(pkg, target)
	if err == nil || !strings.Contains(err.Error(), "无法判断") {
		t.Fatalf("应拒绝有歧义的包，实际: %v", err)
	}
}

// 下载后哈希不符必须拒绝——这是防调包和防半截文件的唯一手段。
func TestDownloadRejectsBadHash(t *testing.T) {
	body := []byte("这是升级包内容")
	// 用 TLS 服务：升级包下载已强制 https（明文链路上中间人可以整包替换）
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := NewDownloader()
	d.client = srv.Client() // 信任 httptest 的自签证书
	// 这个用例测的是哈希/协议校验，不是验签。构建里没内置发布公钥时
	// 非 local 会直接拒绝下载（fail-closed），所以这里按 local 跑。
	// 验签本身的三条路径见 verify_test.go。
	d.LocalDev = true

	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])

	// 正确哈希：通过
	p, err := d.Download(context.Background(),
		&Info{URL: srv.URL, SHA256: good, Version: "1.0.0"}, dir)
	if err != nil {
		t.Fatalf("正确哈希竟然失败: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("下载的文件不存在")
	}

	// 错误哈希：拒绝，且不留半截文件
	_, err = d.Download(context.Background(),
		&Info{URL: srv.URL, SHA256: strings.Repeat("a", 64), Version: "1.0.1"}, dir)
	if err == nil {
		t.Fatal("哈希不符竟然通过了")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".partial") {
			t.Errorf("校验失败后残留了半截文件: %s", e.Name())
		}
	}

	// 没给哈希：直接拒绝下载
	if _, err := d.Download(context.Background(),
		&Info{URL: srv.URL, Version: "1.0.2"}, dir); err == nil {
		t.Fatal("未提供哈希竟然允许下载")
	}

	// 明文 http 地址：直接拒绝（哈希再对也没用，元数据本身就可能被换过）
	if _, err := d.Download(context.Background(),
		&Info{URL: "http://127.0.0.1:1/pkg", SHA256: good, Version: "1.0.3"}, dir); err == nil {
		t.Fatal("http 下载地址竟然通过了")
	}
}

// 更新服务器地址必须是 https：明文链路上的元数据（url + sha256）可被整段替换。
func TestCheckRejectsPlainHTTP(t *testing.T) {
	c := NewChecker("http://127.0.0.1:1", "smart", "stable", "1.0.0")
	if _, err := c.Check(context.Background()); err == nil {
		t.Fatal("明文 http 更新服务器竟然通过了")
	}
}

// dev 版本不参与升级检查。
func TestCheckSkipsDevVersion(t *testing.T) {
	c := NewChecker("http://127.0.0.1:1", "smart", "stable", "dev")
	info, err := c.Check(context.Background())
	if err != nil {
		t.Fatalf("dev 版本不该报错: %v", err)
	}
	if info.HasUpdate {
		t.Error("dev 版本不该提示有更新")
	}
}

func TestPruneBackups(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "smart")
	if err := os.WriteFile(target, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"smart.bak-20260101-010101",
		"smart.bak-20260102-010101",
		"smart.bak-20260103-010101",
		"smart.bak-20260104-010101",
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 同目录下不相关的文件不能被误删
	other := filepath.Join(dir, "smart.conf")
	if err := os.WriteFile(other, []byte("conf"), 0o600); err != nil {
		t.Fatal(err)
	}

	removed := PruneBackups(target, 2)
	if len(removed) != 2 {
		t.Fatalf("应删掉 2 个，实际 %v", removed)
	}
	// 删的必须是最旧的两个（文件名里的时间戳定长零填充，字典序即时间序）
	for _, gone := range names[:2] {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s 应该被删掉", gone)
		}
	}
	for _, kept := range names[2:] {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s 应该保留: %v", kept, err)
		}
	}
	for _, keep := range []string{target, other} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s 不该被动: %v", keep, err)
		}
	}
	// 再跑一次：份数已经达标，什么都不该删
	if again := PruneBackups(target, 2); len(again) != 0 {
		t.Errorf("幂等：第二次不该再删, got %v", again)
	}
	// keep=0 视作 1，且永远不会把最后一份也删掉
	if r := PruneBackups(target, 0); len(r) != 1 {
		t.Errorf("keep=0 应按 1 处理，删掉 1 个, got %v", r)
	}
}
