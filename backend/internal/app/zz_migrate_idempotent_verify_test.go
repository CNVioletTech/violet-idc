//go:build migrateverify

// 临时验证文件：核对自动迁移的幂等性（第二次迁移必须 0 条 DROP INDEX）。
// 用法：VERIFY_DB_URL=postgres://... go test -tags migrateverify -count=1 -run TestMigrateIdempotent -v ./internal/app
package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/jackc/pgx/v5/pgxpool"
)

type capLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *capLogger) Printf(format string, v ...interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, v...))
}

func (l *capLogger) grep(sub string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, ln := range l.lines {
		if strings.Contains(ln, sub) {
			out = append(out, strings.TrimSpace(ln))
		}
	}
	return out
}

func (l *capLogger) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = nil
}

func TestMigrateIdempotent(t *testing.T) {
	url := os.Getenv("VERIFY_DB_URL")
	if url == "" {
		t.Skip("VERIFY_DB_URL 未设置")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	ents := FullMigrationEntities()
	lg := &capLogger{}

	for pass := 1; pass <= 2; pass++ {
		lg.reset()
		if err := migrate.RunMigrationWithPool(ctx, pool, migrate.RunMigrationOptions{
			Entities: ents,
			Logger:   lg,
		}); err != nil {
			t.Fatalf("第 %d 次迁移失败: %v", pass, err)
		}
		drops := lg.grep("DROP INDEX")
		creates := lg.grep("CREATE INDEX")
		ucreates := lg.grep("CREATE UNIQUE INDEX")
		t.Logf("pass %d: DROP INDEX=%d  CREATE INDEX=%d (其中 UNIQUE=%d)", pass, len(drops), len(creates)+len(ucreates), len(ucreates))
		for _, d := range drops {
			t.Logf("  pass %d DROP: %s", pass, d)
		}
		for _, c := range creates {
			t.Logf("  pass %d CREATE: %s", pass, c)
		}
		if pass == 2 {
			if len(drops) != 0 {
				t.Errorf("第二次迁移仍有 %d 条 DROP INDEX", len(drops))
			}
			if len(creates)+len(ucreates) != 0 {
				t.Errorf("第二次迁移仍有 %d 条 CREATE INDEX", len(creates)+len(ucreates))
			}
			// 顺带看看还有没有别的抖动
			for _, ln := range lg.grep("语句 ") {
				if strings.Contains(ln, "执行成功") {
					continue
				}
				t.Logf("  pass 2 残留语句: %s", ln)
			}
		}
	}
}
