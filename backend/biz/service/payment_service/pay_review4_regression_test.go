package payment_service

// 后台「退回多收的钱」第四轮复核（2.6.3.1）：复核员 repro4 的 11 条复现改写成正式用例。
// 原样保留的是复核员核过、没问题的口径（钉住不回退）；四-P2-1 / 四-P2-2 / 四-P2-3 / 既-1 四条按修后的规矩改了断言：
//   - R4b 客户先部分退过：后台按钮能退剩下的钱（金额 = 可退余额），退完以后 60835；
//   - R4h 外币收款：按钮只能退到余额，原路退回回 60846、不建单；
//   - R4j 客户端退款记录不带发起管理员的信息；
//   - R4k 渠道统计不把没算进订单那笔的退款算成订单退款。
// 复用 duplicate_refund_test.go 的帮手：newGwEnv / dupPayment / callDupRefund / tryDupRefund / refundable / newRefundAdmin / newSwPay 等。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/channel_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/plugin"

	"github.com/jackc/pgx/v5"
)

// ---------------- 帮手 ----------------

func (e *gwEnv) r4Approve(rid int64) int {
	_, rc := Get().AdminApproveRefund(e.ctx, e.reqCtx(""), &payment.AdminApproveRefundReq{Id: rid})
	return rc
}

func (e *gwEnv) r4Reject(rid int64) int {
	_, rc := Get().AdminRejectRefund(e.ctx, e.reqCtx(""), &payment.AdminRejectRefundReq{Id: rid, RejectReason: "r4 驳回"})
	return rc
}

// r4Customer 客户自己调客户端「申请退款」接口（新控制台没页面，但接口在）。
func (e *gwEnv) r4Customer(no, amount, method string) int {
	return e.r4CustomerID(e.paymentID(no), amount, method)
}

// r4CustomerID 同 r4Customer，按支付单 ID，不调 t.Fatal，可以在别的 goroutine 里用。
func (e *gwEnv) r4CustomerID(pid int64, amount, method string) int {
	m := method
	_, rc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{
		PaymentId: pid, RefundAmount: amount, Reason: "客户自己申请", RefundMethod: &m})
	return rc
}

type r4Refund struct {
	id     int64
	status int
	amount string
}

