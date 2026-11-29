package order_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype/zeronull"

	postgresPkg "Printf/backend_template/pkg/postgres"
)

// ---- 基础冒烟测试 (无身份, 应返回 OrderUserIdentityMissing) ----

func TestOrderService_AdminListOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.AdminListOrderReq{}
	resp, codeOut := s.AdminListOrder(ctx, c, req)
	if resp == nil {
		t.Fatalf("AdminListOrder resp is nil")
	}
	if codeOut != code.OrderSuccess {
		t.Errorf("AdminListOrder expected OrderSuccess got %d", codeOut)
	}
}

func TestOrderService_AdminGetOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.AdminGetOrderReq{Id: 0}
	_, codeOut := s.AdminGetOrder(ctx, c, req)
	if codeOut != code.OrderNotFound {
		t.Errorf("AdminGetOrder(id=0) expected OrderNotFound got %d", codeOut)
	}
}

func TestOrderService_AdminUpdateOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.AdminUpdateOrderReq{Id: 0}
	_, codeOut := s.AdminUpdateOrder(ctx, c, req)
	if codeOut != code.OrderNotFound {
		t.Errorf("AdminUpdateOrder expected OrderNotFound got %d", codeOut)
	}
}

func TestOrderService_AdminCancelOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.AdminCancelOrderReq{Id: 0}
	_, codeOut := s.AdminCancelOrder(ctx, c, req)
	if codeOut != code.OrderNotFound {
		t.Errorf("AdminCancelOrder expected OrderNotFound got %d", codeOut)
	}
}

func TestOrderService_ListOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.ListOrderReq{}
	_, codeOut := s.ListOrder(ctx, c, req)
	// 没有用户身份注入, 期望返回身份缺失
	if codeOut != code.OrderUserIdentityMissing {
		t.Errorf("ListOrder w/o identity expected OrderUserIdentityMissing got %d", codeOut)
	}
}

func TestOrderService_GetOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.GetOrderReq{}
	_, codeOut := s.GetOrder(ctx, c, req)
	if codeOut != code.OrderUserIdentityMissing {
		t.Errorf("GetOrder w/o identity expected OrderUserIdentityMissing got %d", codeOut)
	}
}

func TestOrderService_CreateOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.CreateOrderReq{}
	_, codeOut := s.CreateOrder(ctx, c, req)
	if codeOut != code.OrderUserIdentityMissing {
		t.Errorf("CreateOrder w/o identity expected OrderUserIdentityMissing got %d", codeOut)
	}
}

func TestOrderService_CancelOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.CancelOrderReq{}
	_, codeOut := s.CancelOrder(ctx, c, req)
	if codeOut != code.OrderUserIdentityMissing {
		t.Errorf("CancelOrder w/o identity expected OrderUserIdentityMissing got %d", codeOut)
	}
}

func TestOrderService_PayOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &order.PayOrderReq{}
	_, codeOut := s.PayOrder(ctx, c, req)
	if codeOut != code.OrderUserIdentityMissing {
		t.Errorf("PayOrder w/o identity expected OrderUserIdentityMissing got %d", codeOut)
	}
}

// ---- 端到端测试 (走 OrderRepo 真实 DB, 不走 service 的 middleware 鉴权) ----

