package payment_service

// 后台「退回多收的钱」（2.6.3.1）：对记成「没算进订单」的收款（重复收款、订单已取消、金额对不上……）由管理员代客户发起整笔退款，
// 进现有「退款审批」，审批通过后只退这一笔、不动订单。真连测试库；假支付插件见 pay_switch_channel_test.go（swPay）。

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

const dupRefundRoute = "/api/v1/admin/payments/:id/duplicate-refund"

// newRefundAdmin 一个测试用管理员（审计记录 operation_records.user_id 外键指向 admins）。删管理员时审计记录级联删掉。
func (e *gwEnv) newRefundAdmin() int64 {
	e.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO admins (username, password, status, tenant_id) VALUES ($1, 'x', 1, 0) RETURNING id`,
		fmt.Sprintf("dupref_%d", time.Now().UnixNano())).Scan(&id); err != nil {
		e.t.Fatalf("seed admin: %v", err)
	}
	e.t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM admins WHERE id = $1`, id) })
	return id
}

// dupPayment 订单 88 先由 A 付清，B（88）晚到记成重复收款。返回订单、A、B 的支付单号。
func (e *gwEnv) dupPayment(prefix string) (int64, string, string) {
	e.t.Helper()
	a, b := e.newSwPay(prefix+"_a"), e.newSwPay(prefix+"_b")
	oid := e.newOrder("88")
	pa := e.insertPending(oid, a.name, "88")
	pb := e.insertPending(oid, b.name, "88")
	if !handleGatewayPaid(e.ctx, a.name, pa, "T"+pa, "88.00") || e.orderStatus(oid) != 1 {
		e.t.Fatal("前提：A 付清订单")
	}
	if !handleGatewayPaid(e.ctx, b.name, pb, "T"+pb, "88.00") || e.paymentStatus(pb) != 1 || e.duplicateReason(pb) == "" {
		e.t.Fatalf("前提：B 记成重复收款：status=%d reason=%q", e.paymentStatus(pb), e.duplicateReason(pb))
	}
	return oid, pa, pb
}

// callDupRefund 以管理员身份调「退回多收的钱」，回业务码和 data。只在测试主 goroutine 里用（回包不是 JSON 时 Fatal）。
func (e *gwEnv) callDupRefund(adminID, paymentID int64, body string) (int, map[string]any) {
	e.t.Helper()
	rc, data, err := e.tryDupRefund(adminID, paymentID, body)
	if err != nil {
		e.t.Fatal(err)
	}
	return rc, data
}

// tryDupRefund 同 callDupRefund，但不调 t.Fatal / t.Skip，可以在别的 goroutine 里用（并发用例）。回包不是 JSON 时回 -1 和错误。
func (e *gwEnv) tryDupRefund(adminID, paymentID int64, body string) (int, map[string]any, error) {
	c := app.NewContext(1)
	c.Request.Header.SetMethod("POST")
	c.Request.SetRequestURI("/api/v1/admin/payments/" + strconv.FormatInt(paymentID, 10) + "/duplicate-refund")
	c.Request.Header.SetContentTypeBytes([]byte("application/json"))
	c.Request.Header.Set("X-Real-IP", "203.0.113.9")
	c.Request.SetBody([]byte(body))
	c.Params = append(c.Params, param.Param{Key: "id", Value: strconv.FormatInt(paymentID, 10)})
	c.Set("admin_id", adminID)
	AdminRefundDuplicatePayment(e.ctx, c)
	var out struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(c.Response.Body(), &out); err != nil {
		return -1, nil, fmt.Errorf("回包不是 JSON：%s", c.Response.Body())
	}
	return out.Code, out.Data, nil
}

// refundable 后台支付记录详情、列表里这张单的「能不能点退回多收的钱」。
func (e *gwEnv) refundable(no string) (detail, inList bool) {
	e.t.Helper()
	info, rc := Get().AdminGetPayment(e.ctx, e.reqCtx(""), &payment.AdminGetPaymentReq{Id: e.paymentID(no)})
	if rc != code.PaymentModSuccess {
		e.t.Fatalf("支付记录详情 code=%d", rc)
	}
	tid := e.tenantID
	list, rc := Get().AdminListPayment(e.ctx, e.reqCtx(""), &payment.AdminListPaymentReq{Page: 1, Limit: 50, TenantId: &tid})
	if rc != code.PaymentModSuccess {
		e.t.Fatalf("支付记录列表 code=%d", rc)
	}
	for _, p := range list.List {
		if p.PaymentNo == no {
			inList = p.DuplicateRefundable
		}
	}
	return info.DuplicateRefundable, inList
}