func (e *gwEnv) r4Refunds(no string) []r4Refund {
	e.t.Helper()
	rows, err := globals.DB.Pool.Query(e.ctx, `SELECT id, status, amount::numeric(20,2)::text FROM refunds WHERE payment_id = $1 ORDER BY id`, e.paymentID(no))
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []r4Refund
	for rows.Next() {
		var r r4Refund
		if err := rows.Scan(&r.id, &r.status, &r.amount); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// r4Open 这张支付单上没被驳回的退款单金额合计（在退 + 已退）。
func (e *gwEnv) r4Open(no string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(SUM(amount), 0)::numeric(20,2)::text FROM refunds WHERE payment_id = $1 AND status <> 4`, e.paymentID(no)).Scan(&s)
	return s
}

func (e *gwEnv) r4Last(no string) int64 {
	rs := e.r4Refunds(no)
	if len(rs) == 0 {
		e.t.Fatalf("支付单 %s 没有退款单", no)
	}
	return rs[len(rs)-1].id
}

func (e *gwEnv) r4Exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := globals.DB.Pool.Exec(e.ctx, sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

// r4Payment 直接插一张支付单（状态 / extra 自定），用来扫条件判断。
func (e *gwEnv) r4Payment(oid int64, status int, extra string) string {
	e.t.Helper()
	no := fmt.Sprintf("PR4%d", time.Now().UnixNano())
	e.r4Exec(`INSERT INTO payments (payment_no, tenant_id, type, amount, currency, foreign_amount, payment_method, payment_gateway,
	            related_type, related_id, status, paid_at, extra, created_at, updated_at)
	          VALUES ($1, $2, 'pay', 88, 'CNY', 88, 'alipay', 'alipay', 'order', $3, $4, NOW(), $5::jsonb, NOW(), NOW())`,
		no, e.tenantID, oid, status, extra)
	return no
}

// r4Coupon 一张券（第三轮 r3Coupon 的拷贝，换个名字免得和第三轮的复现文件撞名）。
func (e *gwEnv) r4Coupon() int64 {
	e.t.Helper()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var tplID, cid int64
	if err := pool.QueryRow(e.ctx, `INSERT INTO coupon_templates (name, type, value, status) VALUES ($1, 'fixed', 12, 1) RETURNING id`,
		fmt.Sprintf("rv4-%d", ts)).Scan(&tplID); err != nil {
		e.t.Fatal(err)
	}
	if err := pool.QueryRow(e.ctx, `INSERT INTO coupons (template_id, tenant_id, code, status, discount_amount, valid_from, valid_to)
		VALUES ($1, $2, $3, 1, 12, NOW() - interval '1 day', NOW() + interval '30 days') RETURNING id`,
		tplID, e.tenantID, fmt.Sprintf("RV4%d", ts)).Scan(&cid); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `UPDATE orders SET coupon_id = NULL WHERE coupon_id = $1`, cid)
		_, _ = pool.Exec(ctx, `DELETE FROM coupons WHERE id = $1`, cid)
		_, _ = pool.Exec(ctx, `DELETE FROM coupon_templates WHERE id = $1`, tplID)
	})
	return cid
}

// recPay 假渠道：在 swPay 的基础上把审批时收到的退款请求记下来（看原路退回时给渠道的金额）。
type recPay struct {
	*swPay
	rmu  sync.Mutex
	reqs []plugin.RefundRequest
}

func (p *recPay) Refund(_ context.Context, req plugin.RefundRequest) (string, error) {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	p.reqs = append(p.reqs, req)
	return "GWR" + req.RefundNo, nil
}

func (e *gwEnv) newRecPay(name string) *recPay {
	e.t.Helper()
	fake := &recPay{swPay: &swPay{name: name, paid: map[string]string{}}}
	if !plugin.Replace(fake) {
		e.t.Fatal("register fake plugin failed")
	}
	e.t.Cleanup(func() { plugin.Unregister(name) })
	if err := e.pm.SetEnabled(e.ctx, name, true); err != nil {
		e.t.Fatal(err)
	}
	return fake
}

// ---------------- 1. 能不能多退钱 ----------------

// R4a 客户先申请、管理员再点；管理员先点、客户再申请。两边都只能有一张在退的整笔退款，总额不超过 88。
func TestR4a_CustomerAndButton_EitherOrder_NoOverRefund(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()

	oid, pa, pb := e.dupPayment("r4a1")
	c1 := e.r4Customer(pb, "88", "balance")
	b1, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	d1, l1 := e.refundable(pb)
	a1 := e.r4Approve(e.r4Last(pb))
	b2, _ := e.callDupRefund(admin, e.paymentID(pb), `{}`)
	t.Logf("客户先申请 88：客户 code=%d；管理员点 code=%d；能退标记 详情=%v 列表=%v；审批客户那张 code=%d；之后再点 code=%d；退款单 %+v；余额 %s；订单 %d；A %d B %d",
		c1, b1, d1, l1, a1, b2, e.r4Refunds(pb), e.cashBalance(), e.orderStatus(oid), e.paymentStatus(pa), e.paymentStatus(pb))
	if c1 != code.RefundSuccess || b1 != code.RefundAlreadyExists || d1 || l1 || a1 != code.RefundSuccess || b2 != code.RefundAlreadyExists {
		t.Fatal("客户先申请时管理员应被 60835 挡住，能退标记应为 false")
	}
	if len(e.r4Refunds(pb)) != 1 || e.cashBalance() != "88.00" || e.orderStatus(oid) != 1 || e.paymentStatus(pa) != 1 || e.paymentStatus(pb) != 4 {
		t.Fatal("只退一次 88；客户自己申请的那张也只退钱、不动订单")
	}

	_, _, pb2 := e.dupPayment("r4a2")
	b3, _ := e.callDupRefund(admin, e.paymentID(pb2), `{"refund_method":"balance"}`)
	c2 := e.r4Customer(pb2, "88", "balance")
	c3 := e.r4Customer(pb2, "0.01", "original")
	t.Logf("管理员先点：code=%d；客户再申请 88 code=%d、0.01 code=%d；在退合计 %s", b3, c2, c3, e.r4Open(pb2))
	if b3 != code.RefundSuccess || c2 != code.RefundAmountExceeded || c3 != code.RefundAmountExceeded || e.r4Open(pb2) != "88.00" {
		t.Fatal("管理员先点以后，客户再申请任何金额都应超额被拒")
	}
}

// R4b（四-P2-2）客户先部分退了 10（已到账）：后台按钮照样显示，点了按可退余额 78 建单（不让填金额），批完整笔退清、支付单已退款，
// 之后按钮不再显示、再点回 60835。客户那 10 还在审（没到账）时，按钮不显示、点了回 60835（有在退的）。
func TestR4b_CustomerPartialRefunded_ButtonRefundsRemainder(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	oid, pa, pb := e.dupPayment("r4b")
	c1 := e.r4Customer(pb, "10", "balance")
	b0, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	d0, l0 := e.refundable(pb)
	a1 := e.r4Approve(e.r4Last(pb))
	d1, l1 := e.refundable(pb)
	b1, data := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	rs := e.r4Refunds(pb)
	a2 := e.r4Approve(e.r4Last(pb))
	d2, l2 := e.refundable(pb)
	b2, _ := e.callDupRefund(admin, e.paymentID(pb), `{}`)
	t.Logf("客户申请 10：%d；还在审时按钮 %d、标记 %v/%v；批了 %d；之后标记 %v/%v、按钮 %d data=%v；退款单 %+v；批 %d；之后标记 %v/%v、再点 %d；B=%d 订单=%d A=%d 余额 %s",
		c1, b0, d0, l0, a1, d1, l1, b1, data, rs, a2, d2, l2, b2, e.paymentStatus(pb), e.orderStatus(oid), e.paymentStatus(pa), e.cashBalance())
	if c1 != code.RefundSuccess || a1 != code.RefundSuccess {
		t.Fatal("前提：客户部分退 10 成功")
	}
	if b0 != code.RefundAlreadyExists || d0 || l0 {
		t.Fatalf("客户那张还在审：按钮不显示、点了回 60835，得到 %d %v/%v", b0, d0, l0)
	}
	if !d1 || !l1 || b1 != code.RefundSuccess || data["amount"] != "78.00" || len(rs) != 2 || rs[1].amount != "78.00" || rs[1].status != 0 {
		t.Fatalf("部分退过以后按钮应能退剩下的 78：标记 %v/%v code=%d data=%v 退款单 %+v", d1, l1, b1, data, rs)
	}
	if a2 != code.RefundSuccess || e.paymentStatus(pb) != 4 || e.cashBalance() != "88.00" || e.orderStatus(oid) != 1 || e.paymentStatus(pa) != 1 {
		t.Fatal("批完：B 整笔退清（10 + 78）、置已退款，订单和 A 不动")
	}
	if d2 || l2 || b2 != code.RefundAlreadyExists {
		t.Fatalf("全部退完：按钮不显示、再点回 60835，得到 %v/%v %d", d2, l2, b2)
	}
}

// R4c 客户申请（整笔 / 部分）和管理员点按钮同时发生：每一轮在退合计都不超过 88。
func TestR4c_ConcurrentCustomerAndButton_NeverExceeds(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	for round := 0; round < 6; round++ {
		_, _, pb := e.dupPayment(fmt.Sprintf("r4c%d", round))
		pid := e.paymentID(pb)
		start := make(chan struct{})
		var wg sync.WaitGroup
		res := make([]string, 4)
		run := func(i int, f func() int) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				res[i] = fmt.Sprint(f())
			}()
		}
		// 别的 goroutine 里不能 t.Fatal：都用不 Fatal 的版本
		run(0, func() int { return e.r4CustomerID(pid, "88", "balance") })
		run(1, func() int { return e.r4CustomerID(pid, "50", "original") })
		run(2, func() int { c, _, _ := e.tryDupRefund(admin, pid, `{"refund_method":"balance"}`); return c })
		run(3, func() int { c, _, _ := e.tryDupRefund(admin, pid, `{}`); return c })
		close(start)
		wg.Wait()
		open := e.r4Open(pb)
		t.Logf("第 %d 轮：客户 88=%s 客户 50=%s 按钮=%s 按钮=%s；在退合计 %s；退款单 %+v", round, res[0], res[1], res[2], res[3], open, e.r4Refunds(pb))
		if open != "88.00" && open != "50.00" {
			t.Fatalf("在退合计只能是 88（一张整笔）或 50（只有客户的 50 抢到），得到 %s", open)
		}
	}
}

// R4d 驳回以后再点；被驳回的那张不能再被通过；新的一张通过一次以后不能再通过。总共只退 88。
func TestR4d_RejectThenRetry_RejectedCannotBeApproved(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	oid, _, pb := e.dupPayment("r4d")
	pid := e.paymentID(pb)
	b1, _ := e.callDupRefund(admin, pid, `{"refund_method":"balance"}`)
	r1 := e.r4Last(pb)
	rj := e.r4Reject(r1)
	d0, _ := e.refundable(pb)
	b2, _ := e.callDupRefund(admin, pid, `{"refund_method":"balance"}`)
	r2 := e.r4Last(pb)
	a1 := e.r4Approve(r1)
	a2 := e.r4Approve(r2)
	a3 := e.r4Approve(r2)
	b3, _ := e.callDupRefund(admin, pid, `{}`)
	t.Logf("点=%d 驳回=%d 驳回后能退=%v 再点=%d；审批被驳回那张=%d；审批新那张=%d、再审一次=%d；退完再点=%d；退款单 %+v；余额 %s；订单 %d",
		b1, rj, d0, b2, a1, a2, a3, b3, e.r4Refunds(pb), e.cashBalance(), e.orderStatus(oid))
	if b1 != code.RefundSuccess || !code.IsSuccess(rj) || !d0 || b2 != code.RefundSuccess || a1 == code.RefundSuccess ||
		a2 != code.RefundSuccess || a3 == code.RefundSuccess || b3 != code.RefundAlreadyExists || e.cashBalance() != "88.00" || e.orderStatus(oid) != 1 {
		t.Fatal("驳回后可重发；被驳回的不能再通过；总共只退 88、订单不动")
	}
}

// ---------------- 2. 条件判断 ----------------

// R4e 支付单状态 × 标记 的矩阵：只有「已支付 + duplicate_reason 非空 + 没有在退/已退」能点；其余回对的码、不建单、按钮不显示。
func TestR4e_StatusAndMarkerMatrix(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	oid := e.newOrder("88")
	dup := `{"duplicate_of":"","duplicate_reason":"order_closed","duplicate_at":"2026-12-21T10:00:00+08:00"}`
	cases := []struct {
		name   string
		status int
		extra  string
		want   int
	}{
		{"待支付 + 标记", 0, dup, code.PaymentModInvalidStatus},
		{"失败 + 标记", 2, dup, code.PaymentModInvalidStatus},
		{"已关闭 + 标记", 3, dup, code.PaymentModInvalidStatus},
		{"已退款 + 标记", 4, dup, code.RefundAlreadyExists},
		{"老数据：只有 duplicate_of、没有 reason", 1, `{"duplicate_of":"PAYX"}`, code.RefundNotDuplicate},
		{"reason 是空串", 1, `{"duplicate_of":"","duplicate_reason":""}`, code.RefundNotDuplicate},
		{"reason 是 JSON null", 1, `{"duplicate_of":"","duplicate_reason":null}`, code.RefundNotDuplicate},
		{"没有任何标记", 1, `{}`, code.RefundNotDuplicate},
		{"已支付 + 标记（对照）", 1, dup, code.RefundSuccess},
	}
	for _, c := range cases {
		no := e.r4Payment(oid, c.status, c.extra)
		d0, l0 := e.refundable(no)
		rc, _ := e.callDupRefund(admin, e.paymentID(no), `{"refund_method":"balance"}`)
		t.Logf("%-28s status=%d → code=%d（期望 %d）；按钮 详情=%v 列表=%v；退款单 %d 张", c.name, c.status, rc, c.want, d0, l0, len(e.r4Refunds(no)))
		if rc != c.want {
			t.Errorf("%s：code=%d，期望 %d", c.name, rc, c.want)
		}
		wantBtn := c.want == code.RefundSuccess
		if d0 != wantBtn || l0 != wantBtn {
			t.Errorf("%s：按钮显示 %v/%v，应 %v", c.name, d0, l0, wantBtn)
		}
		if (len(e.r4Refunds(no)) == 1) != wantBtn {
			t.Errorf("%s：建了 %d 张退款单", c.name, len(e.r4Refunds(no)))
		}
	}
}

// R4f 四种 duplicate_reason 各走一遍真实入账路径：都能点、审批只退这一笔，订单状态 / 已付金额 / 冻结余额都不动；
// coupon_failed 那张单带着组合支付冻结的余额部分（xxxB），余额部分不能点。amount_mismatch 那张在订单改价、
// 客户之后正常付清以后也不会被「算进订单」，退了也不影响订单。
func TestR4f_EachReason_RealPaths_OnlyMoneyMoves(t *testing.T) {
	t.Run("order_paid 已开通的订单", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		admin := e.newRefundAdmin()
		oid, pa, pb := e.dupPayment("r4f1")
		e.r4Exec(`UPDATE orders SET extra = COALESCE(extra, '{}'::jsonb) || '{"provisioned_at":"2026-12-21T10:00:00+08:00"}' WHERE id = $1`, oid)
		rc, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
		a := e.r4Approve(e.r4Last(pb))
		t.Logf("reason=%s：点=%d 审批=%d；订单 %d paid=%s；A %d B %d；余额 %s", e.duplicateReason(pb), rc, a, e.orderStatus(oid), e.orderPaidAmount(oid), e.paymentStatus(pa), e.paymentStatus(pb), e.cashBalance())
		if rc != code.RefundSuccess || a != code.RefundSuccess || e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "88.00" || e.paymentStatus(pa) != 1 || e.cashBalance() != "88.00" {
			t.Fatal("只退 B，订单仍已支付")
		}
	})
	t.Run("order_closed 订单已取消后到账", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		admin := e.newRefundAdmin()
		g := e.newSwPay("r4f2")
		oid := e.newOrder("88")
		p := e.insertPending(oid, g.name, "88")
		e.r4Exec(`UPDATE orders SET status = 2, cancelled_at = NOW() WHERE id = $1`, oid)
		ok := handleGatewayPaid(e.ctx, g.name, p, "T"+p, "88.00")
		rc, _ := e.callDupRefund(admin, e.paymentID(p), `{"refund_method":"balance"}`)
		a := e.r4Approve(e.r4Last(p))
		t.Logf("回调=%v reason=%s：点=%d 审批=%d；订单 %d；支付单 %d；余额 %s", ok, e.duplicateReason(p), rc, a, e.orderStatus(oid), e.paymentStatus(p), e.cashBalance())
		if e.duplicateReason(p) != order_service.DupReasonOrderClosed || rc != code.RefundSuccess || a != code.RefundSuccess || e.orderStatus(oid) != 2 || e.cashBalance() != "88.00" {
			t.Fatal("订单取消后到账的钱整笔退回，订单仍是已取消")
		}
	})
	t.Run("amount_mismatch 改价后金额对上、客户再付清", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		admin := e.newRefundAdmin()
		g := e.newSwPay("r4f3")
		oid := e.newOrder("88")
		p := e.insertPending(oid, g.name, "80")
		ok := handleGatewayPaid(e.ctx, g.name, p, "T"+p, "80.00")
		reason := e.duplicateReason(p)
		// 改价要求订单有明细：补一条（只改价不换周期，不会去查商品定价）
		var prod int64
		if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&prod); err != nil {
			t.Skipf("测试库没有商品，改价这一步跑不了: %v", err)
		}
		e.r4Exec(`INSERT INTO order_items (order_id, product_id, product_name, specs_snapshot, pricing_snapshot, quantity, unit_price, amount, type, billing_type, billing_cycle)
		          VALUES ($1, $2, 'r4', '{}'::jsonb, '{}'::jsonb, 1, 88, 88, 'new', 'prepaid', 'monthly')`, oid, prod)
		// 管理员把订单改价成 80（正好等于这笔没算进订单的钱）
		c := e.reqCtx("")
		c.Set("admin_id", admin)
		pay := "80"
		_, arc := order_service.Get().AdminAdjustOrder(e.ctx, c, &order.AdminAdjustOrderReq{Id: oid, PayableAmount: &pay, Reason: "r4 改价"})
		var payable string
		_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT payable_amount::numeric(20,2)::text FROM orders WHERE id = $1`, oid).Scan(&payable)
		d1, _ := e.refundable(p)
		st1 := e.orderStatus(oid)
		rc, _ := e.callDupRefund(admin, e.paymentID(p), `{"refund_method":"balance"}`)
		a := e.r4Approve(e.r4Last(p))
		st2, paid2 := e.orderStatus(oid), e.orderPaidAmount(oid)
		// 客户之后正常付清 80
		p2 := e.insertPending(oid, g.name, "80")
		ok2 := handleGatewayPaid(e.ctx, g.name, p2, "T"+p2, "80.00")
		t.Logf("回调=%v reason=%s；改价 code=%d 应付→%s；改价后订单 %d、仍能退=%v；点=%d 审批=%d；退后订单 %d paid=%s；客户再付 80：回调=%v 订单 %d paid=%s p2 reason=%q；余额 %s",
			ok, reason, arc, payable, st1, d1, rc, a, st2, paid2, ok2, e.orderStatus(oid), e.orderPaidAmount(oid), e.duplicateReason(p2), e.cashBalance())
		if reason != order_service.DupReasonAmountMismatch || st1 != 0 || !d1 || rc != code.RefundSuccess || a != code.RefundSuccess || st2 != 0 || paid2 != "0.00" {
			t.Fatal("改价不会把没算进订单的钱算进去；退它不动订单")
		}
		if e.orderStatus(oid) != 1 || e.orderPaidAmount(oid) != "80.00" || e.cashBalance() != "80.00" {
			t.Fatal("客户之后付清：订单 80 已支付、退回的 80 在余额里")
		}
	})
	t.Run("coupon_failed 带组合支付冻结的余额", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		admin := e.newRefundAdmin()
		a, b := e.newSwPay("r4f4_a"), e.newSwPay("r4f4_b")
		other := e.newOrder("10")
		oid := e.newOrder("88")
		cid := e.r4Coupon()
		e.r4Exec(`UPDATE orders SET coupon_id = $2, discount_amount = 12 WHERE id = $1`, oid, cid)
		pa := e.mustPend(a.name, oid)
		e.seedCash("30")
		r, rc0 := e.payWith("balance+"+b.name, oid)
		if rc0 != code.OrderSuccess || r.Amount != "58.00" {
			t.Fatalf("前提：冻 30、B 58：code=%d %+v", rc0, r)
		}
		e.r4Exec(`UPDATE coupons SET status = 2, order_id = $2, used_at = NOW() WHERE id = $1`, cid, other)
		ok := handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00")
		var hold string
		_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT payment_no FROM payments WHERE related_type='order' AND related_id=$1 AND payment_method='balance' AND status=1`, oid).Scan(&hold)
		dh, lh := e.refundable(hold)
		da, la := e.refundable(pa)
		rh, _ := e.callDupRefund(admin, e.paymentID(hold), `{"refund_method":"balance"}`)
		rA, _ := e.callDupRefund(admin, e.paymentID(pa), `{"refund_method":"balance"}`)
		apA := e.r4Approve(e.r4Last(pa))
		mid := e.cashBalance()
		st, paid := e.orderStatus(oid), e.orderPaidAmount(oid)
		// 订单超时取消：冻结的 30 退回
		e.expireOrder(oid, "1 hour")
		order_service.CancelExpiredOrders(e.ctx)
		t.Logf("回调=%v A reason=%s；余额部分 %s：按钮 %v/%v、点=%d；A：按钮 %v/%v、点=%d 审批=%d；退 A 后余额 %s、订单 %d paid=%s；超时取消后订单 %d、余额部分 status=%d、余额 %s",
			ok, e.duplicateReason(pa), hold, dh, lh, rh, da, la, rA, apA, mid, st, paid, e.orderStatus(oid), e.paymentStatus(hold), e.cashBalance())
		if hold == "" || dh || lh || rh != code.RefundNotDuplicate || len(e.r4Refunds(hold)) != 0 {
			t.Fatal("组合支付的余额部分不能被点")
		}
		if !da || !la || rA != code.RefundSuccess || apA != code.RefundSuccess || mid != "88.00" || st != 0 || paid != "30.00" {
			t.Fatal("A 整笔 88 退回余额，订单仍待支付、冻结的 30 不动")
		}
		if e.orderStatus(oid) != 2 || e.cashBalance() != "118.00" {
			t.Fatal("超时取消后冻结的 30 退回：客户一共付 118、拿回 118")
		}
	})
}

// ---------------- 订单整单 / 自动部分退款 ----------------

// R4g 自动部分退款（域名注册失败等）不碰重复收款那张；按钮退完重复收款以后，订单是否「已退款」只按 A 算。
func TestR4g_AutoPartialRefund_SkipsDuplicate(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()

	// 订单 1：先自动退 100（比 A 的 88 多），B 还没退
	oid, pa, pb := e.dupPayment("r4g1")
	res, err := RefundOrderPartToBalance(e.ctx, oid, "100", "域名注册失败", "[r4g1]")
	bOpen := e.r4Open(pb)
	t.Logf("自动退 100：res=%+v err=%v；A 已退 %s、B 已退 %s；订单 %d；余额 %s", res, err, e.r4Open(pa), bOpen, e.orderStatus(oid), e.cashBalance())
	if bOpen != "0.00" || e.r4Open(pa) != "88.00" || err == nil {
		t.Fatal("自动退款只能从 A 退（88），B 不碰，剩下 12 报可退余额不足")
	}
	rc, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	ap := e.r4Approve(e.r4Last(pb))
	t.Logf("之后点按钮退 B：%d 审批 %d；余额 %s（A 88 + B 88）；订单 %d", rc, ap, e.cashBalance(), e.orderStatus(oid))
	if rc != code.RefundSuccess || ap != code.RefundSuccess || e.cashBalance() != "176.00" {
		t.Fatal("B 照常退回，一共退 176 = 实收 176")
	}

	// 订单 2：先按钮退 B（88），再自动退 50：订单不能因为 B 的 88 被当成「整单退完」
	oid2, pa2, pb2 := e.dupPayment("r4g2")
	rc2, _ := e.callDupRefund(admin, e.paymentID(pb2), `{"refund_method":"balance"}`)
	ap2 := e.r4Approve(e.r4Last(pb2))
	_, err2 := RefundOrderPartToBalance(e.ctx, oid2, "50", "部分履约失败", "[r4g2]")
	st2 := e.orderStatus(oid2)
	c3 := e.r4Customer(pa2, "10", "balance")
	ap3 := e.r4Approve(e.r4Last(pa2))
	t.Logf("订单 2：按钮退 B %d/%d；自动退 50 err=%v → 订单 %d；客户再退 A 10 → %d/%d → 订单 %d；A 已退 %s B 已退 %s",
		rc2, ap2, err2, st2, c3, ap3, e.orderStatus(oid2), e.r4Open(pa2), e.r4Open(pb2))
	if err2 != nil || st2 != 1 || e.orderStatus(oid2) != 1 {
		t.Fatal("A 只退了 60，订单不能被置已退款")
	}
}

// ---------------- 退到余额：退给谁、币种 / 外币 ----------------

// R4h（既-1 止血）外币支付单（网关按 USD 实收 12.30，本位币记 88）：按钮照样显示，但只能退到余额——
//   - 列表 / 详情标 duplicate_refund_balance_only；本位币收的 B 不标；
//   - 原路退回（不传 / original）回 60846、不建单、不调渠道；
//   - 退到余额：进这张支付单所属客户的现金账户，按本位币 88；别的客户余额不动、不调渠道。
func TestR4h_ForeignCurrency_BalanceOnly(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	g := e.newRecPay("r4h")
	mk := func() (int64, string) {
		oid := e.newOrder("88")
		pa := e.insertPending(oid, g.name, "88")
		if !handleGatewayPaid(e.ctx, g.name, pa, "T"+pa, "88.00") {
			t.Fatal("前提：A 付清")
		}
		pb := e.insertPending(oid, g.name, "88")
		e.r4Exec(`UPDATE payments SET currency = 'USD', foreign_amount = 12.30 WHERE payment_no = $1`, pb)
		ok := handleGatewayPaid(e.ctx, g.name, pb, "T"+pb, "12.30")
		if !ok || e.duplicateReason(pb) == "" {
			t.Fatalf("前提：外币的 B 记成重复收款：ok=%v reason=%q", ok, e.duplicateReason(pb))
		}
		return oid, pb
	}
	balanceOnly := func(no string) (bool, bool) {
		t.Helper()
		info, rc := Get().AdminGetPayment(e.ctx, e.reqCtx(""), &payment.AdminGetPaymentReq{Id: e.paymentID(no)})
		if rc != code.PaymentModSuccess {
			t.Fatalf("详情 code=%d", rc)
		}
		tid := e.tenantID
		list, _ := Get().AdminListPayment(e.ctx, e.reqCtx(""), &payment.AdminListPaymentReq{Page: 1, Limit: 50, TenantId: &tid})
		inList := false
		for _, p := range list.List {
			if p.PaymentNo == no {
				inList = p.DuplicateRefundBalanceOnly
			}
		}
		return info.DuplicateRefundBalanceOnly, inList
	}
	// 另一个客户的余额，看会不会被误加
	var otherTenant int64
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT id FROM tenants WHERE id <> $1 ORDER BY id LIMIT 1`, e.tenantID).Scan(&otherTenant)
	var otherBefore string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(SUM(balance),0)::numeric(20,2)::text FROM asset_accounts WHERE tenant_id = $1`, otherTenant).Scan(&otherBefore)

	_, pb := mk()
	d, l := e.refundable(pb)
	bd, bl := balanceOnly(pb)
	rcO, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"original"}`)
	rcD, _ := e.callDupRefund(admin, e.paymentID(pb), `{}`)
	n0 := len(e.r4Refunds(pb))
	rc, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	ap := e.r4Approve(e.r4Last(pb))
	var otherAfter string
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(SUM(balance),0)::numeric(20,2)::text FROM asset_accounts WHERE tenant_id = $1`, otherTenant).Scan(&otherAfter)
	g.rmu.Lock()
	calls := len(g.reqs)
	g.rmu.Unlock()
	t.Logf("本位币=%s；外币 B：能退 %v/%v、只能退余额 %v/%v；原路退回 %d、不传 %d → 退款单 %d 张；退到余额 %d 审批 %d；余额 %s；别的客户(%d) %s → %s；渠道收到退款请求 %d 次",
		currency.Base(), d, l, bd, bl, rcO, rcD, n0, rc, ap, e.cashBalance(), otherTenant, otherBefore, otherAfter, calls)
	if !d || !l || !bd || !bl {
		t.Fatal("外币的 B 照样能点，但要标「只能退到余额」")
	}
	if rcO != code.RefundForeignOriginal || rcD != code.RefundForeignOriginal || n0 != 0 {
		t.Fatalf("外币收款原路退回（含不传、默认原路）应回 %d、不建单", code.RefundForeignOriginal)
	}
	if rc != code.RefundSuccess || ap != code.RefundSuccess || e.cashBalance() != "88.00" || otherBefore != otherAfter || calls != 0 {
		t.Fatal("退到余额：本客户 +88（本位币）、别人不动、不调渠道")
	}

	// 对照：本位币收的重复收款不标「只能退余额」，原路退回照常建单
	_, _, pc := e.dupPayment("r4h_base")
	cd, cl := balanceOnly(pc)
	rcC, _ := e.callDupRefund(admin, e.paymentID(pc), `{}`)
	t.Logf("本位币的 B：只能退余额 %v/%v；不传（原路）%d", cd, cl, rcC)
	if cd || cl || rcC != code.RefundSuccess {
		t.Fatal("本位币收款不受限制")
	}
}

// ---------------- 5. 审计 / initiated_by_admin 的事务边界 ----------------

// R4i 审计写不进去（AfterInsert 报错、管理员 id 不在 admins 表触发外键）时，退款单整笔回滚，不会出现「有退款单没审计」。
func TestR4i_AuditFailure_RollsBackRefund(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	_, _, pb := e.dupPayment("r4i")
	pid := e.paymentID(pb)

	rf, rc := repo.NewPaymentRepo().CreateRefund(e.ctx, &repo.CreateRefundReq{
		PaymentId: pid, RefundMethod: "balance", OnlyUnapplied: true, AdminID: admin,
		AfterInsert: func(context.Context, pgx.Tx, *entity.Refund, string) error {
			return errors.New("审计写失败（模拟）")
		},
	})
	n1 := len(e.r4Refunds(pb))
	rc2, _ := e.callDupRefund(987654321, pid, `{"refund_method":"balance"}`) // 不存在的管理员：operation_records.user_id 外键
	n2 := len(e.r4Refunds(pb))
	d, _ := e.refundable(pb)
	rc3, _ := e.callDupRefund(admin, pid, `{"refund_method":"balance"}`)
	var initiated, audits int
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM refunds WHERE payment_id = $1 AND extra ? 'initiated_by_admin'`, pid).Scan(&initiated)
	_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM operation_records WHERE module = $1 AND description LIKE '%' || $2 || '%'`, DuplicateRefundAuditModule, pb).Scan(&audits)
	t.Logf("AfterInsert 报错：rf=%v code=%d → 退款单 %d 张；不存在的管理员：code=%d → 退款单 %d 张；仍能退=%v；正常点：code=%d → 退款单 %d 张、带发起人 %d 张、审计 %d 条",
		rf, rc, n1, rc2, n2, d, rc3, len(e.r4Refunds(pb)), initiated, audits)
	if rf != nil || rc == code.Success || n1 != 0 || rc2 == code.RefundSuccess || n2 != 0 || !d {
		t.Fatal("审计失败时退款单要整笔回滚")
	}
	if rc3 != code.RefundSuccess || len(e.r4Refunds(pb)) != 1 || initiated != 1 || audits != 1 {
		t.Fatal("正常点：一张退款单、带发起人、一条审计")
	}
}

// ---------------- 4. 客户侧接口有没有泄露 ----------------

// R4j（四-P2-1）客户端「支付记录」「退款记录」：看不到 duplicate_refundable / duplicate_refund_balance_only，
// 退款记录里看不到发起的管理员（extra 只留 refund_method），顶层的 refund_method 照常。
func TestR4j_ClientViews_NoLeak(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	_, _, pb := e.dupPayment("r4j")
	if rc, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`); rc != code.RefundSuccess {
		t.Fatalf("前提：点成功 %d", rc)
	}
	pl, rc1 := Get().ListPayment(e.ctx, e.reqCtx(""), &payment.ListPaymentReq{Page: 1, Limit: 50})
	pj, _ := json.Marshal(pl)
	rl, rc2 := Get().ListRefund(e.ctx, e.reqCtx(""), &payment.ListRefundReq{Page: 1, Limit: 50})
	rj, _ := json.Marshal(rl)
	t.Logf("客户端支付记录 code=%d：含 duplicate_refund=%v 含 duplicate=%v", rc1, strings.Contains(string(pj), "duplicate_refund"), strings.Contains(string(pj), "duplicate"))
	t.Logf("客户端退款记录 code=%d：原文 %s", rc2, rj)
	if strings.Contains(string(pj), "duplicate_refund") {
		t.Fatal("客户端支付记录不应带 duplicate_refundable / duplicate_refund_balance_only")
	}
	if strings.Contains(string(rj), "initiated_by_admin") || strings.Contains(string(rj), "initiated_for") || strings.Contains(string(rj), strconv.FormatInt(admin, 10)+",") {
		t.Fatal("客户端退款记录不应带发起的管理员信息")
	}
	var mine *payment.RefundInfo
	for _, r := range rl.List {
		if r.PaymentId == e.paymentID(pb) {
			mine = r
		}
	}
	if mine == nil || mine.RefundMethod != "balance" {
		t.Fatalf("客户端退款记录照常有这张单、顶层 refund_method=balance：%+v", mine)
	}
	if ex := mine.GetExtra().AsMap(); len(ex) > 1 || (len(ex) == 1 && ex["refund_method"] != "balance") {
		t.Fatalf("客户端退款记录的 extra 只留 refund_method：%v", ex)
	}
}

