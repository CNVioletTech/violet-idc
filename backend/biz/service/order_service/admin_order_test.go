package order_service

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgxpool"
)

// adminFixture 代客下单 / 调价 / 后台扣款三个接口共用的真库夹具：
// 租户 + 商品 + 月付(100)/年付(1000) 两张计价方案 + 一个管理员上下文。
type adminFixture struct {
	tenantID, productID int64
	planMonthly         int64
	planAnnual          int64
	pool                *pgxpool.Pool
	c                   *app.RequestContext
	orderIDs            []int64
}

const testAdminID int64 = 7

func newAdminFixture(ctx context.Context, t *testing.T) (*adminFixture, func()) {
	t.Helper()
	ts := time.Now().UnixNano()
	tenantID, productID, cleanup := seedTenantAndProduct(ctx, t, ts)
	pool := globals.DB.Pool
	f := &adminFixture{tenantID: tenantID, productID: productID, pool: pool}
	for _, p := range []struct {
		cycle string
		price string
		dst   *int64
	}{{"monthly", "100", &f.planMonthly}, {"annually", "1000", &f.planAnnual}} {
		if err := pool.QueryRow(ctx,
			`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
			 VALUES ($1, $2, 'prepaid', $2, $3::numeric, 'CNY', 10, 1) RETURNING id`,
			productID, p.cycle, p.price).Scan(p.dst); err != nil {
			t.Fatalf("seed plan %s: %v", p.cycle, err)
		}
	}
	f.c = app.NewContext(1)
	f.c.Set("admin_id", testAdminID)
	return f, func() {
		for _, id := range f.orderIDs {
			_, _ = pool.Exec(ctx, `DELETE FROM payments WHERE related_type = 'order' AND related_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM transaction_records WHERE related_type = 'order' AND related_id = $1`, id)
			hardDeleteOrderRowFromService(ctx, id)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE id IN ($1, $2)`, f.planMonthly, f.planAnnual)
		cleanup()
	}
}

func (f *adminFixture) track(id int64) { f.orderIDs = append(f.orderIDs, id) }

func (f *adminFixture) seedBalance(ctx context.Context, t *testing.T, balance string) (int64, func()) {
	t.Helper()
	var accID int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金', $2::numeric, 1, 1, NOW(), NOW()) RETURNING id`, f.tenantID, balance).Scan(&accID); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	return accID, func() {
		_, _ = f.pool.Exec(ctx, `DELETE FROM asset_transactions WHERE account_id = $1`, accID)
		_, _ = f.pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, accID)
	}
}

func (f *adminFixture) create(ctx context.Context, t *testing.T, override string) *order.OrderInfo {
	t.Helper()
	req := &order.AdminCreateOrderReq{TenantId: f.tenantID, ProductId: f.productID, BillingType: 1}
	cycle := int32(1)
	req.BillingCycle = &cycle
	if override != "" {
		req.OverrideAmount = &override
	}
	info, rc := Get().AdminCreateOrder(ctx, f.c, req)
	if rc != code.OrderSuccess || info == nil {
		t.Fatalf("AdminCreateOrder code=%d info=%v", rc, info)
	}
	f.track(info.Id)
	return info
}

