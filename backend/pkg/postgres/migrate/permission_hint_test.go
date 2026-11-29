package migrate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// 没有建表权限时的提示：命令行示例用主程序注入的 psql（宝塔的不在 PATH 里，裸 psql 敲不出来）。
func TestPermissionHintUsesInjectedPsql(t *testing.T) {
	old := psqlCommand
	t.Cleanup(func() { psqlCommand = old })
	err := fmt.Errorf("初始化迁移表失败: %w", &pgconn.PgError{Code: "42501", Message: "permission denied for schema public"})

	msg := withPermissionHint(err, "smartcloud", "smartcloud").Error()
	if !strings.Contains(msg, `sudo -u postgres psql -d "smartcloud"`) {
		t.Errorf("默认应是 psql：\n%s", msg)
	}
	SetPsqlCommand("/www/server/pgsql/bin/psql")
	msg = withPermissionHint(err, "smartcloud", "smartcloud").Error()
	if !strings.Contains(msg, `sudo -u postgres /www/server/pgsql/bin/psql -d "smartcloud" -c 'GRANT USAGE, CREATE ON SCHEMA public TO "smartcloud";'`) {
		t.Errorf("没用注入的 psql：\n%s", msg)
	}
	SetPsqlCommand("  ")
	if psqlCommand != "/www/server/pgsql/bin/psql" {
		t.Errorf("空串不该覆盖: %q", psqlCommand)
	}
	// 不是权限错误原样返回
	other := fmt.Errorf("boom")
	if withPermissionHint(other, "u", "d") != other {
		t.Error("非 42501 不该改写")
	}
}