// ---------------- 相关口径：渠道统计 ----------------

// R4k（四-P2-3）渠道码统计按订单算「实付」：A 付清 88、B 重复 88 退回以后，订单仍按 88 算（原来被冲成 0、整单消失）。
func TestR4k_ChannelStats_DuplicateRefundNotCounted(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	var chID int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO channel_codes (code, name) VALUES ($1, 'r4k') RETURNING id`,
		fmt.Sprintf("R4K%d", time.Now().UnixNano()%1e9)).Scan(&chID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM channel_bindings WHERE channel_code_id = $1`, chID)
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM channel_codes WHERE id = $1`, chID)
	})
	e.r4Exec(`INSERT INTO channel_bindings (tenant_id, channel_code_id, code, created_at) VALUES ($1, $2, 'r4k', NOW() - interval '1 day')`, e.tenantID, chID)
	_, _, pb := e.dupPayment("r4k")
	t0, err := channel_service.AllTime(e.ctx, chID)
	if err != nil {
		t.Fatal(err)
	}
	rc, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	ap := e.r4Approve(e.r4Last(pb))
	t1, _ := channel_service.AllTime(e.ctx, chID)
	t.Logf("退 B 之前：%+v；按钮 %d 审批 %d；退 B 之后：%+v（客户实际净付 88）", t0, rc, ap, t1)
	if rc != code.RefundSuccess || ap != code.RefundSuccess {
		t.Fatal("前提：退回 B")
	}
	if t0.Orders != 1 || t0.Amount != "88.00" || t1.Orders != t0.Orders || t1.Amount != t0.Amount || t1.PaidTenants != t0.PaidTenants {
		t.Fatalf("（四-P2-3）退的是没算进订单的那笔，不能冲减订单：%+v → %+v", t0, t1)
	}
}
