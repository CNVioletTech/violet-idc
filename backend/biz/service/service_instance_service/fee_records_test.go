package service_instance_service

// 2.6.1 #110 A10：实例费用记录带「支付方式」「第三方交易号」。
//   - 在线支付 → 渠道代码 + 名字 + 网关交易号；余额 → 「余额」、交易号空；组合支付 → 「余额 + 支付宝」+ 网关交易号；
//   - 没付的单两项都空；已取消 / 已关闭的订单、作废的账单不列；别的实例 / 别的租户的单不列；
//   - 包年包月实例（只有订单、没有账单）也有记录（原 /billing-history 只查账单，永远是空的）。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"

	"github.com/bytedance/sonic"
)

func TestFeePayment(t *testing.T) {
	cases := []struct {
		name               string
		paid               bool
		orderMethod        string
		pays               []feePayRow
		method, label, trn string
	}{
		{"没付", false, "alipay", []feePayRow{{"alipay", "T1"}}, "", "", ""},
		{"余额", true, "balance", []feePayRow{{"balance", ""}}, "balance", "余额", ""},
		{"支付宝", true, "alipay", []feePayRow{{"alipay", " 2026120122001415731508 "}}, "alipay", "支付宝", "2026120122001415731508"},
		{"组合支付", true, "alipay", []feePayRow{{"balance", ""}, {"alipay", "T9"}}, "alipay", "余额 + 支付宝", "T9"},
		{"多笔取最后一笔在线", true, "", []feePayRow{{"wechatpay", "W1"}, {"alipay", "A2"}}, "alipay", "支付宝", "A2"},
		{"没有支付记录退回订单上的方式", true, "balance", nil, "balance", "余额", ""},
		{"都没有", true, "", nil, "", "", ""},
		{"认不出的代码原样", true, "", []feePayRow{{"foo_pay", "F1"}}, "foo_pay", "foo_pay", "F1"},
	}
	for _, tc := range cases {
		m, l, n := feePayment(tc.paid, tc.orderMethod, tc.pays)
		if m != tc.method || l != tc.label || n != tc.trn {
			t.Errorf("%s: got (%q,%q,%q) want (%q,%q,%q)", tc.name, m, l, n, tc.method, tc.label, tc.trn)
		}
	}
	if got := feeDescription("美国双 ISP 2H4G", "monthly"); got != "美国双 ISP 2H4G，月付" {
		t.Errorf("feeDescription = %q", got)
	}
	if got := feeDescription("快照额度 +1", ""); got != "快照额度 +1" {
		t.Errorf("feeDescription 无周期 = %q", got)
	}
}

