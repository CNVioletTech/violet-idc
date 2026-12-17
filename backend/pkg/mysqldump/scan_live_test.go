//go:build dumplive

package mysqldump

// 对真实备份做一次全量扫描（只统计，不打印任何行值）：
//
//	DUMP_PATH=/path/backup.sql.tar.gz DUMP_SKIP='_log,run_croning' \
//	  go test -tags dumplive -run TestScanLiveDump -v -count=1 ./pkg/mysqldump/
//
// 输出：表数、每表行数、跳过的字节、耗时——用来验证解析器对宝塔/mysqldump 真实产物的兼容性与吞吐。

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestScanLiveDump(t *testing.T) {
	path := os.Getenv("DUMP_PATH")
	if path == "" {
		t.Skip("DUMP_PATH 未设置")
	}
	skipPats := strings.Split(os.Getenv("DUMP_SKIP"), ",")
	rc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	rows := map[string]int64{}
	skipped := map[string]int64{}
	start := time.Now()
	st, err := Parse(rc, Options{
		OnTable: func(tb *Table) bool {
			for _, p := range skipPats {
				if p != "" && strings.Contains(tb.Name, p) {
					return false
				}
			}
			return true
		},
		OnRow:     func(r *Record) error { rows[r.Table.Name]++; return nil },
		OnSkipped: func(table string, n int64) { skipped[table] += n },
	})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	el := time.Since(start)
	names := make([]string, 0, len(rows))
	for n := range rows {
		names = append(names, n)
	}
	sort.Strings(names)
	t.Logf("tables=%d rows=%d bytes=%.1fMB skipBytes=%.1fMB elapsed=%s (%.0f MB/s)",
		st.Tables, st.Rows, float64(st.Bytes)/1048576, float64(st.SkipBytes)/1048576, el, float64(st.Bytes)/1048576/el.Seconds())
	for _, n := range names {
		if rows[n] > 0 {
			t.Logf("  %-60s %8d", n, rows[n])
		}
	}
	for n, b := range skipped {
		t.Logf("  skipped %-52s %8.1f MB", n, float64(b)/1048576)
	}
	fmt.Println()
}
