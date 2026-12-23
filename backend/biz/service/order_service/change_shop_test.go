package order_service_test

// 计价 / 续费 / 升配一组测试的公共夹具：一个有余额的客户、一个按滑块计价的云服务器商品，
// 下单、付款、续费、升配都走正式入口。需要真实 PostgreSQL，连不上就跳过。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"google.golang.org/protobuf/types/known/structpb"
)

func p32(v int32) *int32 { return &v }

type shop struct {
	*routefix.Fix
	uid, tid int64
	acc      int64
}

func newShop(t *testing.T, name string) *shop {
	t.Helper()
	f := routefix.New(t)
	uid, tid := f.Tenant(name)
	acc := f.ID(`INSERT INTO asset_accounts (tenant_id, name, type, balance, status, priority) VALUES ($1, '余额', 'cash', 1000000, 1, 1) RETURNING id`, tid)
	f.Later(fmt.Sprintf(`DELETE FROM asset_accounts WHERE id = %d`, acc))
	f.Later(fmt.Sprintf(`DELETE FROM asset_transactions WHERE account_id = %d`, acc))
	f.Later(fmt.Sprintf(`DELETE FROM payments WHERE tenant_id = %d`, tid))
	f.Later(fmt.Sprintf(`DELETE FROM transaction_records WHERE tenant_id = %d`, tid))
	return &shop{f, uid, tid, acc}
}

// on 把断言挂到子测试上，子测试结束时还原（建的数据仍由外层测试统一清理）。
func (s *shop) on(t *testing.T) *shop {
	old := s.T
	s.T = t
	t.Cleanup(func() { s.T = old })
	return s
}

// server 按「快速上架」的云服务器预设建商品：CPU、内存、硬盘都是滑块，按数量 × 单价。月付。
func (s *shop) server(base string) int64 {
	pid := s.Product("manual", nil, base)
	plan := s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid)
	for i, sp := range []struct {
		code, price, def string
		min, max, step   int
	}{{"cpu", "10", "2", 1, 64, 1}, {"memory_gb", "5", "4", 1, 256, 1}, {"disk_gb", "1", "20", 20, 2000, 10}} {
		s.Exec(`INSERT INTO spec_templates (product_id, name, code, input_type, required, min_value, max_value, step, default_value, sort_order, status)
			VALUES ($1, $2, $2, 'slider', true, $3, $4, $5, $6, $7, 1)`, pid, sp.code, sp.min, sp.max, sp.step, sp.def, i)
		s.priceItem(plan, sp.code, "per_unit", sp.price)
	}
	return pid
}

func (s *shop) priceItem(plan int64, code, typ, price string) {
	id := s.ID(`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
		VALUES ($1, $2, $2, $3, $4, '0', 1, 0) RETURNING id`, plan, code, typ, price)
	s.Later(fmt.Sprintf(`DELETE FROM pricing_items WHERE id = %d`, id))
}

func specsOf(m map[string]any) *structpb.Struct {
	st, err := structpb.NewStruct(m)
	if err != nil {
		panic(err)
	}
	return st
}

// again 下单偶尔撞单号（秒 + 四位随机数，测试里连着开得快）的再下一次。
func again[T any](f func() (T, int)) (v T, rc int) {
	for i := 0; i < 3; i++ {
		if v, rc = f(); rc != code.OrderCreateFailed {
			break
		}
	}
	return v, rc
}

func (s *shop) order(pid int64, specs map[string]any, cycles int32) (int64, string, int) {
	resp, rc := again(func() (*order.CreateOrderResp, int) {
		return order_service.Get().CreateOrder(s.Ctx, s.Req(s.uid, s.tid), &order.CreateOrderReq{ProductId: pid, Specs: specsOf(specs),
			BillingType: 1, BillingCycle: p32(1), Quantity: p32(cycles)})
	})
	if rc != code.OrderSuccess {
		return 0, "", rc
	}
	return resp.OrderId, resp.PayableAmount, rc
}

func (s *shop) pay(oid int64) int {
	_, rc := order_service.Get().PayOrder(s.Ctx, s.Req(s.uid, s.tid), &order.PayOrderReq{Id: oid, PayMethod: "balance"})
	return rc
}

func (s *shop) mustPay(oid int64) {
	s.T.Helper()
	if rc := s.pay(oid); rc != code.OrderSuccess {
		s.T.Fatalf("付款 code=%d", rc)
	}
}

