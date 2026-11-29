package demo_service

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
)

// TestListsDoNotOverlap 同一张表不能既保留又清空。
func TestListsDoNotOverlap(t *testing.T) {
	for _, w := range wipeTables {
		if keepTables[w] {
			t.Errorf("表 %s 同时出现在 keepTables 和 wipeTables 里", w)
		}
	}
	seen := map[string]bool{}
	for _, w := range wipeTables {
		if seen[w] {
			t.Errorf("wipeTables 里 %s 重复了", w)
		}
		seen[w] = true
	}
	if keepTables["migrations"] != true {
		t.Error("migrations 必须保留，清掉等于毁库")
	}
}

// TestWipeListIsForeignKeyComplete 用真实库结构验证清理清单是完整的。
//
// ResetDemoData 用一条不带 CASCADE 的 TRUNCATE 清掉全部目标表。不加 CASCADE
// 是有意的（加了会把引用这些表的**配置表**一起清空），代价是：只要有一张
// 清单之外的表引用了清单里的表，这条语句就会报错、整个重置失败。
//
// 那种失败只会在演示站凌晨 4 点的日志里出现，没人看得到。所以在这里提前验：
// 在事务里真的执行一次 TRUNCATE，然后回滚 —— 库结构被完整校验，数据一行不动。
//
// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL），连不上时跳过。
func TestWipeListIsForeignKeyComplete(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()

	present, err := publicTables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var targets []string
	for _, tb := range wipeTables {
		if present[tb] {
			targets = append(targets, tb)
		}
	}
	if len(targets) == 0 {
		t.Skip("skip: 库里没有任何目标表")
	}

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 回滚：这个测试跑在共享开发库上，绝不能真的清空数据。
	defer func() { _ = tx.Rollback(ctx) }()

	stmt := "TRUNCATE TABLE " + strings.Join(quoteAll(targets), ", ") + " RESTART IDENTITY"
	if _, err := tx.Exec(ctx, stmt); err != nil {
		t.Fatalf("TRUNCATE 失败，说明 wipeTables 不完整（把报错里点名的表补进去）：%v", err)
	}
	t.Logf("清理清单完整：%d 张表可一次 TRUNCATE，无外键悬挂", len(targets))
}

// TestEveryTableIsClassified 库里每张表都该有归属，避免演示数据悄悄堆积。
// 只报告不失败：新表在归类之前不该让 CI 红。
func TestEveryTableIsClassified(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	present, err := publicTables(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for tb := range present {
		if !keepTables[tb] && !contains(wipeTables, tb) {
			missing = append(missing, tb)
		}
	}
	if len(missing) > 0 {
		t.Logf("以下 %d 张表未归类，演示站重置时不会被清理：%s", len(missing), strings.Join(missing, ", "))
	}
}
