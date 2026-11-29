package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// TestOrderRepo_Seed 在真实数据库内跑通: 1 tenant + 1 product + 3 orders (各 2 items)
//
// 使用时间戳保证 ID/订单号唯一; 测试结束后按 FK 反向顺序清理。
func TestOrderRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// Close 必须 *最后* 调用 (在所有 t.Cleanup 之后), 这里改用 t.Cleanup 让它先注册先 LIFO 末位运行
	t.Cleanup(globals.Close)

	ctx := context.Background()
	ts := time.Now().UnixNano()
	r := NewOrderRepo()

	// ------- 1) 准备依赖: user / tenant / cloud_resource_type / product_category / product -------
	username := fmt.Sprintf("seed_order_user_%d", ts)
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		username,
	).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}

	var tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
		userID, fmt.Sprintf("Seed Order Tenant %d", ts),
	).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}

	crtCode := fmt.Sprintf("seed_order_crt_%d", ts)
	var crtID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		 VALUES ($1, 'Seed CRT', 'seed', 0, 1) RETURNING id`,
		crtCode,
	).Scan(&crtID); err != nil {
		t.Fatalf("seed crt: %v", err)
	}

	catCode := fmt.Sprintf("seed_order_cat_%d", ts)
	var catID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO product_categories (parent_id, name, code, sort_order, status)
		 VALUES (NULL, 'Seed Cat', $1, 0, 1) RETURNING id`,
		catCode,
	).Scan(&catID); err != nil {
		t.Fatalf("seed cat: %v", err)
	}

	prodCode := fmt.Sprintf("seed_order_prod_%d", ts)
	var productID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO products
		 (category_id, resource_type_id, name, code, billing_types, setup_fee,
		  min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($1, $2, 'Seed Product', $3, $4::jsonb, '0', 1, 999, true, 0, 1) RETURNING id`,
		catID, crtID, prodCode, `["prepaid"]`,
	).Scan(&productID); err != nil {
		t.Fatalf("seed product: %v", err)
	}

	// 单一 cleanup 按 FK 反向顺序删除
	createdOrderIDs := make([]int64, 0, 3)
	t.Cleanup(func() {
		// orders (CASCADE 删除 order_items)
		for _, id := range createdOrderIDs {
			hardDeleteFromRepo(ctx, "orders", "id = $1", id)
		}
		hardDeleteFromRepo(ctx, "products", "id = $1", productID)
		hardDeleteFromRepo(ctx, "product_categories", "id = $1", catID)
		hardDeleteFromRepo(ctx, "cloud_resource_types", "id = $1", crtID)
		hardDeleteFromRepo(ctx, "tenants", "id = $1", tenantID)
		hardDeleteFromRepo(ctx, "users", "id = $1", userID)
	})

	// ------- 2) 写入 3 个订单 (不同状态) + 每个 2 个订单项 -------
	statuses := []int16{0, 1, 2} // pending / paid / cancelled
	orderTypes := []string{"new", "renew", "upgrade"}

	for i, status := range statuses {
		orderNo := fmt.Sprintf("SEED%d_%02d", ts, i)
		ord := &entity.Order{
			TenantId:       tenantID,
			OrderNo:        orderNo,
			Type:           orderTypes[i],
			Status:         status,
			TotalAmount:    "200.00",
			DiscountAmount: "0.00",
			PayableAmount:  "200.00",
			PaidAmount:     "0.00",
			ExpiresAt:      types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute)),
		}
		items := []*entity.OrderItem{
			{
				ProductId:       productID,
				ProductName:     "Seed Product",
				SpecsSnapshot:   map[string]any{"cpu": 2, "mem": "4Gi"},
				PricingSnapshot: map[string]any{"plan": "test"},
				Quantity:        1,
				UnitPrice:       "100.0000",
				Amount:          "100.00",
				Type:            orderTypes[i],
				BillingType:     "prepaid",
				BillingCycle:    zeronull.Text("monthly"),
			},
			{
				ProductId:       productID,
				ProductName:     "Seed Product",
				SpecsSnapshot:   map[string]any{"cpu": 4, "mem": "8Gi"},
				PricingSnapshot: map[string]any{"plan": "test"},
				Quantity:        1,
				UnitPrice:       "100.0000",
				Amount:          "100.00",
				Type:            orderTypes[i],
				BillingType:     "prepaid",
				BillingCycle:    zeronull.Text("monthly"),
			},
		}
		if !r.CreateOrderWithItems(ctx, ord, items) {
			t.Fatalf("CreateOrderWithItems failed (status=%d)", status)
		}
		if ord.Id == 0 {
			t.Fatalf("order id should be filled after Create")
		}
		createdOrderIDs = append(createdOrderIDs, ord.Id)
	}

	// ------- 3) 验证 ListOrder by tenant -------
	resp, ok := r.FindByTenantId(ctx, tenantID, 1, 50)
	if !ok || resp == nil {
		t.Fatalf("FindByTenantId returned nil")
	}
	if resp.Count < 3 {
		t.Errorf("expected >=3 orders for tenant %d, got %d", tenantID, resp.Count)
	}

	// ------- 4) 验证 FindOrderWithItems -------
	wi := r.FindOrderWithItems(ctx, createdOrderIDs[0])
	if wi == nil {
		t.Fatalf("FindOrderWithItems returned nil")
	}
	if len(wi.Items) != 2 {
		t.Errorf("expected 2 items, got %d", len(wi.Items))
	}
	if wi.Order.Status != 0 {
		t.Errorf("order[0] expected status=0, got %d", wi.Order.Status)
	}

	// ------- 5) 验证 MarkPaid 仅对 status=0 生效 -------
	if !r.MarkPaid(ctx, createdOrderIDs[0], "balance", "200.00") {
		t.Errorf("MarkPaid failed for pending order")
	}
	// 再调一次应失败 (status 已经从 0 变成 1)
	if r.MarkPaid(ctx, createdOrderIDs[0], "balance", "200.00") {
		t.Errorf("MarkPaid should fail for already-paid order")
	}
	if r.MarkPaid(ctx, createdOrderIDs[1], "balance", "200.00") {
		t.Errorf("MarkPaid should fail for paid order id=%d", createdOrderIDs[1])
	}
	if r.MarkPaid(ctx, createdOrderIDs[2], "balance", "200.00") {
		t.Errorf("MarkPaid should fail for cancelled order id=%d", createdOrderIDs[2])
	}

	// ------- 6) 验证 MarkCancelled 状态闸门 -------
	if r.MarkCancelled(ctx, createdOrderIDs[1]) {
		t.Errorf("MarkCancelled should fail for paid order")
	}
	if r.MarkCancelled(ctx, createdOrderIDs[2]) {
		t.Errorf("MarkCancelled should fail for already-cancelled order")
	}

	// ------- 7) UpdateRemarks -------
	remark := "seed-test remark"
	if !r.UpdateRemarks(ctx, createdOrderIDs[0], &remark, nil, map[string]any{"k": "v"}) {
		t.Errorf("UpdateRemarks failed")
	}
}

// hardDeleteFromRepo 直接硬删除指定行 (用于测试 cleanup, 失败仅打印日志)
func hardDeleteFromRepo(ctx context.Context, table, where string, args ...any) {
	db := pgq.Delete(table).Where(pgq.Expr(where, args...))
	_ = postgres.HardDelete(globals.DB.Pool, ctx, db)
}
