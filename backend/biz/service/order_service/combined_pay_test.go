package order_service

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 组合支付：余额 30、订单 90 → 先扣 30 记进 paid_amount，网关收 60 回调后整单已支付；
// 另一单先扣了余额再取消 → 余额原路退回。
func TestCombinedPay_HoldCompleteAndRelease(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	tenantID, productID, cleanup := seedTenantAndProduct(ctx, t, ts)
	defer cleanup()

	var accID int64
	if err := pool.QueryRow(ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金', 30, 1, 1, NOW(), NOW()) RETURNING id`, tenantID).Scan(&accID); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM asset_transactions WHERE account_id = $1`, accID)
		_, _ = pool.Exec(ctx, `DELETE FROM transaction_records WHERE tenant_id = $1`, tenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM payments WHERE tenant_id = $1`, tenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, accID)
	}()
	balanceOf := func() string {
		var b string
		_ = pool.QueryRow(ctx, `SELECT balance::numeric::text FROM asset_accounts WHERE id = $1`, accID).Scan(&b)
		return b
	}
	newOrder := func(payable, suffix string) *entity.Order {
		o := &entity.Order{TenantId: tenantID, OrderNo: generateOrderNo(tenantID) + suffix, Type: "new", Status: 0,
			TotalAmount: payable, DiscountAmount: "0.00", PayableAmount: payable, PaidAmount: "0.00",
			ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute))}
		items := []*entity.OrderItem{{ProductId: productID, ProductName: "X", SpecsSnapshot: map[string]any{}, PricingSnapshot: map[string]any{},
			Quantity: 1, UnitPrice: payable, Amount: payable, Type: "new", BillingType: "prepaid"}}
		if !repo.NewOrderRepo().CreateOrderWithItems(ctx, o, items) {
			t.Fatalf("create order")
		}
		return o
	}
	s := Get()
	r := repo.NewOrderRepo()

	// ---- 1) 余额 30 抵扣，网关收 60 ----
	o1 := newOrder("90.00", "_A")
	defer hardDeleteOrderRowFromService(ctx, o1.Id)
	if s.availableBalance(ctx, tenantID).String() != "30" {
		t.Fatalf("avail = %s", s.availableBalance(ctx, tenantID))
	}
	part, left, rc := s.holdBalanceForOrder(ctx, o1.Id, tenantID, "PAYT1B")
	if rc != code.OrderSuccess || part != "30.00" || left != "60.00" {
		t.Fatalf("hold: %s left=%s code=%d", part, left, rc)
	}
	if b := balanceOf(); b != "0" && b != "0.00" && b != "0.0000" {
		t.Errorf("余额应扣成 0，得到 %s", b)
	}
	got := r.FindByID(ctx, o1.Id)
	if got.Status != 0 || money.Cmp(string(got.PaidAmount), "30") != 0 {
		t.Fatalf("抵扣后订单应仍待支付、paid_amount=30：%+v", got)
	}
	if err := s.createPayment(ctx, o1.Id, tenantID, "60.00", "alipay", "PAYT1", "pending", "CNY", "60.00", "", ""); err != nil {
		t.Fatal(err)
	}
	if s.findReusablePayment(ctx, o1.Id, "alipay", "", "", false) != "PAYT1" {
		t.Error("按剩余金额应能复用待支付单")
	}
	if err := CompleteGatewayPayment(ctx, o1.Id, "alipay", "60.00"); err != nil {
		t.Fatalf("complete: %v", err)
	}
	got = r.FindByID(ctx, o1.Id)
	if got.Status != 1 || money.Cmp(string(got.PaidAmount), "90") != 0 || string(got.PaymentMethod) != "balance+alipay" {
		t.Errorf("整单应已支付 90、方式 balance+alipay：status=%d paid=%s method=%s", got.Status, got.PaidAmount, got.PaymentMethod)
	}

	// ---- 1b) 抵扣后用户去充值，再用余额付清差额：paid_amount 累加成整单 ----
	if _, err := pool.Exec(ctx, `UPDATE asset_accounts SET balance = 30 WHERE id = $1`, accID); err != nil {
		t.Fatal(err)
	}
	o3 := newOrder("100.00", "_C")
	defer hardDeleteOrderRowFromService(ctx, o3.Id)
	if part, _, rc := s.holdBalanceForOrder(ctx, o3.Id, tenantID, "PAYT3B"); rc != code.OrderSuccess || part != "30.00" {
		t.Fatalf("hold3: %s %d", part, rc)
	}
	if _, err := pool.Exec(ctx, `UPDATE asset_accounts SET balance = 500 WHERE id = $1`, accID); err != nil {
		t.Fatal(err)
	}
	if rc, _ := s.payByBalance(ctx, balancePayment{orderID: o3.Id, tenantID: tenantID, amount: "70.00", paymentNo: "PAYT3", payMethod: "balance", discount: "0.00"}); rc != code.OrderSuccess {
		t.Fatalf("payByBalance: code=%d", rc)
	}
	got = r.FindByID(ctx, o3.Id)
	if got.Status != 1 || money.Cmp(string(got.PaidAmount), "100") != 0 {
		t.Errorf("余额付清差额后 paid_amount 应累加成 100：status=%d paid=%s", got.Status, got.PaidAmount)
	}
	if b := balanceOf(); money.Cmp(b, "430") != 0 {
		t.Errorf("余额应只扣差额 70：%s", b)
	}

	// ---- 2) 抵扣后取消 → 余额退回 ----
	if _, err := pool.Exec(ctx, `UPDATE asset_accounts SET balance = 20 WHERE id = $1`, accID); err != nil {
		t.Fatal(err)
	}
	o2 := newOrder("50.00", "_B")
	defer hardDeleteOrderRowFromService(ctx, o2.Id)
	if part, _, rc := s.holdBalanceForOrder(ctx, o2.Id, tenantID, "PAYT2B"); rc != code.OrderSuccess || part != "20.00" {
		t.Fatalf("hold2: %s %d", part, rc)
	}
	if !cancelOrderWithPayments(ctx, o2.Id, false) {
		t.Fatal("cancel failed")
	}
	if b := balanceOf(); b != "20" && b != "20.00" && b != "20.0000" {
		t.Errorf("取消后余额应退回 20，得到 %s", b)
	}
	got = r.FindByID(ctx, o2.Id)
	if got.Status != 2 || money.Cmp(string(got.PaidAmount), "0") != 0 {
		t.Errorf("取消后：status=%d paid=%s", got.Status, got.PaidAmount)
	}
	var refunded int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM payments WHERE related_type='order' AND related_id=$1 AND status=4`, o2.Id).Scan(&refunded)
	if refunded != 1 {
		t.Errorf("余额部分支付单应标为已退款，得到 %d", refunded)
	}
}

// combinedPayFixture 组合支付测试公用的租户/商品/现金账户，以及建单与查余额的小工具。
type combinedPayFixture struct {
	tenantID, productID, accID int64
	pool                       interface {
		QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
		Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	}
}

func newCombinedPayFixture(ctx context.Context, t *testing.T, balance string) (*combinedPayFixture, func()) {
	t.Helper()
	ts := time.Now().UnixNano()
	tenantID, productID, cleanup := seedTenantAndProduct(ctx, t, ts)
	pool := globals.DB.Pool
	var accID int64
	if err := pool.QueryRow(ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金', $2::numeric, 1, 1, NOW(), NOW()) RETURNING id`, tenantID, balance).Scan(&accID); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	f := &combinedPayFixture{tenantID: tenantID, productID: productID, accID: accID, pool: pool}
	return f, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM asset_transactions WHERE account_id = $1`, accID)
		_, _ = pool.Exec(ctx, `DELETE FROM transaction_records WHERE tenant_id = $1`, tenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM payments WHERE tenant_id = $1`, tenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, accID)
		cleanup()
	}
}

