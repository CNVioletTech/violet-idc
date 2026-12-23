package payment_service

// 退款以后订单和机器怎么办（pay-05、pay-06、exec-13）：
//   - 只有新购单全额退款才终止机器；退续费单、升降配单只退钱，并告诉管理员还剩什么没动；
//   - 全额退款按整张订单算，组合支付只退其中一笔不算；
//   - 机器已经过户给别人、或还有别的有效付款的，不终止。

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

const codeRefundTransferred = 60848

// buyInstance 一张已付清的新购单和它开出来的机器（余额付 100）。
func (e *gwEnv) buyInstance() (oid, si int64, payNo string) {
	e.t.Helper()
	si = e.newInstance("88")
	oid = e.newOrder("100")
	e.linkNew(oid, si)
	e.fund("100")
	return oid, si, e.payBalance(oid)
}

// linkNew 把机器挂成这张新购单开出来的。
func (e *gwEnv) linkNew(oid, si int64) {
	e.t.Helper()
	e.r4Exec(`INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot, quantity, unit_price, amount, type, billing_type, billing_cycle)
		SELECT $1, $2, product_id, 'gw', '{}'::jsonb, '{}'::jsonb, 1, 100, 100, 'new', 'prepaid', 'monthly' FROM service_instances WHERE id = $2`, oid, si)
	e.r4Exec(`UPDATE orders SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('provisioned_at', NOW()::text) WHERE id = $1`, oid)
}

// fund 给客户的现金余额加钱，没有账户就先开一个。
func (e *gwEnv) fund(amount string) {
	e.t.Helper()
	if textOf(e, `SELECT COUNT(*)::text FROM asset_accounts WHERE tenant_id = $1`, e.tenantID) == "0" {
		e.seedCash("0")
	}
	e.addCash(amount)
}

func (e *gwEnv) payBalance(oid int64) string {
	e.t.Helper()
	if r, rc := e.payWith("balance", oid); rc != code.OrderSuccess {
		e.t.Fatalf("前提：余额付款 code=%d %+v", rc, r)
	}
	return textOf(e, `SELECT payment_no FROM payments WHERE related_type = 'order' AND related_id = $1 AND status = 1 ORDER BY id DESC LIMIT 1`, oid)
}

func (e *gwEnv) siStatus(si int64) string {
	return textOf(e, `SELECT status::text FROM service_instances WHERE id = $1`, si)
}

// refundAll 客户申请退这张支付单的 amount，管理员通过。返回退款单、审批的码、提示的键。
func (e *gwEnv) refundAll(no, amount string) (rid int64, rc int, keys []string) {
	e.t.Helper()
	if rc := e.r4Customer(no, amount, "balance"); rc != code.RefundSuccess {
		e.t.Fatalf("申请退款 code=%d", rc)
	}
	rid = e.r4Last(no)
	rc = e.r4Approve(rid)
	return rid, rc, e.noticeKeys(rid)
}

func (e *gwEnv) noticeKeys(rid int64) (keys []string) {
	for _, n := range RefundNotices(e.ctx, "zh", rid) {
		if n.Message == "" || strings.Contains(n.Message, "{") || strings.HasPrefix(n.Message, "refund.notice.") {
			e.t.Errorf("提示 %s 没有拼出话来：%q", n.Key, n.Message)
		}
		keys = append(keys, n.Key)
	}
	return keys
}

func sameKeys(got []string, want ...string) bool {
	return strings.Join(got, ",") == strings.Join(want, ",")
}

