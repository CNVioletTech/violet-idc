package product_service

// 分类不可见（被删 / 停用 / 上级停用）的口径：和控制台目录（BuildCategoryNav）一致。
// 需要真实数据库，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestCategoryHidden(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	n := 0
	cat := func(parent any, status int, deleted bool) int64 {
		t.Helper()
		n++
		var id int64
		code := fmt.Sprintf("ch_%d_%d", ts, n)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status, sort_order, deleted_at)
			VALUES ($1, $2, $2, $3, 0, CASE WHEN $4 THEN NOW() END) RETURNING id`, parent, code, status, deleted).Scan(&id); err != nil {
			t.Fatalf("seed category: %v", err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	on := cat(nil, 1, false)
	off := cat(nil, 2, false)
	gone := cat(nil, 1, true)
	underOn := cat(on, 1, false)
	underOff := cat(off, 1, false)     // 自己启用、上级停用
	underGone := cat(gone, 1, false)   // 上级被删：按一级算，看得见
	offUnderGone := cat(gone, 2, true) // 自己被删
	deep := cat(underOff, 1, false)    // 隔一级的上级停用

	for _, c := range []struct {
		name string
		id   int64
		want bool
	}{
		{"没挂分类", 0, false},
		{"启用的一级", on, false},
		{"停用的一级", off, true},
		{"已删除", gone, true},
		{"不存在", -1, false}, // id<=0 当没挂分类
		{"启用的二级", underOn, false},
		{"上级停用", underOff, true},
		{"上级被删（按一级算）", underGone, false},
		{"自己被删", offUnderGone, true},
		{"隔一级的上级停用", deep, true},
	} {
		got, err := CategoryHidden(ctx, c.id)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: CategoryHidden = %v，应为 %v", c.name, got, c.want)
		}
	}
	// 行不存在（被硬删）也算看不见
	var maxID int64
	_ = pool.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 1000 FROM product_categories`).Scan(&maxID)
	if got, _ := CategoryHidden(ctx, maxID); !got {
		t.Error("分类行不存在应算看不见")
	}
}