// 代客下单：成交价覆盖应付、差额落 adjustment_amount、留痕齐全；租户不存在/已注销拒绝。
func TestAdminCreateOrder(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()

	info := f.create(ctx, t, "80")
	if info.OrderNo == "" || info.TenantId != f.tenantID {
		t.Fatalf("bad info: %+v", info)
	}
	if info.OriginalAmount != "100.00" || info.PayableAmount != "80.00" || info.AdjustmentAmount != "-20.00" {
		t.Errorf("amounts: original=%s payable=%s adjustment=%s", info.OriginalAmount, info.PayableAmount, info.AdjustmentAmount)
	}
	if info.BillingCycle != 1 || info.ProductId != f.productID {
		t.Errorf("item enrich: cycle=%d product=%d", info.BillingCycle, info.ProductId)
	}
	if info.AdminNotes == "" {
		t.Errorf("admin_notes should be set, got %q", info.AdminNotes)
	}
	extra := info.Extra.AsMap()
	if extra["admin_created"] != true || extra["override_amount"] != "80.00" {
		t.Errorf("extra = %v", extra)
	}
	if id, _ := extra["admin_id"].(float64); int64(id) != testAdminID {
		t.Errorf("extra.admin_id = %v", extra["admin_id"])
	}
	// 恒等式落库
	var total, discount, adj, payable string
	if err := f.pool.QueryRow(ctx, `SELECT total_amount::text, discount_amount::text, adjustment_amount::text, payable_amount::text FROM orders WHERE id = $1`, info.Id).
		Scan(&total, &discount, &adj, &payable); err != nil {
		t.Fatal(err)
	}
	if got := money.Add(money.Sub(total, discount), adj); got != money.Normalize(payable) {
		t.Errorf("identity broken: %s - %s + %s = %s != %s", total, discount, adj, got, payable)
	}

	// 不覆盖成交价：应付 = 计价
	plain := f.create(ctx, t, "")
	// 零值 numeric 经 pgx 出来是 "0"（与既有 discount_amount 一致），按规范化后比较
	if plain.PayableAmount != "100.00" || money.Normalize(plain.AdjustmentAmount) != "0.00" {
		t.Errorf("plain: payable=%s adjustment=%s", plain.PayableAmount, plain.AdjustmentAmount)
	}

	// 租户不存在
	if _, rc := Get().AdminCreateOrder(ctx, f.c, &order.AdminCreateOrderReq{TenantId: -1, ProductId: f.productID, BillingType: 1}); rc != code.OrderTenantNotFound {
		t.Errorf("missing tenant: code=%d want %d", rc, code.OrderTenantNotFound)
	}
	// 已注销租户
	if _, err := f.pool.Exec(ctx, `UPDATE tenants SET status = 4 WHERE id = $1`, f.tenantID); err != nil {
		t.Fatal(err)
	}
	if _, rc := Get().AdminCreateOrder(ctx, f.c, &order.AdminCreateOrderReq{TenantId: f.tenantID, ProductId: f.productID, BillingType: 1}); rc != code.OrderTenantUnavailable {
		t.Errorf("cancelled tenant: code=%d want %d", rc, code.OrderTenantUnavailable)
	}
	_, _ = f.pool.Exec(ctx, `UPDATE tenants SET status = 1 WHERE id = $1`, f.tenantID)
}

// 调整应付金额：恒等式成立、留痕、已抵扣余额(paid_amount>0)拒绝。
func TestAdminAdjustOrder_PayableAndGuards(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()

	info := f.create(ctx, t, "")
	pay := "75.50"
	resp, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, PayableAmount: &pay, Reason: "老客户优惠"})
	if rc != code.OrderSuccess || resp.Order == nil {
		t.Fatalf("adjust code=%d resp=%+v", rc, resp)
	}
	if resp.Order.PayableAmount != "75.50" || resp.Order.AdjustmentAmount != "-24.50" || resp.Order.OriginalAmount != "100.00" {
		t.Errorf("after adjust: payable=%s adjustment=%s original=%s", resp.Order.PayableAmount, resp.Order.AdjustmentAmount, resp.Order.OriginalAmount)
	}
	if resp.Warning != "" {
		t.Errorf("unexpected warning %q", resp.Warning)
	}
	var notes string
	var adjustments int
	if err := f.pool.QueryRow(ctx, `SELECT admin_notes, jsonb_array_length(extra->'adjustments') FROM orders WHERE id = $1`, info.Id).Scan(&notes, &adjustments); err != nil {
		t.Fatal(err)
	}
	if adjustments != 1 || notes == "" {
		t.Errorf("trail: adjustments=%d notes=%q", adjustments, notes)
	}

	// 负数应付
	neg := "-1"
	if _, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, PayableAmount: &neg, Reason: "x"}); rc != code.OrderPayableNegative {
		t.Errorf("negative payable: code=%d", rc)
	}
	// 什么都没传
	if _, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, Reason: "x"}); rc != code.OrderAdjustNothing {
		t.Errorf("nothing to adjust: code=%d", rc)
	}
	// 组合支付已抵扣余额：拒绝
	if _, err := f.pool.Exec(ctx, `UPDATE orders SET paid_amount = 10 WHERE id = $1`, info.Id); err != nil {
		t.Fatal(err)
	}
	if _, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, PayableAmount: &pay, Reason: "x"}); rc != code.OrderAdjustHeldBalance {
		t.Errorf("held balance: code=%d want %d", rc, code.OrderAdjustHeldBalance)
	}
	// 已支付：拒绝
	if _, err := f.pool.Exec(ctx, `UPDATE orders SET paid_amount = 0, status = 1 WHERE id = $1`, info.Id); err != nil {
		t.Fatal(err)
	}
	if _, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, PayableAmount: &pay, Reason: "x"}); rc != code.OrderAlreadyPaid {
		t.Errorf("paid order: code=%d", rc)
	}
}