// 退续费单、升配单：钱退、订单变已退款，机器照常用，并告诉管理员到期日 / 规格没动。
func TestRefundOrder_ChangeOrderKeepsMachine(t *testing.T) {
	for _, c := range []struct{ name, setup, notice string }{
		{"续费单", ``, "renew_kept"},
		{"续费单，上游还没续", `UPDATE service_instances SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('pending_defer', jsonb_build_object('owed_from', to_jsonb(NOW() + interval '1 month'))) WHERE id = $1`, "renew_upstream_pending"},
		{"续费单，上游先续了一期、还没续满", `UPDATE service_instances SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('pending_defer', jsonb_build_object('owed_from', to_jsonb(NOW()), 'upstream_due', to_jsonb(expires_at - interval '3 days'))) WHERE id = $1`, "renew_upstream_pending"},
		{"续费单，上游已经续满", `UPDATE service_instances SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('pending_defer', jsonb_build_object('owed_from', to_jsonb(NOW()), 'upstream_due', to_jsonb(expires_at + interval '1 day'))) WHERE id = $1`, "renew_kept"},
		{"升配单", `UPDATE order_items SET type = 'upgrade' WHERE service_instance_id = $1 AND type = 'renew'`, "spec_kept"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			e.cleanRefunds()
			_, si, _ := e.buyInstance()
			oid := e.renewOrder(si)
			e.fund("88")
			no := e.payBalance(oid)
			if c.setup != "" {
				e.r4Exec(c.setup, si)
			}
			before := textOf(e, `SELECT expires_at::text FROM service_instances WHERE id = $1`, si)
			if rc := e.r4Customer(no, "88", "balance"); rc != code.RefundSuccess {
				t.Fatalf("申请退款 code=%d", rc)
			}
			rid := e.r4Last(no)
			if k := e.noticeKeys(rid); !sameKeys(k, c.notice) {
				t.Errorf("审批之前就应该提醒 %s，得到 %v", c.notice, k)
			}
			if rc := e.r4Approve(rid); rc != code.RefundSuccess {
				t.Fatalf("审批 code=%d", rc)
			}
			if s := e.siStatus(si); s != "1" {
				t.Errorf("只退了%s，机器应照常用，status=%s", c.name, s)
			}
			if textOf(e, `SELECT expires_at::text FROM service_instances WHERE id = $1`, si) != before {
				t.Error("到期日不自动改")
			}
			if e.orderStatus(oid) != 3 || e.cashBalance() != "88.00" {
				t.Errorf("钱应退回、订单应变已退款：订单=%d 余额=%s", e.orderStatus(oid), e.cashBalance())
			}
			if k := e.noticeKeys(rid); !sameKeys(k, c.notice) {
				t.Errorf("通过以后应留着提示 %s，得到 %v", c.notice, k)
			}
			if n := e.opsNoticeCount(e.orderNo(oid)); n != 1 {
				t.Errorf("应提醒管理员一次，得到 %d", n)
			}
		})
	}
}

// 对照：新购单全额退款，机器照常终止，没有多余的提示；退一部分不终止。
func TestRefundOrder_NewOrderStillTerminates(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	oid, si, no := e.buyInstance()
	if _, rc, k := e.refundAll(no, "40"); rc != code.RefundSuccess || e.siStatus(si) != "1" || e.orderStatus(oid) != 1 || len(k) != 0 {
		t.Errorf("退一部分：code=%d 机器=%s 订单=%d 提示=%v", rc, e.siStatus(si), e.orderStatus(oid), k)
	}
	if _, rc, k := e.refundAll(no, "60"); rc != code.RefundSuccess || e.siStatus(si) != "4" || e.orderStatus(oid) != 3 || len(k) != 0 {
		t.Errorf("退完：code=%d 机器=%s 订单=%d 提示=%v", rc, e.siStatus(si), e.orderStatus(oid), k)
	}
	if e.cashBalance() != "100.00" {
		t.Errorf("余额 %s", e.cashBalance())
	}
}

