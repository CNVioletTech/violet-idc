package coupon_policy

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestCategoryInScope(t *testing.T) {
	cases := []struct {
		name    string
		scope   []int64
		cat     int64
		lineage []int64
		want    bool
	}{
		{"直属分类命中", []int64{5}, 5, []int64{5, 1}, true},
		{"选了一级分类，子分类商品适用", []int64{1}, 5, []int64{5, 1}, true},
		{"选了子分类，兄弟分类不适用", []int64{6}, 5, []int64{5, 1}, false},
		{"祖先链查不出来时退回只比直属分类", []int64{1}, 5, nil, false},
		{"都不沾", []int64{9}, 5, []int64{5, 1}, false},
	}
	for _, c := range cases {
		if got := categoryInScope(c.scope, c.cat, c.lineage); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

// 真库：适用分类选一级分类，挂在子分类下的商品能用券；选别的分类不能用。
func TestCheckScope_ParentCategoryCoversChildren(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if dbUnavailable() {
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
	cat := func(name string, parent any) int64 {
		var id int64
		code := fmt.Sprintf("cp_scope_%s_%d", name, ts)
		if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status) VALUES ($1, $2, $2, 1) RETURNING id`,
			parent, code).Scan(&id); err != nil {
			t.Skipf("seed category: %v", err)
		}
		cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, id) })
		return id
	}
	root := cat("root", nil)
	child := cat("child", root)
	other := cat("other", nil)
	var rtID, pid int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`,
		fmt.Sprintf("cp_scope_rt_%d", ts)).Scan(&rtID); err != nil {
		t.Skipf("seed resource type: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID) })
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee,
		 min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		 VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 0, 1, 9, true, 1) RETURNING id`,
		child, rtID, fmt.Sprintf("cp_scope_p_%d", ts)).Scan(&pid); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	cleanups = append(cleanups, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })

	tpl := func(cats ...int64) *entity.CouponTemplate {
		return &entity.CouponTemplate{ApplicableCategories: map[string]any{"ids": cats}}
	}
	if rc := checkScope(ctx, tpl(root), pid); rc != code.CouponSuccess {
		t.Fatalf("一级分类券用在子分类商品上: got %d", rc)
	}
	if rc := checkScope(ctx, tpl(child), pid); rc != code.CouponSuccess {
		t.Fatalf("子分类券: got %d", rc)
	}
	if rc := checkScope(ctx, tpl(other), pid); rc != code.CouponInvalidForOrder {
		t.Fatalf("别的分类的券: got %d", rc)
	}
}
