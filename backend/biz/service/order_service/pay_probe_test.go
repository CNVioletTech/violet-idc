package order_service

// 2.6.3.1 路 1 付款 · 复核 P1-4：管理员改价会关掉本单还开着的待支付单，关之前要先问网关。
// 假渠道是进程内的假插件（不连外网），插件启停放在进程内的管理器里。要测试库。

import (
	"context"
	"errors"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

type probeMemStore map[string]plugin.State

func (m probeMemStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m probeMemStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// probeFakePay 查单永远报网络错误的假渠道。
type probeFakePay struct{ name string }

func (p *probeFakePay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "probe test"}
}
func (p *probeFakePay) CreatePayment(context.Context, plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	return nil, errors.New("unused")
}
func (p *probeFakePay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (p *probeFakePay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}
func (p *probeFakePay) Query(context.Context, string) (*plugin.PaymentQueryResult, error) {
	return nil, errors.New("dial tcp 198.51.100.1:443: i/o timeout")
}

// 改价要关掉的待支付单刚发过码、查单报网络错误：不改价，回 60712（原来直接关掉，客户付了的钱回调进来被拒）。
func TestAdminAdjustOrder_PendingPaymentUnclear_Refused(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, probeMemStore{})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })
	fake := &probeFakePay{name: "t_probe_adjust"}
	if !plugin.Replace(fake) {
		t.Fatal("register fake plugin failed")
	}
	t.Cleanup(func() { plugin.Unregister(fake.name) })
	if err := pm.SetEnabled(ctx, fake.name, true); err != nil {
		t.Fatal(err)
	}

	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()
	info := f.create(ctx, t, "")
	if _, err := f.pool.Exec(ctx, `INSERT INTO payments (payment_no, tenant_id, type, amount, currency, foreign_amount, payment_method, payment_gateway, related_type, related_id, status, created_at, updated_at)
		VALUES ($1, $2, 'pay', 100, 'CNY', 100, $3, $3, 'order', $4, 0, NOW(), NOW())`, "PAYPROBEADJ"+info.OrderNo, f.tenantID, fake.name, info.Id); err != nil {
		t.Fatal(err)
	}
	pay := "75.50"
	if _, rc := Get().AdminAdjustOrder(ctx, f.c, &order.AdminAdjustOrderReq{Id: info.Id, PayableAmount: &pay, Reason: "老客户优惠"}); rc != code.OrderPrevPaymentPending {
		t.Fatalf("待支付单查不清应不让改价，得到 code=%d", rc)
	}
	var st int
	var payable string
	if err := f.pool.QueryRow(ctx, `SELECT p.status, o.payable_amount::numeric(20,2)::text FROM payments p JOIN orders o ON o.id = p.related_id
		WHERE p.payment_no = $1`, "PAYPROBEADJ"+info.OrderNo).Scan(&st, &payable); err != nil {
		t.Fatal(err)
	}
	if st != 0 || payable != "100.00" {
		t.Fatalf("什么都不该动：支付单 status=%d 应付=%s", st, payable)
	}
}