// 组合支付（余额 30 + 渠道 70）：只退一笔，订单、机器都不动，佣金只按三成冲；两笔都退完才算全退。
func TestRefundOrder_CombinedNeedsAllPayments(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	comm := e.withReferral()
	a := e.newSwPay("t_ros_a")
	si := e.newInstance("88")
	combo := func() (int64, string, string) {
		oid := e.newOrder("100")
		e.linkNew(oid, si)
		e.r4Exec(`UPDATE asset_accounts SET balance = 0 WHERE tenant_id = $1`, e.tenantID)
		e.fund("30")
		r, rc := e.payWith("balance+"+a.name, oid)
		if rc != code.OrderSuccess || !handleGatewayPaid(e.ctx, a.name, r.PaymentNo, "T"+r.PaymentNo, "70.00") || e.orderStatus(oid) != 1 {
			t.Fatalf("前提：组合付清 code=%d", rc)
		}
		return oid, textOf(e, `SELECT payment_no FROM payments WHERE related_type = 'order' AND related_id = $1 AND payment_method = 'balance' AND status = 1`, oid), r.PaymentNo
	}
	oid, bal, gw := combo()
	first := comm(oid)
	_, rc, k := e.refundAll(bal, "30")
	if rc != code.RefundSuccess || e.orderStatus(oid) != 1 || e.siStatus(si) != "1" {
		t.Errorf("只退了 30：code=%d 订单=%d 机器=%s", rc, e.orderStatus(oid), e.siStatus(si))
	}
	if !sameKeys(k, "order_partial") {
		t.Errorf("应说明整单还没退完：%v", k)
	}
	if n := e.opsNoticeCount(e.orderNo(oid)); n != 0 {
		t.Errorf("只是说明，不用给管理员发提醒，得到 %d", n)
	}
	if want := textOf(e, `SELECT ($1::numeric * 0.7)::numeric(10,2)::text`, first); comm(oid) != want {
		t.Errorf("佣金 %s 退三成后应剩 %s，得到 %s", first, want, comm(oid))
	}
	if _, rc, k := e.refundAll(gw, "70"); rc != code.RefundSuccess || e.orderStatus(oid) != 3 || e.siStatus(si) != "4" || len(k) != 0 {
		t.Errorf("两笔都退完：code=%d 订单=%d 机器=%s 提示=%v", rc, e.orderStatus(oid), e.siStatus(si), k)
	}
	if comm(oid) != "0.00" {
		t.Errorf("全退后佣金应冲完，得到 %s", comm(oid))
	}

	// 两笔同时通过：也只算一次全退，机器照样终止
	e.r4Exec(`UPDATE service_instances SET status = 1, terminated_at = NULL WHERE id = $1`, si)
	e.r4Exec(`UPDATE order_items SET service_instance_id = NULL WHERE order_id = $1`, oid)
	oid, bal, gw = combo()
	var rids []int64
	for no, amt := range map[string]string{bal: "30", gw: "70"} {
		if rc := e.r4Customer(no, amt, "balance"); rc != code.RefundSuccess {
			t.Fatalf("申请退款 code=%d", rc)
		}
		rids = append(rids, e.r4Last(no))
	}
	var wg sync.WaitGroup
	for _, rid := range rids {
		wg.Add(1)
		go func() { defer wg.Done(); e.r4Approve(rid) }()
	}
	wg.Wait()
	if e.orderStatus(oid) != 3 || e.siStatus(si) != "4" {
		t.Errorf("两笔同时退完：订单=%d 机器=%s", e.orderStatus(oid), e.siStatus(si))
	}
}

// 机器已经过户给别人：原主人不能再申请退款；过户前就申请了的，通过时只退钱，不动新主人的机器。
func TestRefundOrder_TransferredMachineUntouched(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	oid, si, no := e.buyInstance()
	if rc := e.r4Customer(no, "100", "balance"); rc != code.RefundSuccess {
		t.Fatalf("申请退款 code=%d", rc)
	}
	rid := e.r4Last(no)
	_, other := routefix.New(t).Tenant("ros")
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, e.tenantID)
	})
	e.r4Exec(`UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, other)
	if rc := e.r4Approve(rid); rc != code.RefundSuccess {
		t.Fatalf("审批 code=%d", rc)
	}
	if e.siStatus(si) != "1" || e.cashBalance() != "100.00" || e.orderStatus(oid) != 3 {
		t.Errorf("机器=%s（应不动）余额=%s 订单=%d", e.siStatus(si), e.cashBalance(), e.orderStatus(oid))
	}
	if k := e.noticeKeys(rid); !sameKeys(k, "instance_transferred") {
		t.Errorf("提示 %v", k)
	}

	// 已经过户的：再申请直接拒绝；没过户的机器不受影响
	oid2 := e.newOrder("50")
	e.linkNew(oid2, si)
	e.fund("50")
	no2 := e.payBalance(oid2)
	if rc := e.r4Customer(no2, "50", "balance"); rc != codeRefundTransferred {
		t.Errorf("机器已过户，申请退款应回 %d，得到 %d", codeRefundTransferred, rc)
	}
	e.r4Exec(`UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, e.tenantID)
	if rc := e.r4Customer(no2, "50", "balance"); rc != code.RefundSuccess {
		t.Errorf("对照：没过户的应能申请，code=%d", rc)
	}
}

