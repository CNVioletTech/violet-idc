package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// TestServiceInstance_Seed 写入 1 user + 1 tenant + 1 product + 3 service_instances
// 状态分别为 active / suspended / expired
func TestServiceInstance_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()

	// 1) seed user
	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission) VALUES ($1, $2, 1, 2) RETURNING id`,
		fmt.Sprintf("si_seed_user_%d", ts), "hash:disabled",
	).Scan(&userID); err != nil {
		t.Skipf("seed user failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID) }()

	// 2) seed tenant
	var tenantID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		userID, fmt.Sprintf("si_seed_tenant_%d", ts),
	).Scan(&tenantID); err != nil {
		t.Skipf("seed tenant failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID) }()

	// 3) seed product_category
	var categoryID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, status, sort_order)
		 VALUES ($1, $2, 1, 0) RETURNING id`,
		fmt.Sprintf("si_seed_cat_%d", ts), fmt.Sprintf("si_seed_cat_%d", ts),
	).Scan(&categoryID); err != nil {
		t.Skipf("seed product_category failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, categoryID) }()

	// 4) seed cloud_resource_type
	var resourceTypeID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (name, code, provisioner_type, status)
		 VALUES ($1, $2, 'noop', 1) RETURNING id`,
		fmt.Sprintf("si_seed_rt_%d", ts), fmt.Sprintf("si_seed_rt_%d", ts),
	).Scan(&resourceTypeID); err != nil {
		t.Skipf("seed cloud_resource_type failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, resourceTypeID) }()

	// 5) seed product
	var productID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
		 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, 0, 1, 999, true, 1) RETURNING id`,
		categoryID, resourceTypeID, "si_seed_product", fmt.Sprintf("si_seed_p_%d", ts),
		`["prepaid"]`, `["monthly"]`,
	).Scan(&productID); err != nil {
		t.Skipf("seed product failed: %v", err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, productID) }()

	// 6) seed 3 service_instances
	now := time.Now()
	expireFuture := now.AddDate(0, 1, 0)
	expirePast := now.AddDate(0, -1, 0)
	statuses := []struct {
		name     string
		status   int16
		expireAt time.Time
	}{
		{name: "seed-active", status: ServiceInstanceStatusActive, expireAt: expireFuture},
		{name: "seed-suspended", status: ServiceInstanceStatusSuspended, expireAt: expireFuture},
		{name: "seed-expired", status: ServiceInstanceStatusExpired, expireAt: expirePast},
	}
	insertedIDs := make([]int64, 0, len(statuses))
	for _, s := range statuses {
		var id int64
		err := pool.QueryRow(ctx,
			`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
			 current_price, auto_renew, purchased_at, expires_at, next_billing_at)
			 VALUES ($1, $2, $3, $4::jsonb, $5, 'prepaid', 'monthly', '9.99', false, $6, $7, $7) RETURNING id`,
			tenantID, productID, s.name, `{"cpu":2,"ram":4}`, s.status, now, s.expireAt,
		).Scan(&id)
		if err != nil {
			t.Fatalf("seed service_instance %s failed: %v", s.name, err)
		}
		insertedIDs = append(insertedIDs, id)
		t.Logf("seed service_instance id=%d name=%s status=%d", id, s.name, s.status)
	}
	defer func() {
		for _, id := range insertedIDs {
			_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, id)
		}
	}()

	// 7) 验证：通过 repo 列表（按 tenant_id 过滤）至少能查到 3 条
	r := NewServiceInstanceRepo()
	tid := tenantID
	resp := r.ListServiceInstance(ctx, &ServiceInstanceFindListReq{
		Page: 1, Limit: 50, TenantId: &tid,
	}, false)
	if resp == nil {
		t.Fatalf("ListServiceInstance returned nil")
	}
	if resp.Count < 3 {
		t.Fatalf("expected count >= 3, got %d", resp.Count)
	}
	t.Logf("seed list count=%d (expected >=3)", resp.Count)

	// 8) 按 status 过滤验证
	for _, s := range statuses {
		st := int32(s.status)
		got := r.ListServiceInstance(ctx, &ServiceInstanceFindListReq{
			Page: 1, Limit: 50, TenantId: &tid, Status: &st,
		}, false)
		if got == nil || got.Count < 1 {
			t.Fatalf("status %d expected at least 1 row, got %v", s.status, got)
		}
	}
}