func (f *combinedPayFixture) balance(ctx context.Context) string {
	var b string
	_ = f.pool.QueryRow(ctx, `SELECT balance::numeric::text FROM asset_accounts WHERE id = $1`, f.accID).Scan(&b)
	return b
}

func (f *combinedPayFixture) newOrder(ctx context.Context, t *testing.T, payable, suffix string) *entity.Order {
	t.Helper()
	o := &entity.Order{TenantId: f.tenantID, OrderNo: generateOrderNo(f.tenantID) + suffix, Type: "new", Status: 0,
		TotalAmount: payable, DiscountAmount: "0.00", PayableAmount: payable, PaidAmount: "0.00",
		ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute))}
	items := []*entity.OrderItem{{ProductId: f.productID, ProductName: "X", SpecsSnapshot: map[string]any{}, PricingSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: payable, Amount: payable, Type: "new", BillingType: "prepaid"}}
	if !repo.NewOrderRepo().CreateOrderWithItems(ctx, o, items) {
		t.Fatalf("create order")
	}
	return o
}

// 并发双击组合支付：两个请求同时抵扣，只有一个能扣到钱，另一个拿到的"还差多少"
// 必须是锁内重算的 60，而不是事务外的旧值 90；随后网关按 90 回调必须被"已付不得超过应付"拦下。
func TestCombinedPay_ConcurrentHoldDoesNotOvercharge(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	f, cleanup := newCombinedPayFixture(ctx, t, "60")
	defer cleanup()
	s := Get()
	o := f.newOrder(ctx, t, "90.00", "_CC")
	defer hardDeleteOrderRowFromService(ctx, o.Id)

	type res struct {
		part, left string
		rc         int
	}
	out := make(chan res, 2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			part, left, rc := s.holdBalanceForOrder(ctx, o.Id, f.tenantID, "PAYCC"+string(rune('A'+i)))
			out <- res{part, left, rc}
		}(i)
	}
	a, b := <-out, <-out
	if a.rc != code.OrderSuccess || b.rc != code.OrderSuccess {
		t.Fatalf("hold codes: %d %d", a.rc, b.rc)
	}
	held := money.Parse(a.part).Add(money.Parse(b.part))
	if money.Cmp(held.String(), "60") != 0 {
		t.Fatalf("两次并发抵扣合计应恰好 60，得到 %s + %s", a.part, b.part)
	}
	// 余额 60 被扣光后订单还差 30：两边（扣到钱的与没扣到的）看到的差额都必须是锁内重算的 30，而不是事务外的旧值 90
	for _, r := range []res{a, b} {
		if money.Cmp(r.left, "30") != 0 {
			t.Errorf("锁内重算的差额应为 30，得到 %s（part=%s）", r.left, r.part)
		}
	}
	if b := f.balance(ctx); money.Cmp(b, "0") != 0 {
		t.Errorf("余额应扣成 0，得到 %s", b)
	}
	got := repo.NewOrderRepo().FindByID(ctx, o.Id)
	if money.Cmp(string(got.PaidAmount), "60") != 0 {
		t.Fatalf("paid_amount 应为 60：%s", got.PaidAmount)
	}
	// 既不是还差的 30、也不是整单 90 的一笔（真超收）：不算进订单，paid_amount 不得超过应付
	if err := CompleteGatewayPayment(ctx, o.Id, "alipay", "100.00"); err == nil {
		t.Fatal("超收回调应被拒绝")
	}
	got = repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 0 || money.Cmp(string(got.PaidAmount), "60") != 0 {
		t.Errorf("超收后订单应仍待支付、paid_amount=60：status=%d paid=%s", got.Status, got.PaidAmount)
	}
	// 一张按旧差额（90 = 整单应付）建出来的网关单被付掉：客户等于付了全款——冻结的 60 退回余额，订单由这笔付清
	// （2.6.3.1 复核 P0-1：原来当成超收拒掉，订单卡在待支付、余额一直冻着）
	if err := s.createPayment(ctx, o.Id, f.tenantID, "90.00", "alipay", "PAYCCOLD", "pending", "CNY", "90.00", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := CompleteGatewayPayment(ctx, o.Id, "alipay", "90.00"); err != nil {
		t.Fatalf("整单金额应入账: %v", err)
	}
	got = repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 1 || money.Cmp(string(got.PaidAmount), "90") != 0 || string(got.PaymentMethod) != "alipay" {
		t.Errorf("整单应由网关付清 90：status=%d paid=%s method=%s", got.Status, got.PaidAmount, got.PaymentMethod)
	}
	if b := f.balance(ctx); money.Cmp(b, "60") != 0 {
		t.Errorf("冻结的 60 应退回余额，得到 %s", b)
	}
	// 之后差额那张（30）也被付了：订单已付清，是重复收款，不算进订单
	if err := CompleteGatewayPayment(ctx, o.Id, "alipay", "30.00"); err != nil {
		t.Fatalf("重复收款不报错（记成重复、提醒退款）: %v", err)
	}
	got = repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 1 || money.Cmp(string(got.PaidAmount), "90") != 0 {
		t.Errorf("重复收款不该动订单：status=%d paid=%s", got.Status, got.PaidAmount)
	}
}