// 新购单退了，但机器后来续过费（续费单、到期自动续费都算）：不终止，告诉管理员；续费单也退掉以后才说「没有有效订单了」。
func TestRefundOrder_OtherPaymentsKeepMachine(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	_, si, no := e.buyInstance()
	rn := e.renewOrder(si)
	e.fund("88")
	rnPay := e.payBalance(rn)
	rid, rc, k := e.refundAll(no, "100")
	if rc != code.RefundSuccess || e.siStatus(si) != "1" || !sameKeys(k, "instance_kept") {
		t.Errorf("还有续费单：code=%d 机器=%s 提示=%v", rc, e.siStatus(si), k)
	}
	if m := joinMessages(RefundNotices(e.ctx, "zh", rid)); !strings.Contains(m, e.orderNo(rn)) {
		t.Errorf("应说清是哪张订单：%s", m)
	}
	if _, _, k := e.refundAll(rnPay, "88"); e.siStatus(si) != "1" || !sameKeys(k, "renew_kept", "instance_unpaid") {
		t.Errorf("续费单也退了：机器=%s 提示=%v", e.siStatus(si), k)
	}

	_, si, no = e.buyInstance()
	e.r4Exec(`INSERT INTO transaction_records (tenant_id, type, amount, related_type, related_id, description) VALUES ($1, 'deduct', -88, 'renewal', $2, '自动续费')`, e.tenantID, si)
	if _, _, k := e.refundAll(no, "100"); e.siStatus(si) != "1" || !sameKeys(k, "instance_kept") {
		t.Errorf("自动续过费：机器=%s 提示=%v", e.siStatus(si), k)
	}
}

// 组合支付冻过又退回的余额不是实付：退回时那张余额支付单也变成「已退款」，但没有退款记录。
// 算进去的话，付 100、退 100 仍是「没退完」：钱退了，订单还是已支付、机器照跑、佣金没冲完。
func TestRefundOrder_ReleasedHoldNotCounted(t *testing.T) {
	for _, c := range []struct {
		name string
		pay  func(t *testing.T, e *gwEnv, a, b *swPay, oid int64) string // 返回付清订单的那张支付单
	}{
		{"组合支付下单失败、余额当场退回，再用渠道付清", func(t *testing.T, e *gwEnv, a, b *swPay, oid int64) string {
			a.setCreateErr(errors.New("网关下单失败"))
			if _, rc := e.payWith("balance+"+a.name, oid); rc == code.OrderSuccess {
				t.Fatal("前提：组合支付应失败")
			}
			a.setCreateErr(nil)
			r, _ := e.payWith(a.name, oid)
			return r.PaymentNo
		}},
		{"先开整单的码，再点余额 + 另一渠道，最后付前面那张码", func(t *testing.T, e *gwEnv, a, b *swPay, oid int64) string {
			r, _ := e.payWith(a.name, oid)
			if _, rc := e.payWith("balance+"+b.name, oid); rc != code.OrderSuccess {
				t.Fatalf("前提：余额 + 渠道 code=%d", rc)
			}
			return r.PaymentNo
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			e.cleanRefunds()
			comm := e.withReferral()
			a, b := e.newSwPay("t_rel_a"), e.newSwPay("t_rel_b")
			si := e.newInstance("88")
			oid := e.newOrder("100")
			e.linkNew(oid, si)
			e.fund("30")
			no := c.pay(t, e, a, b, oid)
			if !handleGatewayPaid(e.ctx, a.name, no, "T"+no, "100.00") || e.orderStatus(oid) != 1 || e.cashBalance() != "30.00" {
				t.Fatalf("前提：渠道付清、余额退回；订单=%d 余额=%s", e.orderStatus(oid), e.cashBalance())
			}
			if n := textOf(e, `SELECT count(*)::text FROM payments WHERE related_type = 'order' AND related_id = $1 AND status = 4`, oid); n != "1" {
				t.Fatalf("前提：应有一张退回的余额支付单，有 %s 张", n)
			}
			_, rc, k := e.refundAll(no, "100")
			if rc != code.RefundSuccess || e.orderStatus(oid) != 3 || e.siStatus(si) != "4" || comm(oid) != "0.00" {
				t.Errorf("整单退完：code=%d 订单=%d（应 3）机器=%s（应 4）佣金剩 %s 提示=%v", rc, e.orderStatus(oid), e.siStatus(si), comm(oid), k)
			}
		})
	}
}

