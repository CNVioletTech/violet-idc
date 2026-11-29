package updater

import (
	"os"
	"strings"
	"testing"
)

func TestLatestBackup(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	if latestBackup() != "" {
		t.Skip("测试二进制旁已有 .bak-* 文件")
	}
	for _, suf := range []string{".bak-20260101-000000", ".bak-20260301-120000", ".bak-20260201-000000"} {
		if err := os.WriteFile(self+suf, []byte("x"), 0o644); err != nil {
			t.Skip("测试二进制目录不可写:", err)
		}
		defer os.Remove(self + suf)
	}
	got := latestBackup()
	if !strings.HasSuffix(got, ".bak-20260301-120000") {
		t.Fatalf("应取时间戳最新的备份, got %q", got)
	}
	r := snapshotResult()
	if r.Backup != got || !r.OK {
		t.Fatalf("进程内没有升级记录时应从磁盘补齐备份并标记可回滚: %+v", r)
	}
}