// 网关已经收款成功（支付单 status=1）的订单不能被取消/超时取消：取消会退回抵扣、订单永不开通，
// 而网关那笔钱退不回去。
func TestCancel_RefusedWhenGatewaySettled(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	f, cleanup := newCombinedPayFixture(ctx, t, "20")
	defer cleanup()
	s := Get()
	o := f.newOrder(ctx, t, "50.00", "_CS")
	defer hardDeleteOrderRowFromService(ctx, o.Id)
	if part, _, rc := s.holdBalanceForOrder(ctx, o.Id, f.tenantID, "PAYCSB"); rc != code.OrderSuccess || part != "20.00" {
		t.Fatalf("hold: %s %d", part, rc)
	}
	if err := s.createPayment(ctx, o.Id, f.tenantID, "30.00", "alipay", "PAYCS", "pending", "CNY", "30.00", "", ""); err != nil {
		t.Fatal(err)
	}
	// 模拟 handleGatewayPaid 已把支付单落定、还没来得及调 CompleteGatewayPayment
	if _, err := f.pool.Exec(ctx, `UPDATE payments SET status = 1, paid_at = NOW() WHERE payment_no = 'PAYCS'`); err != nil {
		t.Fatal(err)
	}
	if cancelOrderWithPayments(ctx, o.Id, false) {
		t.Fatal("已有网关收款成功的订单不应能取消")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE orders SET expires_at = NOW() - interval '1 minute' WHERE id = $1`, o.Id); err != nil {
		t.Fatal(err)
	}
	CancelExpiredOrders(ctx)
	got := repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 0 || money.Cmp(string(got.PaidAmount), "20") != 0 {
		t.Errorf("订单应仍待支付、抵扣未退：status=%d paid=%s", got.Status, got.PaidAmount)
	}
	if b := f.balance(ctx); money.Cmp(b, "0") != 0 {
		t.Errorf("抵扣不应被退回：balance=%s", b)
	}
	// 回调随后把订单办完（过期守卫：这里把过期时间改回去模拟回调在过期前到达）
	if _, err := f.pool.Exec(ctx, `UPDATE orders SET expires_at = NOW() + interval '10 minute' WHERE id = $1`, o.Id); err != nil {
		t.Fatal(err)
	}
	if err := CompleteGatewayPayment(ctx, o.Id, "alipay", "30.00"); err != nil {
		t.Fatalf("complete: %v", err)
	}
}

// 换过记账本位币之后取消：退回的金额以订单当前（已折算的）paid_amount 为准，
// 而不是把历史流水里旧币种的数字原样加回去。
func TestRelease_UsesConvertedPaidAmount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	f, cleanup := newCombinedPayFixture(ctx, t, "30")
	defer cleanup()
	s := Get()
	o := f.newOrder(ctx, t, "90.00", "_CR")
	defer hardDeleteOrderRowFromService(ctx, o.Id)
	if part, _, rc := s.holdBalanceForOrder(ctx, o.Id, f.tenantID, "PAYCRB"); rc != code.OrderSuccess || part != "30.00" {
		t.Fatalf("hold: %s %d", part, rc)
	}
	// 模拟 SetBaseCurrency：1 CNY = 0.14 USD，订单金额与账户余额都折算，流水不动
	if _, err := f.pool.Exec(ctx, `UPDATE orders SET payable_amount = 12.60, paid_amount = 4.20 WHERE id = $1`, o.Id); err != nil {
		t.Fatal(err)
	}
	if !cancelOrderWithPayments(ctx, o.Id, false) {
		t.Fatal("cancel failed")
	}
	if b := f.balance(ctx); money.Cmp(b, "4.2") != 0 {
		t.Errorf("退回应为折算后的 4.20，得到 %s", b)
	}
	got := repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 2 || money.Cmp(string(got.PaidAmount), "0") != 0 {
		t.Errorf("取消后：status=%d paid=%s", got.Status, got.PaidAmount)
	}
}

// 应付 0 元的订单直接置已支付，不再卡在待支付。
func TestPayOrder_ZeroPayableCompletes(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	f, cleanup := newCombinedPayFixture(ctx, t, "0")
	defer cleanup()
	s := Get()
	o := f.newOrder(ctx, t, "0.00", "_CZ")
	defer hardDeleteOrderRowFromService(ctx, o.Id)
	resp, rc := s.completeZeroPayableOrder(ctx, o, &order.PayOrderResp{})
	if rc != code.OrderSuccess || resp.PayStatus != "paid" {
		t.Fatalf("zero order: code=%d status=%s", rc, resp.PayStatus)
	}
	got := repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 1 || string(got.PaymentMethod) != "free" {
		t.Errorf("0 元单应已支付、方式 free：status=%d method=%s", got.Status, got.PaymentMethod)
	}
}