func TestListFeeRecords(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "fee_u_"+sfx)
	tid := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, "fee_t_"+sfx)
	uid2 := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "fee_u2_"+sfx)
	tid2 := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid2, "fee_t2_"+sfx)
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "fee_c_"+sfx)
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`, "fee_rt_"+sfx)
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, '美国双 ISP', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "fee_p_"+sfx)
	newSI := func(tenant int64) int64 {
		return id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tenant, pid)
	}
	si, siOther, siForeign := newSI(tid), newSI(tid), newSI(tid2)
	t.Cleanup(func() {
		testsupport.PurgeTenant(t, ctx, pool, tid)
		testsupport.PurgeTenant(t, ctx, pool, tid2)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, []int64{uid, uid2})
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
	})

	base := time.Now().Add(-10 * 24 * time.Hour)
	n := 0
	order := func(tenant, inst int64, typ string, status int16, method string, amount string) int64 {
		t.Helper()
		n++
		at := base.Add(time.Duration(n) * time.Hour)
		var paidAt any
		if status == 1 || status == 3 {
			paidAt = at.Add(time.Minute)
		}
		oid := id(`INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, paid_amount, payment_method, paid_at, created_at, remark, admin_notes)
			VALUES ($1, $2, $3, $4::smallint, $5::numeric, $5::numeric, CASE WHEN $4::smallint IN (1, 3) THEN $5::numeric ELSE 0 END, NULLIF($6::text, ''), $7, $8, '客户看不到的订单备注', '管理员备注') RETURNING id`,
			tenant, fmt.Sprintf("SOFEE%s%02d", sfx, n), typ, status, amount, method, paidAt, at)
		// 照真实写法：新购单存商品名，续费 / 变配单存实例名（默认「商品名-订单号」，change_order.go）
		stored := "美国双 ISP（下单时）"
		if typ != "new" && typ != "addon" {
			stored = "美国双 ISP-2026121211582200013164"
		}
		exec(`INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot, unit_price, amount, type, billing_type, billing_cycle)
			VALUES ($1, $2, $3, $6, '{}'::jsonb, '{}'::jsonb, $4, $4, $5, 'prepaid', 'monthly')`, oid, inst, pid, amount, typ, stored)
		return oid
	}
	pay := func(tenant int64, relType string, relID int64, method, trade string, status int16) {
		t.Helper()
		n++
		exec(`INSERT INTO payments (tenant_id, payment_no, type, amount, payment_method, gateway_transaction_id, related_type, related_id, status, paid_at)
			VALUES ($1, $2, 'payment', 1, $3, NULLIF($4::text, ''), $5, $6, $7, NOW())`,
			tenant, fmt.Sprintf("PFEE%s%02d", sfx, n), method, trade, relType, relID, status)
	}

	oNew := order(tid, si, "new", 1, "wechatpay", "42")
	pay(tid, "order", oNew, "wechatpay", "4200002318202612011241035", 1)
	pay(tid, "order", oNew, "alipay", "FAILED-ONE", 2) // 失败的那笔不算
	oRenew := order(tid, si, "renew", 1, "balance", "48")
	pay(tid, "order", oRenew, "balance", "", 1)
	oCombo := order(tid, si, "upgrade", 1, "alipay", "10")
	pay(tid, "order", oCombo, "balance", "", 1)
	pay(tid, "order", oCombo, "alipay", "2026120322001415731508", 1)
	oPending := order(tid, si, "addon", 0, "alipay", "3")
	order(tid, si, "renew", 2, "", "48")      // 已取消：不列
	order(tid, si, "renew", 4, "", "48")      // 已关闭：不列
	order(tid, siOther, "new", 1, "", "99")   // 同租户另一台：不列
	order(tid2, siForeign, "new", 1, "", "1") // 别的租户：不列

	n++
	inv := id(`INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, total_amount, paid_amount, status, due_at, paid_at, created_at)
		VALUES ($1, $2, $3, $4, 5.5, 5.5, 1, $4, $4, $3) RETURNING id`, tid, "INVFEE"+sfx, base, base.Add(24*time.Hour))
	exec(`INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount, billing_type) VALUES ($1, $2, '按量 12-01', 5.5, 'postpaid')`, inv, si)
	pay(tid, "invoice", inv, "balance", "", 1)
	invVoid := id(`INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, total_amount, status, due_at)
		VALUES ($1, $2, $3, $3, 1, 3, $3) RETURNING id`, tid, "INVFEEV"+sfx, base)
	exec(`INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount, billing_type) VALUES ($1, $2, '作废', 1, 'postpaid')`, invVoid, si)

	got := ListFeeRecords(ctx, si, tid, 1, 10)
	if got.Count != 5 || len(got.List) != 5 {
		raw, _ := sonic.Marshal(got)
		t.Fatalf("应有 4 张订单 + 1 张账单，得到 count=%d: %s", got.Count, raw)
	}
	by := map[string]FeeRecord{}
	for _, r := range got.List {
		by[r.Key] = r
	}
	key := func(id int64) string { return fmt.Sprintf("o-%d", id) }
	check := func(k, typ, method, label, trade string) FeeRecord {
		t.Helper()
		r, ok := by[k]
		if !ok {
			t.Fatalf("缺 %s", k)
		}
		if r.Type != typ || r.PaymentMethod != method || r.PaymentMethodName != label || r.TradeNo != trade {
			t.Fatalf("%s: type=%q method=%q name=%q trade=%q，想要 %q %q %q %q", k, r.Type, r.PaymentMethod, r.PaymentMethodName, r.TradeNo, typ, method, label, trade)
		}
		return r
	}
	rn := check(key(oNew), "new", "wechatpay", PayMethodName("wechatpay"), "4200002318202612011241035")
	if rn.Description != "美国双 ISP，月付" || rn.Amount != "42.00" || rn.PaidAt == "" || rn.CreatedAt == "" || rn.Kind != "order" {
		t.Fatalf("新购单字段不对（说明应是商品表里的商品名 + 周期）: %+v", rn)
	}
	// 走查 S7：续费 / 变配单订单项存的是实例名「商品名-订单号」，说明不能带出订单号，和新购同一口径
	rr := check(key(oRenew), "renew", "balance", "余额", "")
	if rr.Description != "美国双 ISP，月付" || strings.Contains(rr.Description, "2026121211582200013164") {
		t.Fatalf("续费单说明应是「商品名，周期」、不带订单号: %q", rr.Description)
	}
	if rc := check(key(oCombo), "upgrade", "alipay", "余额 + "+PayMethodName("alipay"), "2026120322001415731508"); rc.Description != "美国双 ISP，月付" {
		t.Fatalf("变配单说明: %q", rc.Description)
	}
	rp := check(key(oPending), "addon", "", "", "")
	if rp.Status != 0 || rp.PaidAt != "" {
		t.Fatalf("待支付单: %+v", rp)
	}
	ri := check(fmt.Sprintf("i-%d", inv), "invoice", "balance", "余额", "")
	if ri.Description != "按量 12-01" || ri.Amount != "5.50" || ri.OrderNo != "INVFEE"+sfx {
		t.Fatalf("账单行: %+v", ri)
	}
	// 时间倒序：最新的是待支付的加购单
	if got.List[0].Key != key(oPending) {
		t.Fatalf("应按时间倒序，第一条是 %s", got.List[0].Key)
	}
	raw, _ := sonic.Marshal(got)
	for _, secret := range []string{"客户看不到的订单备注", "管理员备注", "FAILED-ONE"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("回包不该带 %q: %s", secret, raw)
		}
	}
	// 商品软删了：商品表里那一行还在，名字照用（不退回成实例名）
	if _, err := pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	for _, r := range ListFeeRecords(ctx, si, tid, 1, 10).List {
		if r.Kind == "order" && r.Description != "美国双 ISP，月付" {
			t.Fatalf("商品软删后说明应照用原商品名: %+v", r)
		}
	}
	// 商品表里取不到名字（order_items.product_id 有外键，行删不掉；这里用空名字走同一条退回路径）：退回订单里存的名字
	if _, err := pool.Exec(ctx, `UPDATE products SET name = '', deleted_at = NULL WHERE id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	if d := byKey(ListFeeRecords(ctx, si, tid, 1, 10), key(oNew)).Description; d != "美国双 ISP（下单时），月付" {
		t.Fatalf("取不到商品名时应退回订单里存的名字: %q", d)
	}
	if _, err := pool.Exec(ctx, `UPDATE products SET name = '美国双 ISP' WHERE id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	// 分页
	if p2 := ListFeeRecords(ctx, si, tid, 2, 2); p2.Count != 5 || len(p2.List) != 2 {
		t.Fatalf("分页不对: count=%d len=%d", p2.Count, len(p2.List))
	}
	// 租户对不上：什么都没有
	if wrong := ListFeeRecords(ctx, si, tid2, 1, 10); wrong.Count != 0 || len(wrong.List) != 0 {
		t.Fatalf("租户对不上不该有记录: %+v", wrong)
	}
}

func byKey(l FeeRecordList, k string) FeeRecord {
	for _, r := range l.List {
		if r.Key == k {
			return r
		}
	}
	return FeeRecord{}
}
