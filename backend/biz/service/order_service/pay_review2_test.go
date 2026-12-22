package order_service

// 2.6.3.1 路 1 付款 · 第二轮复核：余额付清按锁内还差的扣（新 P1-3）、整单入账退冻结余额失败时券不能已经核销（新 P2-5）。
// 要测试库。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
)

// 余额付清（payByBalance，用户自助 / 后台余额扣款 / 系统余额付共用）：锁内还差的和调用方锁外读到的不一样（别的页面刚冻了
// 一部分余额）就不扣、回「金额变了」；按锁内的金额再来一次才扣。原来按锁外的整单金额扣，订单 paid_amount 超过应付。
func TestPayByBalance_InLockRemainingDiffers_NoCharge(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	f, cleanup := newCombinedPayFixture(ctx, t, "30")
	defer cleanup()
	s := Get()
	o := f.newOrder(ctx, t, "100.00", "_R2B")
	defer hardDeleteOrderRowFromService(ctx, o.Id)
	if part, _, rc := s.holdBalanceForOrder(ctx, o.Id, f.tenantID, "PAYR2BH"); rc != code.OrderSuccess || part != "30.00" {
		t.Fatalf("前提：冻 30：%s %d", part, rc)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE asset_accounts SET balance = 500 WHERE id = $1`, f.accID); err != nil {
		t.Fatal(err)
	}
	rc, changed := s.payByBalance(ctx, balancePayment{orderID: o.Id, tenantID: f.tenantID, amount: "100.00", paymentNo: "PAYR2B1", payMethod: "balance", discount: "0.00"})
	if rc == code.OrderSuccess || !changed {
		t.Fatalf("锁外读的 100 和锁内还差的 70 不一样，应不扣、报金额变了：code=%d changed=%v", rc, changed)
	}
	got := repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 0 || money.Cmp(string(got.PaidAmount), "30") != 0 || money.Cmp(f.balance(ctx), "500") != 0 {
		t.Fatalf("不该扣：status=%d paid=%s 余额=%s", got.Status, got.PaidAmount, f.balance(ctx))
	}
	if rc, _ := s.payByBalance(ctx, balancePayment{orderID: o.Id, tenantID: f.tenantID, amount: "70.00", paymentNo: "PAYR2B2", payMethod: "balance", discount: "0.00"}); rc != code.OrderSuccess {
		t.Fatalf("按锁内的 70 应扣成：code=%d", rc)
	}
	got = repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 1 || money.Cmp(string(got.PaidAmount), "100") != 0 || money.Cmp(f.balance(ctx), "430") != 0 {
		t.Fatalf("付清 100、只扣 70：status=%d paid=%s 余额=%s", got.Status, got.PaidAmount, f.balance(ctx))
	}
}

// 网关收到整单金额、要先退回冻结的余额，但退不干净（paid_amount 有值却找不到冻结流水，人工改过账之类）：这笔记成没算进订单，
// 订单用的券不能已经被核销（原来先在主事务里核销券、再开保存点退余额，保存点回滚了券还是「已用」，订单取消也不退券）。
func TestApplyGatewayMoney_ReleaseFails_CouponNotRedeemed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	f, cleanup := newCombinedPayFixture(ctx, t, "0")
	defer cleanup()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var tplID, couponID int64
	if err := pool.QueryRow(ctx, `INSERT INTO coupon_templates (name, type, value, status) VALUES ($1, 'fixed', 12, 1) RETURNING id`,
		fmt.Sprintf("r2p5-%d", ts)).Scan(&tplID); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM coupon_templates WHERE id = $1`, tplID) }()
	if err := pool.QueryRow(ctx, `INSERT INTO coupons (template_id, tenant_id, code, status, discount_amount, valid_from, valid_to)
		VALUES ($1, $2, $3, 1, 12, NOW() - interval '1 day', NOW() + interval '30 days') RETURNING id`,
		tplID, f.tenantID, fmt.Sprintf("R2P5%d", ts)).Scan(&couponID); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM coupons WHERE id = $1`, couponID) }()
	o := f.newOrder(ctx, t, "88.00", "_R2C")
	defer hardDeleteOrderRowFromService(ctx, o.Id)
	// 订单用了券；paid_amount 记着 30，却没有对应的冻结流水（退不回来）
	if _, err := pool.Exec(ctx, `UPDATE orders SET coupon_id = $2, discount_amount = 12, paid_amount = 30 WHERE id = $1`, o.Id, couponID); err != nil {
		t.Fatal(err)
	}
	if err := CompleteGatewayPayment(ctx, o.Id, "alipay", "88.00"); err == nil {
		t.Fatal("退不回冻结的余额，这笔不该算进订单")
	}
	var st int16
	if err := pool.QueryRow(ctx, `SELECT status FROM coupons WHERE id = $1`, couponID).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st != 1 {
		t.Fatalf("这笔没算进订单，券不该被核销：coupon.status=%d", st)
	}
	got := repo.NewOrderRepo().FindByID(ctx, o.Id)
	if got.Status != 0 || money.Cmp(string(got.PaidAmount), "30") != 0 {
		t.Fatalf("订单不动：status=%d paid=%s", got.Status, got.PaidAmount)
	}
}