// 换周期：按新方案重算明细与 total，已有调整额保留；两者同传时先换周期再算调整额。
func TestAdminAdjustOrder_ChangeCycle(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()

	info := f.create(ctx, t, "90") // total 100, adjustment -10, payable 90
	cycle := "annually"
	resp, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, BillingCycle: &cycle, Reason: "客户改年付"})
	if rc != code.OrderSuccess {
		t.Fatalf("change cycle code=%d", rc)
	}
	o := resp.Order
	if o.OriginalAmount != "1000.00" || o.AdjustmentAmount != "-10.00" || o.PayableAmount != "990.00" || o.BillingCycle != 4 {
		t.Errorf("after cycle change: original=%s adjustment=%s payable=%s cycle=%d", o.OriginalAmount, o.AdjustmentAmount, o.PayableAmount, o.BillingCycle)
	}
	var itemCycle, unit, amount, planName string
	if err := f.pool.QueryRow(ctx, `SELECT billing_cycle, unit_price::text, amount::text, pricing_snapshot->>'plan_name' FROM order_items WHERE order_id = $1`, info.Id).
		Scan(&itemCycle, &unit, &amount, &planName); err != nil {
		t.Fatal(err)
	}
	if itemCycle != "annually" || money.Normalize(unit) != "1000.00" || amount != "1000.00" || planName != "annually" {
		t.Errorf("item: cycle=%s unit=%s amount=%s plan=%s", itemCycle, unit, amount, planName)
	}

	// 同周期再传一次 + 指定应付：周期不变，只按 payable 重算调整额
	pay := "950"
	resp, rc = Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, BillingCycle: &cycle, PayableAmount: &pay, Reason: "再让利"})
	if rc != code.OrderSuccess {
		t.Fatalf("second adjust code=%d", rc)
	}
	if resp.Order.PayableAmount != "950.00" || resp.Order.AdjustmentAmount != "-50.00" || resp.Order.OriginalAmount != "1000.00" {
		t.Errorf("second: payable=%s adjustment=%s original=%s", resp.Order.PayableAmount, resp.Order.AdjustmentAmount, resp.Order.OriginalAmount)
	}
	// 换回月付 + 指定应付 60：先重算 total=100，再 adjustment = 60-100 = -40
	monthly := "1"
	pay2 := "60"
	resp, rc = Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, BillingCycle: &monthly, PayableAmount: &pay2, Reason: "改回月付"})
	if rc != code.OrderSuccess {
		t.Fatalf("third adjust code=%d", rc)
	}
	if resp.Order.OriginalAmount != "100.00" || resp.Order.PayableAmount != "60.00" || resp.Order.AdjustmentAmount != "-40.00" || resp.Order.BillingCycle != 1 {
		t.Errorf("third: original=%s payable=%s adjustment=%s cycle=%d", resp.Order.OriginalAmount, resp.Order.PayableAmount, resp.Order.AdjustmentAmount, resp.Order.BillingCycle)
	}
	// 商品不卖的周期
	bad := "hourly"
	if _, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, BillingCycle: &bad, Reason: "x"}); rc == code.OrderSuccess {
		t.Errorf("unsold cycle should be rejected")
	}
	var n int
	_ = f.pool.QueryRow(ctx, `SELECT jsonb_array_length(extra->'adjustments') FROM orders WHERE id = $1`, info.Id).Scan(&n)
	if n != 3 {
		t.Errorf("adjustments trail = %d, want 3", n)
	}
}