// buy 下单并付款，返回开出来的实例。
func (s *shop) buy(pid int64, specs map[string]any, cycles int32) int64 {
	s.T.Helper()
	oid, _, rc := s.order(pid, specs, cycles)
	if rc != code.OrderSuccess {
		s.T.Fatalf("下单 code=%d", rc)
	}
	s.mustPay(oid)
	return s.ID(`SELECT service_instance_id FROM order_items WHERE order_id = $1`, oid)
}

func (s *shop) renewOrder(si int64, periods int32) (int64, string, int) {
	o, rc := again(func() (*service_instance.ChangeOrderResp, int) {
		return service_instance_service.Get().RenewServiceInstance(s.Ctx, s.Req(s.uid, s.tid), &service_instance.RenewServiceInstanceReq{Id: si, Periods: p32(periods)})
	})
	if rc != code.Success {
		return 0, "", rc
	}
	return o.OrderId, o.PayableAmount, rc
}

func (s *shop) renew(si int64, periods int32) string {
	s.T.Helper()
	oid, amt, rc := s.renewOrder(si, periods)
	if rc != code.Success {
		s.T.Fatalf("续费下单 code=%d", rc)
	}
	s.mustPay(oid)
	return amt
}

// upgradeOrder 只开升配单；差价为 0 时当场生效，返回订单 0。
func (s *shop) upgradeOrder(si int64, specs map[string]any) (int64, string, int) {
	o, rc := again(func() (*service_instance.ChangeOrderResp, int) {
		return service_instance_service.Get().UpgradeServiceInstance(s.Ctx, s.Req(s.uid, s.tid), &service_instance.UpgradeServiceInstanceReq{Id: si, Specs: specsOf(specs)})
	})
	if rc != code.Success {
		return 0, "", rc
	}
	return o.OrderId, o.PayableAmount, rc
}

func (s *shop) tryDowngrade(si int64, specs map[string]any) int {
	_, rc := service_instance_service.Get().DowngradeServiceInstance(s.Ctx, s.Req(s.uid, s.tid), &service_instance.DowngradeServiceInstanceReq{Id: si, Specs: specsOf(specs)})
	return rc
}

func (s *shop) downgrade(si int64, specs map[string]any) {
	s.T.Helper()
	if rc := s.tryDowngrade(si, specs); rc != code.Success {
		s.T.Fatalf("降配 code=%d", rc)
	}
}

// preview 升配预览的差价。
func (s *shop) preview(si int64, specs map[string]any) (string, int) {
	r, rc := pricing_service.Get().UpgradePreview(s.Ctx, s.Req(s.uid, s.tid), &pricing.UpgradePreviewReq{ServiceInstanceId: si, NewSpecs: specsOf(specs)})
	if rc != code.PricingSuccess {
		return "", rc
	}
	return r.Difference, rc
}

// renewPreview 续费预览：单期价、总价、续完的到期时间。
func (s *shop) renewPreview(si int64, periods int32) *pricing.RenewalPreviewResp {
	s.T.Helper()
	r, rc := pricing_service.Get().RenewalPreview(s.Ctx, s.Req(s.uid, s.tid), &pricing.RenewalPreviewReq{ServiceInstanceId: si, Cycles: periods})
	if rc != code.PricingSuccess {
		s.T.Fatalf("续费预览 code=%d", rc)
	}
	return r
}

// age 让这台机器（和它的订单、自动续费流水、上游那一份）整体变老 d：只平移时间，不改别的。
func (s *shop) age(si int64, d string) {
	s.Exec(`UPDATE service_instances SET created_at = created_at - $2::interval, purchased_at = purchased_at - $2::interval,
		current_cycle_start = current_cycle_start - $2::interval, current_cycle_end = current_cycle_end - $2::interval,
		expires_at = expires_at - $2::interval, next_billing_at = next_billing_at - $2::interval,
		extra = CASE WHEN jsonb_typeof(extra) <> 'object' THEN extra ELSE extra
			|| CASE WHEN extra->>'pending_since' LIKE '20%' THEN jsonb_build_object('pending_since', to_char((extra->>'pending_since')::timestamptz - $2::interval, 'YYYY-MM-DD"T"HH24:MI:SSOF')) ELSE '{}' END
			|| CASE WHEN extra ? 'pending_defer' THEN jsonb_build_object('pending_defer', (
				SELECT jsonb_object_agg(k, CASE WHEN k IN ('at', 'owed_from', 'upstream_due') THEN to_jsonb((v #>> '{}')::timestamptz - $2::interval)
					WHEN k = 'since' AND v #>> '{}' LIKE '20%' THEN to_jsonb(to_char((v #>> '{}')::timestamptz - $2::interval, 'YYYY-MM-DD"T"HH24:MI:SSOF')) ELSE v END)
				  FROM jsonb_each(extra->'pending_defer') e(k, v))) ELSE '{}' END END
		WHERE id = $1`, si, d)
	s.Exec(`UPDATE orders SET created_at = created_at - $2::interval, paid_at = paid_at - $2::interval
		WHERE id IN (SELECT order_id FROM order_items WHERE service_instance_id = $1)`, si, d)
	s.Exec(`UPDATE transaction_records SET created_at = created_at - $2::interval WHERE related_type = 'renewal' AND related_id = $1`, si, d)
	resold.Lock()
	defer resold.Unlock()
	if resold.si == si {
		var sec float64
		if err := globals.DB.Pool.QueryRow(s.Ctx, `SELECT EXTRACT(EPOCH FROM $1::interval)::float8`, d).Scan(&sec); err != nil {
			s.T.Fatal(err)
		}
		resold.due = resold.due.Add(-time.Duration(sec * float64(time.Second)))
	}
}

