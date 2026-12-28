package catalog

// 真库测试：目录页的二级分类导航——一级分类按子树计数、只有子分类有货的一级分类也露出、
// 停用的一级分类连同子分类一起藏起来。数据库不可用时跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"

	"github.com/bytedance/sonic"
)

func TestBuildOverview_TwoLevelCategories(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var cleanups []func()
	defer func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}()

	cat := func(name string, parent any, status int, badge, desc string) int64 {
		var id int64
		code := fmt.Sprintf("ov_%s_%d", name, ts)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, badge, description, status, sort_order)
			VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, 0) RETURNING id`, parent, code, code, badge, desc, status).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("ov_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	sellable := func(name string, categoryID int64) {
		var pid int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
			 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
			 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, '["monthly"]'::jsonb, 0, 1, 99, true, 1) RETURNING id`,
			categoryID, rtID, fmt.Sprintf("ov_%s_%d", name, ts)).Scan(&pid); err != nil {
			t.Fatalf("seed product: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
		var planID int64
		if err := pool.QueryRow(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
			 VALUES ($1, 'ov', 'prepaid', 'monthly', 9, 'CNY', 10, 1) RETURNING id`, pid).Scan(&planID); err != nil {
			t.Fatalf("seed plan: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE id = $1`, planID) })
	}

	top := cat("top", nil, 1, "", "")                  // 自身没有直属商品，只靠子分类露出
	child := cat("child", top, 1, "不限流", "双线 BGP，低延迟") // 商品挂在这里
	empty := cat("empty", top, 1, "", "")              // 没货的子分类不露出
	off := cat("off", nil, 2, "", "")                  // 停用的一级
	offChild := cat("offchild", off, 1, "", "")        // 上级停用：整组藏起来
	migrated := cat("mig", nil, 1, "", "迁移自 魔方财务 3.7.6")
	sellable("p1", child)
	sellable("p2", offChild)
	sellable("p3", migrated)

	testsupport.OneConn(t) // 官网首页不登录就能打开：查商品时不能再去取第二条数据库连接（#124 base-04）
	out, errCode := buildOverview(ctx)
	if errCode != 0 {
		t.Fatalf("buildOverview: code %d", errCode)
	}
	idx := map[int64]int{}
	for i, c := range out.Categories {
		idx[c.Id] = i
	}
	ti, ok := idx[top]
	if !ok {
		t.Fatal("只有子分类有货的一级分类应露出")
	}
	if c := out.Categories[ti]; c.ParentId != 0 || c.Count != 1 {
		t.Fatalf("top = %+v", c)
	}
	ci, ok := idx[child]
	if !ok || ci != ti+1 {
		t.Fatalf("子分类应紧跟在一级分类后面: top@%d child@%d", ti, ci)
	}
	if c := out.Categories[ci]; c.ParentId != top || c.Count != 1 || c.Badge != "不限流" || c.Description != "双线 BGP，低延迟" {
		t.Fatalf("child = %+v", c)
	}
	// 接口字段是平铺的（嵌入的 NavCategory 不能变成一层嵌套对象）
	var flat map[string]any
	if b, err := sonic.Marshal(out.Categories[ci]); err != nil || sonic.Unmarshal(b, &flat) != nil ||
		flat["parent_id"] == nil || flat["badge"] != "不限流" || flat["tagline"] == nil || flat["count"] == nil {
		t.Fatalf("category json = %v (%v)", flat, err)
	}
	for _, id := range []int64{empty, off, offChild} {
		if _, hit := idx[id]; hit {
			t.Fatalf("分类 %d 不应露出", id)
		}
	}
	if c := out.Categories[idx[migrated]]; c.Description != "" {
		t.Fatalf("迁移来源备注不该当副标题: %+v", c)
	}
}
