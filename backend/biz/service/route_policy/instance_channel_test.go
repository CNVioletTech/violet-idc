package route_policy

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 变配闸门 / 升降配弹窗读的是含已删除的商品（2.6.0.0）：商品删了实例还在，线路锁定的规格照样要锁。
// 下单、可售范围仍用 LoadProductChannel（已删除的读不到）。
func TestLoadInstanceProductChannel_IncludesDeleted(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var rt, cat, prod int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("v26p_rprt_%d", ts)).Scan(&rt); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status) VALUES ($1, $1, 1) RETURNING id`,
		fmt.Sprintf("v26p_rpcat_%d", ts)).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity,
			max_purchase_quantity, auto_provision, status, deleted_at)
		VALUES ($1, $2, $3, $3, '{}'::jsonb, '0', 1, 9, false, 1, NOW()) RETURNING id`, cat, rt, fmt.Sprintf("v26p_rp_%d", ts)).Scan(&prod); err != nil {
		t.Fatal(err)
	}
	defer func() {
		pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, prod)
		pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
	}()
	if pc, err := LoadProductChannel(ctx, prod); err != nil || pc != nil {
		t.Fatalf("LoadProductChannel 对已删除商品应读不到：%v %v", pc, err)
	}
	pc, err := LoadInstanceProductChannel(ctx, prod)
	if err != nil || pc == nil || pc.ProductID != prod || pc.Provisioner != "manual" {
		t.Fatalf("LoadInstanceProductChannel 应读到已删除商品：%+v %v", pc, err)
	}
	locked, err := LockedSpecs(ctx, prod)
	if err != nil || locked == nil || len(locked) != 0 {
		t.Fatalf("没勾线路的商品锁定规格应是空数组：%v %v", locked, err)
	}
}
