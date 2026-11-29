package sitecms

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
)

// 真库测试：升级清理只删与旧出厂值一模一样的演示内容，改过的原样保留；可以反复执行。
// 数据库不可用时跳过。
func TestCleanupLegacyDemoContent(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	db := globals.DB.Pool
	b := defaultBanners[0]
	const keepTitle = "云上安全运营，挡在业务之外（运营改过）"

	// 一条出厂原样的轮播、一条只改了标题的
	for _, title := range []string{b.Title, keepTitle} {
		if _, err := db.Exec(ctx, `INSERT INTO site_banners (label, title, "describe", btn_text, btn_link, theme, image_url, sort, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 99, 1, NOW(), NOW())`, b.Label, title, b.Desc, b.Btn, b.Link, b.Theme, b.Media); err != nil {
			t.Skipf("seed banner: %v", err)
		}
	}
	defer db.Exec(ctx, `DELETE FROM site_banners WHERE title = $1`, keepTitle)
	// 一个出厂原样的解决方案；已存在（唯一键冲突）就用现成的
	s := legacySolutions[2]
	_, _ = db.Exec(ctx, `INSERT INTO site_solutions (solution_key, name, title, description, points, sort, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, 99, 1, NOW(), NOW()) ON CONFLICT (solution_key) DO NOTHING`, s.Key, s.Name, s.Title, s.Desc, s.Points)
	// 出厂原样的数据指标块；已存在就不动它（可能是运营改过的）
	_, _ = db.Exec(ctx, `INSERT INTO site_blocks (block_key, name, payload, scope, sort, status, created_at, updated_at)
		VALUES ('stats', '数据指标', $1::jsonb, 'home', 1, 1, NOW(), NOW()) ON CONFLICT (scope, block_key) DO NOTHING`, legacySectionBlocks[1].Payload)

	count := func(sql string, args ...any) (n int) {
		if err := db.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	CleanupLegacyDemoContent(ctx, db)
	CleanupLegacyDemoContent(ctx, db) // 再跑一遍不该出事

	if n := count(`SELECT COUNT(*) FROM site_banners WHERE title = $1`, b.Title); n != 0 {
		t.Errorf("出厂原样的轮播应被清掉，还剩 %d 条", n)
	}
	if n := count(`SELECT COUNT(*) FROM site_banners WHERE title = $1`, keepTitle); n != 1 {
		t.Errorf("改过标题的轮播必须保留，现在有 %d 条", n)
	}
	if n := count(`SELECT COUNT(*) FROM site_solutions WHERE solution_key = $1 AND name = $2 AND description = $3`, s.Key, s.Name, s.Desc); n != 0 {
		t.Errorf("出厂原样的解决方案应被清掉，还剩 %d 条", n)
	}
	if n := count(`SELECT COUNT(*) FROM site_blocks WHERE scope = 'home' AND block_key = 'stats' AND payload = $1::jsonb`, legacySectionBlocks[1].Payload); n != 0 {
		t.Errorf("出厂原样的数据指标应被清掉，还剩 %d 条", n)
	}
}