// tick 跑一遍真实的到期 / 自动续费任务。
func (s *shop) tick() {
	s.T.Helper()
	if err := billing_engine.RunJob(s.Ctx, "billing_cycle_check", 0); err != nil {
		s.T.Fatal(err)
	}
}

type siState struct {
	Status  int
	Price   string
	Specs   string
	Extra   string
	Expires time.Time
}

func (s *shop) state(si int64) siState {
	s.T.Helper()
	var v siState
	if err := globals.DB.Pool.QueryRow(s.Ctx, `SELECT status, current_price::numeric(20,2)::text, specs::text, COALESCE(extra::text, '{}'), expires_at FROM service_instances WHERE id = $1`, si).
		Scan(&v.Status, &v.Price, &v.Specs, &v.Extra, &v.Expires); err != nil {
		s.T.Fatal(err)
	}
	return v
}

func (s *shop) spec(si int64, key string) string {
	s.T.Helper()
	var v string
	if err := globals.DB.Pool.QueryRow(s.Ctx, `SELECT COALESCE(specs->>$2, '') FROM service_instances WHERE id = $1`, si, key).Scan(&v); err != nil {
		s.T.Fatal(err)
	}
	return v
}

func (s *shop) snapshot(oid int64, key string) string {
	s.T.Helper()
	var v string
	if err := globals.DB.Pool.QueryRow(s.Ctx, `SELECT COALESCE(specs_snapshot->>$2, '') FROM order_items WHERE order_id = $1`, oid, key).Scan(&v); err != nil {
		s.T.Fatal(err)
	}
	return v
}

// text 查一个文本值。
func (s *shop) text(sql string, args ...any) string {
	s.T.Helper()
	var v string
	if err := globals.DB.Pool.QueryRow(s.Ctx, sql, args...).Scan(&v); err != nil {
		s.T.Fatalf("%s: %v", sql, err)
	}
	return v
}

// pending 约好的降配记下的下周期价。
func (s *shop) pending(si int64) string {
	s.T.Helper()
	return s.text(`SELECT COALESCE(extra->>'pending_price', '') FROM service_instances WHERE id = $1`, si)
}

// when 规格 code 只在 cond（JSON）满足时出现。
func (s *shop) when(pid int64, code, cond string) {
	s.Exec(`UPDATE spec_templates SET depends_on = $3::jsonb WHERE product_id = $1 AND code = $2`, pid, code, cond)
}

func (s *shop) planOf(pid int64) int64 {
	return s.ID(`SELECT id FROM pricing_plans WHERE product_id = $1`, pid)
}

func (s *shop) orderStatus(oid int64) int64 {
	return s.ID(`SELECT status FROM orders WHERE id = $1`, oid)
}

func (s *shop) balance() string {
	s.T.Helper()
	var v string
	if err := globals.DB.Pool.QueryRow(s.Ctx, `SELECT balance::numeric(20,2)::text FROM asset_accounts WHERE id = $1`, s.acc).Scan(&v); err != nil {
		s.T.Fatal(err)
	}
	return v
}

// near 金额 got 与 want 相差不超过 tol。
func near(t *testing.T, what, got, want, tol string) {
	t.Helper()
	d := money.Parse(got).Sub(money.Parse(want)).Abs()
	if d.GreaterThan(money.Parse(tol)) {
		t.Errorf("%s = %s，应为 %s（允许差 %s）", what, got, want, tol)
	}
}
