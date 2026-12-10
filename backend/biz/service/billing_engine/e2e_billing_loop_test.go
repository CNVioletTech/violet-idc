package billing_engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// TestBillingLoopE2E 端到端验证计费闭环 (architecture.md §5)：
//
//	下单 → 支付 → 自动开通(快照) → 用量上报 → 周期出账 → 自动扣费
//	→ 欠费(逾期→暂停) → 结清恢复 → 到期自动续费
//
// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL），连不上时跳过。
func TestBillingLoopE2E(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	ts := time.Now().UnixNano()

	fx := seedBillingLoop(ctx, t, ts)
	defer fx.cleanup()

	cfg := &config.BillingConfig{
		JobsEnabled:         true,
		MeteredMode:         "invoice",
		InvoiceDueDays:      7,
		GraceDays:           3,
		RetainDays:          7,
		LowBalanceThreshold: "10.00",
	}

	// ---- 1. 下单 (新购 prepaid monthly, 100.00) + 标记支付 → provisioning 开通 ----
	orderRepo := repo.NewOrderRepo()
	ord := &entity.Order{
		TenantId:       fx.tenantID,
		OrderNo:        fmt.Sprintf("E2E%d", ts),
		Type:           "new",
		Status:         0,
		TotalAmount:    "100.00",
		DiscountAmount: "0.00",
		PayableAmount:  "100.00",
		PaidAmount:     "0.00",
		ExpiresAt:      types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute)),
	}
	item := &entity.OrderItem{
		ProductId:    fx.productID,
		ProductName:  "E2E Product",
		Quantity:     1,
		UnitPrice:    "100.00",
		Amount:       "100.00",
		Type:         "new",
		BillingType:  "prepaid",
		BillingCycle: zeronull.Text("monthly"),
	}
	if !orderRepo.CreateOrderWithItems(ctx, ord, []*entity.OrderItem{item}) {
		t.Fatal("create order failed")
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM order_items WHERE order_id = $1", ord.Id)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM orders WHERE id = $1", ord.Id)
	}()
	if !orderRepo.MarkPaid(ctx, ord.Id, "balance", "100.00") {
		t.Fatal("mark paid failed")
	}
	if err := service_instance_service.ProvisionFromOrder(ctx, ord.Id); err != nil {
		t.Fatalf("provision failed: %v", err)
	}

	var siID int64
	var siStatus int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT si.id, si.status FROM service_instances si
		 JOIN order_items oi ON oi.service_instance_id = si.id
		 WHERE oi.order_id = $1`, ord.Id).Scan(&siID, &siStatus); err != nil {
		t.Fatalf("provisioned instance not found: %v", err)
	}
	if siStatus != 1 {
		t.Fatalf("instance status = %d, want 1 (active)", siStatus)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM pricing_snapshots WHERE service_instance_id = $1", siID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM usage_records WHERE service_instance_id = $1", siID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM service_instances WHERE id = $1", siID)
	}()

	var snapVer int
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(version),0) FROM pricing_snapshots WHERE service_instance_id = $1`, siID).Scan(&snapVer); err != nil || snapVer != 1 {
		t.Fatalf("pricing snapshot version = %d (err=%v), want 1", snapVer, err)
	}
	// 幂等：重复消费同一订单不应产生第二个实例
	if err := service_instance_service.ProvisionFromOrder(ctx, ord.Id); err != nil {
		t.Fatalf("re-provision failed: %v", err)
	}
	var siCount int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM service_instances WHERE tenant_id = $1`, fx.tenantID).Scan(&siCount)
	if siCount != 1 {
		t.Fatalf("instance count after duplicate provision = %d, want 1", siCount)
	}

	// ---- 2. 用量上报: cpu_hours 30 单位 (单价 0.50 → 15.00) ----
	periodEnd := time.Now().Add(-time.Hour)
	periodStart := periodEnd.Add(-time.Hour)
	for _, qty := range []string{"10.0000", "20.0000"} {
		if _, err := globals.DB.Pool.Exec(ctx,
			`INSERT INTO usage_records (service_instance_id, metric_name, metric_value, unit,
			   billing_period_start, billing_period_end, billed, source, recorded_at, created_at)
			 VALUES ($1, 'cpu_hours', $2::numeric, 'hour', $3, $4, false, 'metering_api', NOW(), NOW())`,
			siID, qty, periodStart, periodEnd); err != nil {
			t.Fatalf("insert usage: %v", err)
		}
	}

	// ---- 3. 周期出账 → invoice 15.00 + 用量置 billed ----
	runInvoiceGeneration(ctx, cfg)
	var invoiceID int64
	var invoiceTotal string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id, total_amount::numeric::text FROM invoices WHERE tenant_id = $1 AND status = 0`, fx.tenantID).
		Scan(&invoiceID, &invoiceTotal); err != nil {
		t.Fatalf("invoice not generated: %v", err)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM invoice_items WHERE invoice_id IN (SELECT id FROM invoices WHERE tenant_id = $1)", fx.tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM invoices WHERE tenant_id = $1", fx.tenantID)
	}()
	if money.Cmp(invoiceTotal, "15.00") != 0 {
		t.Fatalf("invoice total = %s, want 15.00", invoiceTotal)
	}
	var unbilled int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM usage_records WHERE service_instance_id = $1 AND billed = false`, siID).Scan(&unbilled)
	if unbilled != 0 {
		t.Fatalf("unbilled usage after generation = %d, want 0", unbilled)
	}

	// ---- 4. 自动扣费: 到期账单从余额扣款 ----
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE invoices SET due_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, invoiceID); err != nil {
		t.Fatal(err)
	}
	runInvoiceAutoPay(ctx, cfg)
	var invStatus int16
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM invoices WHERE id = $1`, invoiceID).Scan(&invStatus)
	if invStatus != 1 {
		t.Fatalf("invoice status after auto pay = %d, want 1 (paid)", invStatus)
	}
	balance := tenantBalance(ctx, fx.tenantID)
	if money.Cmp(money.Format(balance), "985.00") != 0 { // 1000 - 15
		t.Fatalf("balance after auto pay = %s, want 985.00", money.Format(balance))
	}

	// ---- 5. 欠费: 清空余额 → 新用量出账 → 扣费失败 → 逾期 → 宽限超期暂停 ----
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE asset_accounts SET balance = 0 WHERE tenant_id = $1`, fx.tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO usage_records (service_instance_id, metric_name, metric_value, unit,
		   billing_period_start, billing_period_end, billed, source, recorded_at, created_at)
		 VALUES ($1, 'cpu_hours', 40, 'hour', $2, $3, false, 'metering_api', NOW(), NOW())`,
		siID, periodStart, periodEnd); err != nil {
		t.Fatal(err)
	}
	runInvoiceGeneration(ctx, cfg)
	runInvoiceAutoPay(ctx, cfg) // 余额 0，扣费失败，账单保持 pending
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE invoices SET due_at = NOW() - INTERVAL '1 hour' WHERE tenant_id = $1 AND status = 0`, fx.tenantID); err != nil {
		t.Fatal(err)
	}
	runOverdueCheck(ctx, cfg) // 账单 0→2 逾期; 实例 billing_status=overdue
	var billingStatus string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT billing_status FROM service_instances WHERE id = $1`, siID).Scan(&billingStatus)
	if billingStatus != "overdue" {
		t.Fatalf("billing_status = %s, want overdue", billingStatus)
	}
	// 把 overdue_since 拨回宽限期之前 → 再跑状态机 → 暂停
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET extra = jsonb_set(COALESCE(extra,'{}'::jsonb), '{overdue_since}',
		                      to_jsonb((NOW() - INTERVAL '4 days')::timestamptz))
		WHERE id = $1`, siID); err != nil {
		t.Fatal(err)
	}
	runOverdueCheck(ctx, cfg)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM service_instances WHERE id = $1`, siID).Scan(&siStatus)
	if siStatus != 2 {
		t.Fatalf("instance status after grace exceeded = %d, want 2 (suspended)", siStatus)
	}

	// ---- 6. 结清恢复: 充值 → 自动扣费 → 实例恢复运行 ----
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE asset_accounts SET balance = 500 WHERE tenant_id = $1`, fx.tenantID); err != nil {
		t.Fatal(err)
	}
	runInvoiceAutoPay(ctx, cfg)
	var siBillingStatus string
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT status, billing_status FROM service_instances WHERE id = $1`, siID).Scan(&siStatus, &siBillingStatus)
	if siStatus != 1 || siBillingStatus != "normal" {
		t.Fatalf("instance after clearing = (status=%d, billing=%s), want (1, normal)", siStatus, siBillingStatus)
	}

	// ---- 7. 到期自动续费: expires_at 拨到过去 + auto_renew → 续期扣款 ----
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET auto_renew = true, billing_type = 'prepaid', billing_cycle = 'monthly',
		    current_price = 50, expires_at = NOW() - INTERVAL '1 hour'
		WHERE id = $1`, siID); err != nil {
		t.Fatal(err)
	}
	balanceBefore := tenantBalance(ctx, fx.tenantID)
	runBillingCycleCheck(ctx, cfg)
	var newExpires time.Time
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, siID).Scan(&newExpires)
	if !newExpires.After(time.Now().AddDate(0, 0, 20)) {
		t.Fatalf("expires_at not extended: %v", newExpires)
	}
	balanceAfter := tenantBalance(ctx, fx.tenantID)
	if money.Cmp(money.Format(balanceBefore.Sub(balanceAfter)), "50.00") != 0 {
		t.Fatalf("auto renew charged %s, want 50.00", money.Format(balanceBefore.Sub(balanceAfter)))
	}
}

type billingLoopFixture struct {
	userID, tenantID, accountID     int64
	crtID, catID, productID, planID int64
	pricingItemID                   int64
	cleanup                         func()
}

// seedBillingLoop 构造最小可跑通闭环的数据: 用户/租户/现金账户(1000) +
// 商品/计价方案 + cpu_hours 按量计价项(0.50/unit)
func seedBillingLoop(ctx context.Context, t *testing.T, ts int64) *billingLoopFixture {
	t.Helper()
	fx := &billingLoopFixture{}
	db := globals.DB.Pool

	must := func(name string, err error) {
		if err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	must("user", db.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		fmt.Sprintf("e2e_billing_%d", ts)).Scan(&fx.userID))
	must("tenant", db.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		fx.userID, fmt.Sprintf("E2E Billing Tenant %d", ts)).Scan(&fx.tenantID))
	must("asset_account", db.QueryRow(ctx,
		`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', 'e2e cash', 1000, 0, 1000, 0, 0, 1, 1) RETURNING id`,
		fx.tenantID).Scan(&fx.accountID))
	// 没有开通渠道的商品要写 manual：配了一个不存在 / 没启用的插件名，现在按「渠道不可用」
	// 开通失败（进重试、不激活），而这个用例要的是付款后当场激活
	must("cloud_resource_type", db.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		 VALUES ($1, 'E2E CRT', 'manual', 0, 1) RETURNING id`,
		fmt.Sprintf("e2e_crt_%d", ts)).Scan(&fx.crtID))
	must("product_category", db.QueryRow(ctx,
		`INSERT INTO product_categories (parent_id, name, code, sort_order, status)
		 VALUES (NULL, 'E2E Cat', $1, 0, 1) RETURNING id`,
		fmt.Sprintf("e2e_cat_%d", ts)).Scan(&fx.catID))
	must("product", db.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee,
		   min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($1, $2, 'E2E Product', $3, '["prepaid","postpaid"]'::jsonb, '0', 1, 999, true, 0, 1) RETURNING id`,
		fx.catID, fx.crtID, fmt.Sprintf("e2e_prod_%d", ts)).Scan(&fx.productID))
	must("pricing_plan", db.QueryRow(ctx,
		`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		 VALUES ($1, 'E2E Plan', 'prepaid', 'monthly', 100, 'CNY', 10, 1) RETURNING id`,
		fx.productID).Scan(&fx.planID))
	must("pricing_item", db.QueryRow(ctx,
		`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, free_quota, unit)
		 VALUES ($1, 'cpu_hours', 'CPU 小时', 'per_unit', 0.5, 0, 1, 0, 'hour') RETURNING id`,
		fx.planID).Scan(&fx.pricingItemID))

	fx.cleanup = func() {
		// 租户及其下挂数据（账单/订单/实例/流水…）统一交给 PurgeTenant：
		// 原先这里漏了 invoices，删 tenants 被外键挡住又吞掉了错误，
		// 于是每跑一轮就往共享开发库里留一个租户和一堆永远扣不动的账单。
		testsupport.PurgeTenant(t, ctx, db, fx.tenantID)
		for _, q := range []string{
			"DELETE FROM pricing_items WHERE id = " + fmt.Sprint(fx.pricingItemID),
			"DELETE FROM pricing_plans WHERE id = " + fmt.Sprint(fx.planID),
			"DELETE FROM products WHERE id = " + fmt.Sprint(fx.productID),
			"DELETE FROM product_categories WHERE id = " + fmt.Sprint(fx.catID),
			"DELETE FROM cloud_resource_types WHERE id = " + fmt.Sprint(fx.crtID),
			"DELETE FROM users WHERE id = " + fmt.Sprint(fx.userID),
		} {
			_, _ = db.Exec(ctx, q)
		}
	}
	return fx
}