type refundRow struct {
	id                    int64
	no, amount, method    string
	status                int
	initiatedBy, reason   string
	auditRows             int
	auditDesc, auditParam string
}

func (e *gwEnv) refundsOf(no string, adminID int64) []refundRow {
	e.t.Helper()
	rows, err := globals.DB.Pool.Query(e.ctx, `
		SELECT r.id, r.refund_no, r.amount::text, COALESCE(r.extra->>'refund_method', ''), r.status,
		       COALESCE(r.extra->>'initiated_by_admin', ''), r.reason,
		       (SELECT COUNT(*) FROM operation_records o WHERE o.user_id = $2 AND o.description LIKE '%' || r.refund_no || '%'),
		       COALESCE((SELECT o.description FROM operation_records o WHERE o.user_id = $2 AND o.description LIKE '%' || r.refund_no || '%' LIMIT 1), ''),
		       COALESCE((SELECT o.params FROM operation_records o WHERE o.user_id = $2 AND o.description LIKE '%' || r.refund_no || '%' LIMIT 1), '')
		FROM refunds r WHERE r.payment_id = $1 ORDER BY r.id`, e.paymentID(no), adminID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []refundRow
	for rows.Next() {
		var r refundRow
		if err := rows.Scan(&r.id, &r.no, &r.amount, &r.method, &r.status, &r.initiatedBy, &r.reason, &r.auditRows, &r.auditDesc, &r.auditParam); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// 重复收款的 B：列表 / 详情标「能退」；管理员点「退回多收的钱」（退到余额）→ 建一张整笔 88 的待审批退款单（不自动审批），
// 记下是哪个管理员代发起的、写审计；之后「能退」变 false。审批通过：只退 B（B 已退款、余额 +88），订单仍已支付。
func TestAdminDuplicateRefund_CreatesPendingRefund_ApproveRefundsOnlyThis(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	e.seedCash("0")
	admin := e.newRefundAdmin()
	oid, pa, pb := e.dupPayment("t_dr1")

	d0, l0 := e.refundable(pb)
	da, la := e.refundable(pa)
	rc, data := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	rs := e.refundsOf(pb, admin)
	d1, l1 := e.refundable(pb)
	t.Logf("B 能退：详情 %v 列表 %v（A：%v %v）→ 退回多收的钱 code=%d data=%v → 退款单 %+v → 能退 %v %v", d0, l0, da, la, rc, data, rs, d1, l1)
	if !d0 || !l0 || da || la {
		t.Fatalf("重复收款的 B 应标能退、正常付清的 A 不标：B %v/%v A %v/%v", d0, l0, da, la)
	}
	if rc != code.RefundSuccess || len(rs) != 1 {
		t.Fatalf("应建 1 张退款单：code=%d 退款单 %d 张", rc, len(rs))
	}
	r := rs[0]
	if r.amount != "88.00" || r.status != 0 || r.method != "balance" || r.initiatedBy != strconv.FormatInt(admin, 10) {
		t.Fatalf("退款单应是整笔 88、待审批、退到余额、记下发起的管理员：%+v", r)
	}
	if data["refund_no"] != r.no || data["amount"] != "88.00" {
		t.Fatalf("回包应带退款单号和金额：%v", data)
	}
	if r.auditRows != 1 || !strings.Contains(r.auditDesc, pb) {
		t.Fatalf("应写 1 条审计（操作人、支付单号、退款单号）：%d 条 %q", r.auditRows, r.auditDesc)
	}
	if d1 || l1 {
		t.Fatal("已经有一张在退的退款单，不能再点")
	}

	if _, arc := Get().AdminApproveRefund(e.ctx, e.reqCtx(""), &payment.AdminApproveRefundReq{Id: r.id}); arc != code.RefundSuccess {
		t.Fatalf("审批应通过，得到 %d", arc)
	}
	if e.orderStatus(oid) != 1 || e.paymentStatus(pb) != 4 || e.paymentStatus(pa) != 1 || e.cashBalance() != "88.00" {
		t.Fatalf("只退 B：订单仍已支付、B 已退款、A 不动、余额 +88：订单=%d B=%d A=%d 余额=%s",
			e.orderStatus(oid), e.paymentStatus(pb), e.paymentStatus(pa), e.cashBalance())
	}
}

// 不满足条件时回明确的码：不是多收的钱（正常付清的 A）回 60845；已经有在退的回 60835（退款记录已存在）；
// 驳回以后可以再点；已退完的回 60835；支付单不存在回 60804。不传退款方式时和客户申请一样默认原路退回。
func TestAdminDuplicateRefund_Refusals(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	_, pa, pb := e.dupPayment("t_dr2")

	rcA, _ := e.callDupRefund(admin, e.paymentID(pa), `{}`)
	rc1, _ := e.callDupRefund(admin, e.paymentID(pb), `{}`)
	rc2, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	rs := e.refundsOf(pb, admin)
	t.Logf("A（不是多收）code=%d；B 第一次 code=%d、第二次 code=%d；B 的退款单 %+v；A 的退款单 %d 张", rcA, rc1, rc2, rs, len(e.refundsOf(pa, admin)))
	if rcA != code.RefundNotDuplicate || len(e.refundsOf(pa, admin)) != 0 {
		t.Fatalf("正常付清的 A 不是多收的钱，应回 %d、不建退款单，得到 %d", code.RefundNotDuplicate, rcA)
	}
	if rc1 != code.RefundSuccess || len(rs) != 1 || rs[0].method != "original" {
		t.Fatalf("第一次应成功、默认原路退回：code=%d %+v", rc1, rs)
	}
	if rc2 != code.RefundAlreadyExists {
		t.Fatalf("已经有在退的，应回 %d，得到 %d", code.RefundAlreadyExists, rc2)
	}

	if _, rrc := Get().AdminRejectRefund(e.ctx, e.reqCtx(""), &payment.AdminRejectRefundReq{Id: rs[0].id, RejectReason: "改退到余额"}); !code.IsSuccess(rrc) {
		t.Fatalf("驳回应成功，得到 %d", rrc)
	}
	rc3, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"balance"}`)
	if rc3 != code.RefundSuccess || len(e.refundsOf(pb, admin)) != 2 {
		t.Fatalf("驳回以后可以再点：code=%d 退款单 %d 张", rc3, len(e.refundsOf(pb, admin)))
	}
	// 退完（退款单完成、支付单置已退款）
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE refunds SET status = 3, completed_at = NOW() WHERE payment_id = $1 AND status = 0`, e.paymentID(pb)); err != nil {
		t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(e.ctx, `UPDATE payments SET status = 4 WHERE payment_no = $1`, pb); err != nil {
		t.Fatal(err)
	}
	rc4, _ := e.callDupRefund(admin, e.paymentID(pb), `{}`)
	rc5, _ := e.callDupRefund(admin, 999999999, `{}`)
	rc6, _ := e.callDupRefund(admin, e.paymentID(pb), `{"refund_method":"cash"}`)
	t.Logf("驳回后再点 code=%d；退完后 code=%d；不存在的支付单 code=%d；退款方式乱填 code=%d", rc3, rc4, rc5, rc6)
	if rc4 != code.RefundAlreadyExists {
		t.Fatalf("已退完的应回 %d，得到 %d", code.RefundAlreadyExists, rc4)
	}
	if rc5 != code.PaymentModNotFound {
		t.Fatalf("支付单不存在应回 %d，得到 %d", code.PaymentModNotFound, rc5)
	}
	if rc6 != code.RefundAmountInvalid {
		t.Fatalf("退款方式只认 original / balance（和客户申请同一个白名单），乱填应回 %d，得到 %d", code.RefundAmountInvalid, rc6)
	}
}

// 两个管理员同时点：只建出一张退款单。
func TestAdminDuplicateRefund_Concurrent_OnlyOne(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	admin := e.newRefundAdmin()
	_, _, pb := e.dupPayment("t_dr3")
	pid := e.paymentID(pb)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], _, _ = e.tryDupRefund(admin, pid, `{}`) // 别的 goroutine 里不能 Fatal
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == code.RefundSuccess {
			ok++
		}
	}
	t.Logf("4 个同时点：%v；退款单 %d 张", codes, len(e.refundsOf(pb, admin)))
	if ok != 1 || len(e.refundsOf(pb, admin)) != 1 {
		t.Fatalf("同时点只能成功一次、只建一张退款单：成功 %d 次、%d 张", ok, len(e.refundsOf(pb, admin)))
	}
}

// 权限沿用「退款-通过」，不新加权限点（老站升级后不用重新给角色勾）。
func TestDuplicateRefundRoute_UsesRefundApproveAuthority(t *testing.T) {
	got := middleware.CanonicalAuthority(middleware.PathToAuthority(dupRefundRoute, "POST"))
	if got != "admin:refunds::approve:post" {
		t.Fatalf("「退回多收的钱」应沿用退款审批的权限点，得到 %q", got)
	}
}
