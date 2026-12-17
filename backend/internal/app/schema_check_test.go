package app

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
)

// 启动查表（主人 Q72）不能误报：用 smart migrate 建好的库对着同一份迁移清单（FullMigrationEntities）查，一张都不缺。
// 需要 APP_DATABASE_URL 指向跑过 smart migrate 的测试库；连不上就跳过。
func TestStartupSchemaCheckNoFalseAlarm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	t.Cleanup(func() { globals.SetMissingTablesForTest(nil) })
	missing, err := globals.CheckSchema(context.Background(), globals.DB.Pool, FullMigrationEntities())
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Fatalf("迁移过的库不该报缺表（清单和迁移器对表名的理解要一致）: %v", missing)
	}
}