// 新购单退了，但机器付过账单（后付费的月账单、管理员手工出的）：也算有效付款，不终止，提示里写清是哪张账单。
// 没付的、作废的、别的机器的、金额是 0 的账单都不算。
func TestRefundOrder_PaidInvoiceKeepsMachine(t *testing.T) {
	for _, c := range []struct {
		name           string
		status         int
		paid, item     string
		otherMachine   bool
		machine, notes string
	}{
		{"付过的", 1, "88", "88", false, "1", "instance_kept"},
		{"还没付", 0, "0", "88", false, "4", ""},
		{"退过款、已作废", 3, "0", "88", false, "4", ""},
		{"付过，但这台机器那一行是 0", 1, "88", "0", false, "4", ""},
		{"付过，但是别的机器的", 1, "88", "88", true, "4", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			e.cleanRefunds()
			_, si, no := e.buyInstance()
			target := si
			if c.otherMachine {
				target = e.newInstance("88")
			}
			invNo := e.invoice(target, c.status, c.paid, c.item)
			rid, rc, k := e.refundAll(no, "100")
			var want []string
			if c.notes != "" {
				want = append(want, c.notes)
			}
			if rc != code.RefundSuccess || e.siStatus(si) != c.machine || !sameKeys(k, want...) {
				t.Fatalf("code=%d 机器=%s 提示=%v，应为 机器=%s 提示=%v", rc, e.siStatus(si), k, c.machine, want)
			}
			if m := joinMessages(RefundNotices(e.ctx, "zh", rid)); c.notes != "" && !strings.Contains(m, invNo) {
				t.Errorf("应说清是哪张账单：%s", m)
			}
		})
	}
}

// invoice 给机器出一张账单，返回账单号。
func (e *gwEnv) invoice(si int64, status int, paid, item string) string {
	e.t.Helper()
	no := fmt.Sprintf("ROS%d", time.Now().UnixNano())
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, total_amount, subtotal, paid_amount, status, due_at)
		VALUES ($1, $2, NOW(), NOW() + interval '1 month', 88, 88, $3::numeric, $4, NOW()) RETURNING id`, e.tenantID, no, paid, status).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id = $1`, id) })
	e.r4Exec(`INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount, billing_type) VALUES ($1, $2, '周期费用', $3::numeric, 'postpaid')`, id, si, item)
	return no
}