// 后台余额扣款：成功走完整余额支付事务并记操作人；余额不足返回 InsufficientBalance 且不动账。
func TestAdminPayOrderByBalance(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()
	accID, cleanAcc := f.seedBalance(ctx, t, "50")
	defer cleanAcc()

	// 余额 50 < 应付 100：拒绝，余额不变
	full := f.create(ctx, t, "")
	if _, rc := Get().AdminPayOrderByBalance(ctx, f.c, &order.AdminPayOrderByBalanceReq{Id: full.Id}); rc != code.InsufficientBalance {
		t.Errorf("insufficient: code=%d want %d", rc, code.InsufficientBalance)
	}
	var bal string
	_ = f.pool.QueryRow(ctx, `SELECT balance::text FROM asset_accounts WHERE id = $1`, accID).Scan(&bal)
	if money.Normalize(bal) != "50.00" {
		t.Errorf("balance changed on failed pay: %s", bal)
	}

	// 成交价 40：扣成功
	cheap := f.create(ctx, t, "40")
	remark := "电话确认"
	info, rc := Get().AdminPayOrderByBalance(ctx, f.c, &order.AdminPayOrderByBalanceReq{Id: cheap.Id, Remark: &remark})
	if rc != code.OrderSuccess || info == nil {
		t.Fatalf("pay code=%d", rc)
	}
	if info.Status != 1 || info.PaidAmount != "40.00" {
		t.Errorf("after pay: status=%d paid=%s", info.Status, info.PaidAmount)
	}
	_ = f.pool.QueryRow(ctx, `SELECT balance::text FROM asset_accounts WHERE id = $1`, accID).Scan(&bal)
	if money.Normalize(bal) != "10.00" {
		t.Errorf("balance after pay = %s, want 10.00", bal)
	}
	var trOp, atOp int64
	var payRemark string
	if err := f.pool.QueryRow(ctx, `SELECT COALESCE(operator_id, 0) FROM transaction_records WHERE related_type = 'order' AND related_id = $1 AND type = 'payment'`, cheap.Id).Scan(&trOp); err != nil {
		t.Fatalf("transaction_record: %v", err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT COALESCE(operator_id, 0) FROM asset_transactions WHERE related_type = 'order' AND related_id = $1 AND type = 'debit'`, cheap.Id).Scan(&atOp); err != nil {
		t.Fatalf("asset_transaction: %v", err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT COALESCE(remark, '') FROM payments WHERE related_type = 'order' AND related_id = $1 AND status = 1`, cheap.Id).Scan(&payRemark); err != nil {
		t.Fatalf("payment: %v", err)
	}
	if trOp != testAdminID || atOp != testAdminID {
		t.Errorf("operator_id: tr=%d at=%d want %d", trOp, atOp, testAdminID)
	}
	if payRemark == "" {
		t.Errorf("payments.remark should carry 管理员余额扣款")
	}
	if info.AdminNotes == "" {
		t.Errorf("admin_notes should mention 余额扣款, got %q", info.AdminNotes)
	}
	// 再付一次：已支付
	if _, rc := Get().AdminPayOrderByBalance(ctx, f.c, &order.AdminPayOrderByBalanceReq{Id: cheap.Id}); rc != code.OrderAlreadyPaid {
		t.Errorf("double pay: code=%d", rc)
	}
}
