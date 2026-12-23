package specrules

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL），连不上时跳过。
func TestPreparePurchase_DropsInactive(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var crtID, productID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		VALUES ($1, 'Seed CRT', 'seed', 0, 1) RETURNING id`, fmt.Sprintf("specrules_%d", ts)).Scan(&crtID); err != nil {
		t.Skipf("skip: create cloud_resource_type failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crtID)
	var catID int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, sort_order, status)
		VALUES (NULL, 'Seed Cat', $1, 0, 1) RETURNING id`, fmt.Sprintf("specrules_%d", ts)).Scan(&catID); err != nil {
		t.Skipf("skip: insert category failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID)
	if err := pool.QueryRow(ctx, `INSERT INTO products
		 (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($3, $1, 'specrules', $2, '["prepaid"]'::jsonb, 0, 1, 10, true, 0, 1) RETURNING id`,
		crtID, fmt.Sprintf("specrules_%d", ts), catID).Scan(&productID); err != nil {
		t.Skipf("skip: insert product failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, productID)
	for _, row := range []struct{ code, dep string }{
		{"line_id", ""}, {"bw", `{"line_id":"1"}`}, {"bw_l2", `{"line_id":"2"}`},
	} {
		var dep any
		if row.dep != "" {
			dep = row.dep
		}
		if _, err := pool.Exec(ctx, `INSERT INTO spec_templates (product_id, name, code, input_type, required, sort_order, status, depends_on, created_at, updated_at)
			VALUES ($1, '带宽', $2, 'select', false, 0, 1, $3::jsonb, NOW(), NOW())`, productID, row.code, dep); err != nil {
			t.Fatalf("seed spec %s: %v", row.code, err)
		}
	}
	defer pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, productID)

	// 选了 2 号线路：bw（条件 line_id=1）不生效，bw_l2 生效；没条件的 line_id 永远生效
	specs := map[string]any{"line_id": 2, "bw": "5", "bw_l2": "50"}
	if rc := PreparePurchase(ctx, productID, 0, specs); rc != code.Success {
		t.Fatalf("code=%d", rc)
	}
	if _, has := specs["bw"]; has || len(specs) != 2 {
		t.Fatalf("specs = %v", specs)
	}
	// 没提交的条件规格不管；条件键根本没选时按不满足处理
	specs = map[string]any{"bw": "5"}
	if rc := PreparePurchase(ctx, productID, 0, specs); rc != code.Success || len(specs) != 0 {
		t.Fatalf("line_id 没选时 bw 应视为不满足：code=%d specs=%v", rc, specs)
	}
}