// 系统自动退款（域名、邮箱没办成）走同一个判断：整单退完才终止新购的机器；退一部分、退的是续费单，机器都不动。
func TestRefundOrder_AutoRefundSameRule(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	oid, si, _ := e.buyInstance()
	for i, c := range []struct {
		amount, machine string
		order           int
	}{{"40", "1", 1}, {"60", "4", 3}} {
		if _, err := RefundOrderPartToBalance(e.ctx, oid, c.amount, "没办成", fmt.Sprintf("[t:%d:%d]", oid, i)); err != nil {
			t.Fatal(err)
		}
		if e.siStatus(si) != c.machine || e.orderStatus(oid) != c.order {
			t.Errorf("退 %s：机器=%s 订单=%d", c.amount, e.siStatus(si), e.orderStatus(oid))
		}
	}
	// 订单里没花钱的机器：退的是没办成的那部分，机器已经交付了，不因为钱退完了就终止
	oid, si, _ = e.buyInstance()
	e.r4Exec(`UPDATE order_items SET amount = 0 WHERE order_id = $1`, oid)
	if _, err := RefundOrderPartToBalance(e.ctx, oid, "100", "没办成", fmt.Sprintf("[t:%d]", oid)); err != nil || e.siStatus(si) != "1" {
		t.Errorf("赠送的机器不应终止：%v 机器=%s", err, e.siStatus(si))
	}
	_, si, _ = e.buyInstance()
	rn := e.renewOrder(si)
	e.fund("88")
	e.payBalance(rn)
	if _, err := RefundOrderPartToBalance(e.ctx, rn, "88", "没办成", fmt.Sprintf("[t:%d]", rn)); err != nil {
		t.Fatal(err)
	}
	if e.siStatus(si) != "1" || e.orderStatus(rn) != 3 {
		t.Errorf("自动退续费单：机器=%s 订单=%d", e.siStatus(si), e.orderStatus(rn))
	}
	if n := e.opsNoticeCount(e.orderNo(rn)); n != 1 {
		t.Errorf("应提醒管理员一次，得到 %d", n)
	}
}

// 机器变了、没算进订单的那笔（instance_changed）：按没办成处理，只退钱。
func TestRefundOrder_InstanceChangedOnlyRefundsMoney(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a := e.newSwPay("t_ros_chg")
	si := e.newInstance("88")
	oid := e.renewOrder(si)
	no := e.mustPend(a.name, oid)
	e.reprice(si)
	before := e.months(si)
	if !handleGatewayPaid(e.ctx, a.name, no, "T"+no, "88.00") || e.duplicateReason(no) != "instance_changed" {
		t.Fatalf("前提：机器变了，钱没算进订单，原因=%q", e.duplicateReason(no))
	}
	_, rc, k := e.refundAll(no, "88")
	if rc != code.RefundSuccess || e.siStatus(si) != "1" || e.months(si) != before || e.orderStatus(oid) == 3 || len(k) != 0 {
		t.Errorf("code=%d 机器=%s 到期 %d→%d 个月 订单=%d 提示=%v", rc, e.siStatus(si), before, e.months(si), e.orderStatus(oid), k)
	}
}

// 对照：取消没付的订单，不受这些改动影响。
// 2.6.3.1 以前同一张订单付了两次，两张支付单都记成功、没有「多收」的标记，订单上只记了一份。退掉多收的那张，
// 客户还有一份钱在，不算退完；两张都退了才算。
func TestRefundOrder_OldUnmarkedDoublePayment(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	oid, si, first := e.buyInstance()
	dup := e.r4Payment(oid, 1, `{}`)
	e.r4Exec(`UPDATE payments SET amount = 100, foreign_amount = 100 WHERE payment_no = $1`, dup)
	if _, rc, k := e.refundAll(dup, "100"); rc != code.RefundSuccess || e.orderStatus(oid) != 1 || e.siStatus(si) != "1" || !sameKeys(k, "order_partial") {
		t.Fatalf("只退多收的那张：code=%d 订单=%d 机器=%s 提示=%v，订单和机器都不该动", rc, e.orderStatus(oid), e.siStatus(si), k)
	}
	if _, rc, _ := e.refundAll(first, "100"); rc != code.RefundSuccess || e.orderStatus(oid) != 3 || e.siStatus(si) != "4" {
		t.Errorf("两张都退完：code=%d 订单=%d 机器=%s，应已退款、终止", rc, e.orderStatus(oid), e.siStatus(si))
	}
}

