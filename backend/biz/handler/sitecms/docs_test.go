package sitecms

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 文档接口按文件名读取磁盘文件，是典型的路径穿越高发点：
// 若校验不严，攻击者可用 ../../.env 之类读走配置里的数据库密码与 JWT 密钥。
func TestSafeDocPathRejectsTraversal(t *testing.T) {
	bad := []string{
		"../.env",
		"../../etc/passwd",
		"..\\..\\windows\\win.ini",
		"/etc/passwd",
		"docs/../../secret.md",
		"sub/dir.md",  // 不允许带目录
		"",            // 空
		"config.yaml", // 非白名单后缀
		"script.sh",
		"a.md/../../b", // 混合
	}
	for _, name := range bad {
		if _, ok := safeDocPath(name); ok {
			t.Fatalf("非法文档名未被拒绝: %q", name)
		}
	}
}

func TestSafeDocPathAcceptsPlainNames(t *testing.T) {
	for _, name := range []string{"architecture.md", "site-cms.md", "swagger.json"} {
		p, ok := safeDocPath(name)
		if !ok {
			t.Fatalf("合法文档名被拒: %q", name)
		}
		if filepath.Base(p) != name {
			t.Fatalf("解析出的路径与文件名不符: %q -> %q", name, p)
		}
	}
}

// 白名单只放行 .md/.json：文档目录里若混入其它文件不应被读出
func TestSafeDocPathExtensionWhitelist(t *testing.T) {
	if _, ok := safeDocPath("finance_reconcile.sql"); ok {
		t.Fatal(".sql 不在白名单内，却被放行")
	}
}

// 目录列表只返回 .md，且能正确读到仓库里的真实文档
func TestDocsDirContainsMarkdown(t *testing.T) {
	dir := docsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("跳过：读取 %s 失败（可能不在仓库根运行）: %v", dir, err)
	}
	var md int
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			md++
		}
	}
	if md == 0 {
		t.Fatalf("%s 下未找到任何 Markdown 文档", dir)
	}
}