// TestOrderService_E2E_CreatePayCancel
//
// 受 service 层依赖 middleware.GetUserIDFromClaims 提取身份的限制, 单测中无法模拟 JWT;
// 这里直接通过 repo 接口 + service 中的辅助函数验证完整业务链路:
//   - generateOrderNo 生成唯一订单号
//   - 金额计算 (money.MulInt/money.SubFloor0)
//   - CreateOrderWithItems 在事务中插入
//   - MarkPaid / MarkCancelled 状态机
func TestOrderService_E2E_CreatePayCancel(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	ts := time.Now().UnixNano()

	// --- 1) seed tenant + product ---
	tenantID, productID, cleanup := seedTenantAndProduct(ctx, t, ts)
	defer cleanup()

	// --- 2) 模拟 CreateOrder 内部逻辑 ---
	r := repo.NewOrderRepo()
	unitPrice := "50.0000"
	subtotal := money.MulInt(unitPrice, 2)
	if subtotal != "100.00" {
		t.Errorf("money.MulInt(50, 2) expected 100.00 got %s", subtotal)
	}
	payable := money.SubFloor0(subtotal, "10.00")
	if payable != "90.00" {
		t.Errorf("money.SubFloor0(100, 10) expected 90.00 got %s", payable)
	}

	orderNo := generateOrderNo(tenantID)
	ord := &entity.Order{
		TenantId:       tenantID,
		OrderNo:        orderNo,
		Type:           "new",
		Status:         0,
		TotalAmount:    subtotal,
		DiscountAmount: "10.00",
		PayableAmount:  payable,
		PaidAmount:     "0.00",
		ExpiresAt:      types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute)),
	}
	items := []*entity.OrderItem{{
		ProductId:       productID,
		ProductName:     "Seed Product",
		SpecsSnapshot:   map[string]any{"cpu": 2},
		PricingSnapshot: map[string]any{"plan": "test"},
		Quantity:        2,
		UnitPrice:       unitPrice,
		Amount:          subtotal,
		Type:            "new",
		BillingType:     "prepaid",
		BillingCycle:    zeronull.Text("monthly"),
	}}
	if !r.CreateOrderWithItems(ctx, ord, items) {
		t.Fatalf("CreateOrderWithItems failed")
	}
	if ord.Id == 0 {
		t.Fatalf("expected order id to be filled in")
	}
	defer hardDeleteOrderRowFromService(ctx, ord.Id)

	// --- 3) 验证 items inserted ---
	wi := r.FindOrderWithItems(ctx, ord.Id)
	if wi == nil || len(wi.Items) != 1 {
		t.Fatalf("expected 1 item, got %v", wi)
	}
	if wi.Items[0].Amount != "100.00" {
		t.Errorf("item amount expected 100.00 got %s", wi.Items[0].Amount)
	}

	// --- 4) MarkPaid ---
	if !r.MarkPaid(ctx, ord.Id, "balance", payable) {
		t.Errorf("MarkPaid failed")
	}
	got := r.FindByID(ctx, ord.Id)
	if got == nil || got.Status != 1 {
		t.Errorf("expected status=1 (paid), got %+v", got)
	}
	if string(got.PaymentMethod) != "balance" {
		t.Errorf("payment_method expected 'balance' got %q", got.PaymentMethod)
	}

	// --- 5) MarkCancelled 应失败 (已支付) ---
	if r.MarkCancelled(ctx, ord.Id) {
		t.Errorf("MarkCancelled on paid order should fail")
	}

	// --- 6) 二次 MarkPaid 应失败 ---
	if r.MarkPaid(ctx, ord.Id, "balance", payable) {
		t.Errorf("second MarkPaid should fail")
	}

	// --- 7) 单独建一个待支付订单, 验证 CancelOrder 状态机 ---
	cancelOrd := &entity.Order{
		TenantId:       tenantID,
		OrderNo:        generateOrderNo(tenantID) + "_C",
		Type:           "new",
		Status:         0,
		TotalAmount:    "10.00",
		DiscountAmount: "0.00",
		PayableAmount:  "10.00",
		PaidAmount:     "0.00",
		ExpiresAt:      types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute)),
	}
	cancelItems := []*entity.OrderItem{{
		ProductId: productID, ProductName: "X",
		SpecsSnapshot: map[string]any{}, PricingSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: "10.0000", Amount: "10.00",
		Type: "new", BillingType: "prepaid",
	}}
	if !r.CreateOrderWithItems(ctx, cancelOrd, cancelItems) {
		t.Fatalf("CreateOrderWithItems for cancel test failed")
	}
	defer hardDeleteOrderRowFromService(ctx, cancelOrd.Id)
	if !r.MarkCancelled(ctx, cancelOrd.Id) {
		t.Errorf("MarkCancelled on pending order should succeed")
	}
	got2 := r.FindByID(ctx, cancelOrd.Id)
	if got2 == nil || got2.Status != 2 {
		t.Errorf("expected status=2 (cancelled), got %+v", got2)
	}

	// --- 8) ListOrder by tenant ---
	resp, ok := r.FindByTenantId(ctx, tenantID, 1, 50)
	if !ok || resp == nil || resp.Count < 2 {
		t.Errorf("FindByTenantId expected >=2 orders, got %+v", resp)
	}
}

// seedTenantAndProduct 创建测试需要的 tenant + product, 返回清理函数
func seedTenantAndProduct(ctx context.Context, t *testing.T, ts int64) (tenantID int64, productID int64, cleanup func()) {
	t.Helper()

	// user
	username := fmt.Sprintf("seed_order_svc_user_%d", ts)
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		username,
	).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	// tenant
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
		userID, fmt.Sprintf("Seed Order Svc Tenant %d", ts),
	).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	// resource type
	crtCode := fmt.Sprintf("seed_order_svc_crt_%d", ts)
	var crtID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		 VALUES ($1, 'Seed CRT', 'seed', 0, 1) RETURNING id`,
		crtCode,
	).Scan(&crtID); err != nil {
		t.Fatalf("seed crt: %v", err)
	}
	// product category
	catCode := fmt.Sprintf("seed_order_svc_cat_%d", ts)
	var catID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO product_categories (parent_id, name, code, sort_order, status)
		 VALUES (NULL, 'Seed Cat', $1, 0, 1) RETURNING id`,
		catCode,
	).Scan(&catID); err != nil {
		t.Fatalf("seed cat: %v", err)
	}
	// product
	prodCode := fmt.Sprintf("seed_order_svc_prod_%d", ts)
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO products
		 (category_id, resource_type_id, name, code, billing_types, setup_fee,
		  min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($1, $2, 'Seed Product', $3, $4::jsonb, '0', 1, 999, true, 0, 1) RETURNING id`,
		catID, crtID, prodCode, `["prepaid"]`,
	).Scan(&productID); err != nil {
		t.Fatalf("seed product: %v", err)
	}

	cleanup = func() {
		hardDeleteFromService(ctx, "products", "id = $1", productID)
		hardDeleteFromService(ctx, "product_categories", "id = $1", catID)
		hardDeleteFromService(ctx, "cloud_resource_types", "id = $1", crtID)
		hardDeleteFromService(ctx, "tenants", "id = $1", tenantID)
		hardDeleteFromService(ctx, "users", "id = $1", userID)
	}
	return
}

func hardDeleteOrderRowFromService(ctx context.Context, id int64) {
	hardDeleteFromService(ctx, "orders", "id = $1", id)
}

func hardDeleteFromService(ctx context.Context, table string, where string, args ...any) {
	db := pgq.Delete(table).Where(pgq.Expr(where, args...))
	_ = postgresPkg.HardDelete(globals.DB.Pool, ctx, db)
}
