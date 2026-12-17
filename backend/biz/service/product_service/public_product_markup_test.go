package product_service

// 跟随上游商品的加价规则（products.extra.upstream_follow.markup）只给管理端看。
// 买家侧三个出口——公开商品详情 / 列表（匿名可调，开放接口复用同一 handler）、
// 客户按自己的实例取商品详情——都不能带出 extra，否则拿售价一步就能反推进货价。
// 管理端详情照旧带着，后台商品页靠它显示跟随状态。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/internal/globals"
)

func TestPublicProductHidesFollowMarkup(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	prefix := fmt.Sprintf("pubmk%d", time.Now().UnixNano())
	var cleanups []func()
	t.Cleanup(func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	})
	must := func(err error, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	var catID, rtID, pid, uid, tid, siID int64
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`,
		prefix+"_c").Scan(&catID), "seed category")
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID) })
	must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		prefix+"_rt").Scan(&rtID), "seed resource type")
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 1) RETURNING id`, catID, rtID, prefix+"_p").Scan(&pid), "seed product")
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	// 和导入 / 重新同步写进去的是同一个入口
	must(saveFollowState(ctx, pool, pid, &FollowState{
		Mode:     "follow",
		Markup:   Markup{Type: "percent", Value: "30", Rounding: "cent", Basis: BasisCost},
		SyncedAt: "2026-12-01T00:00:00+08:00",
		Snapshot: &FollowSnapshot{Name: "upstream-x", Currency: "CNY"},
	}), "save follow state")

	noMarkup := func(label string, p *product.ProductInfo) {
		t.Helper()
		if p == nil {
			t.Fatalf("%s: 没拿到商品", label)
		}
		if p.Extra == nil {
			return
		}
		b, _ := p.Extra.MarshalJSON()
		if _, ok := p.Extra.Fields[followExtraKey]; ok {
			t.Errorf("%s: 买家侧商品 extra 带出了加价规则：%s", label, string(b))
		}
	}

	// 1) 公开商品详情（匿名 / 开放接口）
	d, rc := Get().GetPublicProduct(ctx, nil, &product.GetProductReq{Id: pid})
	if d == nil {
		t.Fatalf("GetPublicProduct rc=%d", rc)
	}
	noMarkup("GET /api/v1/products/:id", d.Product)

	// 2) 公开商品列表
	name := prefix
	resp, _ := Get().ListPublicProduct(ctx, nil, &product.ListPublicProductReq{Page: 1, Limit: 10, Name: &name})
	if resp == nil || len(resp.List) != 1 {
		t.Fatalf("ListPublicProduct 应列出 1 个，得到 %+v", resp)
	}
	noMarkup("GET /api/v1/products", resp.List[0])

	// 3) 客户按自己的实例取商品详情
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, prefix+"_u").Scan(&uid), "seed user")
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, prefix+"_t").Scan(&tid), "seed tenant")
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		current_price, purchased_at, expires_at, billing_status)
		VALUES ($1, $2, 'pub-mk', '{}'::jsonb, 1, 'prepaid', 'monthly', 13, NOW(), NOW() + interval '20 days', 'normal') RETURNING id`,
		tid, pid).Scan(&siID), "seed instance")
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, siID) })
	ip, rc := Get().GetInstanceProduct(ctx, siID, tid)
	if ip == nil {
		t.Fatalf("GetInstanceProduct rc=%d", rc)
	}
	noMarkup("GET /api/v1/service-instances/:id/product", ip.ProductDetailInfo.Product)

	// 管理端照旧带着跟随状态（后台商品页要显示）
	adm, rc := Get().GetProduct(ctx, nil, &product.GetProductReq{Id: pid})
	if adm == nil {
		t.Fatalf("GetProduct rc=%d", rc)
	}
	if adm.Product == nil || adm.Product.Extra == nil || adm.Product.Extra.Fields[followExtraKey] == nil {
		t.Errorf("管理端商品详情应带跟随上游状态，得到 %+v", adm.Product)
	}
}