// 组合支付的两笔同时通过退款，佣金两笔都要冲到。先锁住佣金那一行，让两边都读到旧数再抢着改。
func TestRefundOrder_CommissionBothReversedConcurrently(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	comm := e.withReferral()
	a := e.newSwPay("t_ros_commrace")
	oid := e.newOrder("100")
	e.fund("30")
	r, rc := e.payWith("balance+"+a.name, oid)
	if rc != code.OrderSuccess || !handleGatewayPaid(e.ctx, a.name, r.PaymentNo, "T"+r.PaymentNo, "70.00") || !strings.HasPrefix(comm(oid), "3.") {
		t.Fatalf("前提：付清并记了佣金 code=%d 佣金=%s", rc, comm(oid))
	}
	bal := textOf(e, `SELECT payment_no FROM payments WHERE related_type = 'order' AND related_id = $1 AND payment_method = 'balance' AND status = 1`, oid)
	var rids []int64
	for _, p := range [][2]string{{bal, "30"}, {r.PaymentNo, "70"}} {
		if rc := e.r4Customer(p[0], p[1], "balance"); rc != code.RefundSuccess {
			t.Fatalf("前提：申请退款 code=%d", rc)
		}
		rids = append(rids, e.r4Last(p[0]))
	}
	tx, err := globals.DB.Pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(e.ctx, `SELECT 1 FROM referral_commissions WHERE order_id = $1 FOR UPDATE`, oid); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, rid := range rids {
		wg.Add(1)
		go func() { defer wg.Done(); e.r4Approve(rid) }()
	}
	e.waitBlocked("UPDATE referral_commissions", 2)
	_ = tx.Rollback(e.ctx)
	wg.Wait()
	if e.orderStatus(oid) != 3 || comm(oid) != "0.00" {
		t.Errorf("整单退完：订单=%d 佣金还剩 %s，应冲到 0", e.orderStatus(oid), comm(oid))
	}
}

// waitBlocked 等到本库有 n 条含 sql 的语句正在等锁。
func (e *gwEnv) waitBlocked(sql string, n int) {
	e.t.Helper()
	for i := 0; i < 100; i++ {
		if textOf(e, `SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'
			AND query LIKE '%' || $1::text || '%'`, sql) == strconv.Itoa(n) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("前提：没等到 %d 条「%s」在等锁", n, sql)
}

func TestRefundOrder_CancelUnaffected(t *testing.T) {
	e := newGwEnv(t)
	si := e.newInstance("88")
	oid := e.renewOrder(si)
	if _, rc := order_service.Get().CancelOrder(e.ctx, e.reqCtx(""), &order.CancelOrderReq{Id: oid}); rc != code.OrderSuccess || e.orderStatus(oid) != 2 || e.siStatus(si) != "1" {
		t.Errorf("code=%d 订单=%d 机器=%s", rc, e.orderStatus(oid), e.siStatus(si))
	}
}

// withReferral 打开推广佣金并给这个客户挂一个推荐人，返回查某张订单佣金的函数。
func (e *gwEnv) withReferral() func(oid int64) string {
	e.t.Helper()
	pool := globals.DB.Pool
	var ref int64
	if err := pool.QueryRow(e.ctx, `INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`, fmt.Sprintf("ros_%d", e.userID)).Scan(&ref); err != nil {
		e.t.Fatal(err)
	}
	var old *string
	_ = pool.QueryRow(e.ctx, `SELECT value FROM config WHERE key = 'referral.enabled'`).Scan(&old)
	if old == nil {
		e.t.Fatal(errors.New("库里没有 referral.enabled 这个设置"))
	}
	e.r4Exec(`UPDATE config SET value = 'true' WHERE key = 'referral.enabled'`)
	e.t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `UPDATE config SET value = $1 WHERE key = 'referral.enabled'`, *old)
		_, _ = pool.Exec(ctx, `DELETE FROM referral_commissions WHERE referrer_user_id = $1`, ref)
		_, _ = pool.Exec(ctx, `DELETE FROM referrals WHERE referrer_user_id = $1`, ref)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, ref)
	})
	e.r4Exec(`INSERT INTO referrals (referrer_user_id, referee_user_id) VALUES ($1, $2)`, ref, e.userID)
	return func(oid int64) string {
		return textOf(e, `SELECT COALESCE((SELECT amount::numeric(10,2)::text FROM referral_commissions WHERE order_id = $1), '没记')`, oid)
	}
}
