package payment_service

// 不会自动打款的渠道（对公转账、USDT、易支付、没声明退款能力的外部插件）退款（pay-24）：
// 没指定退款方式时退到余额；明确选了原路退回，要告诉管理员「需要你自己打款」。
// 会自动打款的渠道（假渠道 recPay）照旧默认原路退回、由渠道打款，不多出提示。

import (
	"fmt"
	"strings"
	"testing"
	"unicode"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/i18n"
	_ "Printf/backend_template/plugins/payment" // 真实的对公转账、易支付插件
)

// codeManualPayout 退款通过、但要管理员自己打款的成功码。
const codeManualPayout = code.RefundManualPayout

// unappliedPay 订单已取消、又由 method 收到 100：记成「没算进订单」的一笔收款。返回订单和支付单号。
func (e *gwEnv) unappliedPay(method string) (int64, string) {
	e.t.Helper()
	oid := e.newOrder("100")
	no := e.insertPending(oid, method, "100")
	e.r4Exec(`UPDATE orders SET status = 2 WHERE id = $1`, oid)
	if rc := ConfirmPaymentReceived(e.ctx, e.paymentID(no), 0, "T-"+no, ""); !code.IsSuccess(rc) || e.duplicateReason(no) == "" {
		e.t.Fatalf("前提：%s 收款没算进订单：code=%d reason=%q", method, rc, e.duplicateReason(no))
	}
	return oid, no
}

func (e *gwEnv) refundCol(id int64, expr string) string {
	e.t.Helper()
	var s string
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE((`+expr+`)::text, '') FROM refunds WHERE id = $1`, id).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// enableManualChannels 打开三种不会自动打款的渠道，返回渠道名。
func (e *gwEnv) enableManualChannels() []string {
	e.t.Helper()
	for _, m := range []string{"offline", "epay"} {
		if err := e.pm.SetEnabled(e.ctx, m, true); err != nil {
			e.t.Fatal(err)
		}
	}
	e.useExtPay("t_mp_ext", []string{"query"}) // 外部插件，没声明 refund
	return []string{"offline", "epay", "t_mp_ext"}
}

// 没指定退款方式：不会自动打款的渠道退到余额，审批通过钱就在客户余额里。
func TestRefundManualPayout_DefaultGoesToBalance(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	e.seedCash("0")
	admin := e.newRefundAdmin()
	want := 0
	for _, m := range e.enableManualChannels() {
		t.Run("后台退回多收的钱_"+m, func(t *testing.T) {
			_, no := e.unappliedPay(m)
			rc, data := e.callDupRefund(admin, e.paymentID(no), `{}`)
			if rc != code.RefundSuccess {
				t.Fatalf("发起 code=%d", rc)
			}
			rid := e.r4Last(no)
			if got := e.refundCol(rid, `extra->>'refund_method'`); got != "balance" || data["refund_method"] != "balance" {
				t.Errorf("%s 不会自动打款，默认应退到余额：库里 %q，回包 %v", m, got, data["refund_method"])
			}
			if rc := e.r4Approve(rid); rc != code.RefundSuccess {
				t.Fatalf("审批 code=%d", rc)
			}
			want += 100
			if got := e.cashBalance(); got != fmt.Sprintf("%d.00", want) {
				t.Errorf("审批通过后客户余额应有 %d，实际 %s", want, got)
			}
		})
		t.Run("客户申请_"+m, func(t *testing.T) {
			_, no := e.unappliedPay(m)
			if _, rc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{PaymentId: e.paymentID(no), RefundAmount: "100"}); rc != code.RefundSuccess {
				t.Fatalf("申请 code=%d", rc)
			}
			if got := e.refundCol(e.r4Last(no), `extra->>'refund_method'`); got != "balance" {
				t.Errorf("客户没选方式，%s 默认应退到余额，得到 %q", m, got)
			}
		})
	}
}

// 明确选了原路退回：退款单照样能通过，但接口、退款记录、运营提醒、操作日志都要说「需要你自己打款」，客户余额不加。
func TestRefundManualPayout_OriginalTellsAdminToPay(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	e.seedCash("0")
	admin := e.newRefundAdmin()
	for _, m := range e.enableManualChannels() {
		t.Run(m, func(t *testing.T) {
			oid, no := e.unappliedPay(m)
			e.opsNoticeCount(e.orderNo(oid)) // 「没算进订单」那条提醒先发完
			rc, data := e.callDupRefund(admin, e.paymentID(no), `{"refund_method":"original"}`)
			if rc != code.RefundSuccess || data["manual_payout"] != true {
				t.Errorf("发起时就应说清要自己打款：code=%d data=%v", rc, data)
			}
			if s := fmt.Sprint(data["notices"]); !strings.Contains(s, "通过前先不要打款") {
				t.Errorf("还没审批，应写明通过之前先不要打款，不然会打两次：%s", s)
			}
			rid := e.r4Last(no)
			c := e.reqCtx("")
			c.Set("admin_id", admin)
			resp, arc := Get().AdminApproveRefund(e.ctx, c, &payment.AdminApproveRefundReq{Id: rid})
			if arc != codeManualPayout || !code.IsSuccess(arc) || !strings.Contains(resp.GetMsg(), "自己打款") {
				t.Errorf("审批应回成功码 %d 并说明要自己打款，得到 %d（成功码=%v）%q", codeManualPayout, arc, code.IsSuccess(arc), resp.GetMsg())
			}
			if st, mp := e.refundCol(rid, "status"), e.refundCol(rid, `extra->>'manual_payout'`); st != "3" || mp != "true" {
				t.Errorf("退款单应完成并标出要自己打款：status=%s manual_payout=%q", st, mp)
			}
			if got := e.cashBalance(); got != "0.00" {
				t.Errorf("选的是原路退回，不该加余额：%s", got)
			}
			e.opsNoticeCount(e.orderNo(oid))
			if all := strings.Join(e.opsNoticeContents(e.orderNo(oid)), "\n"); !strings.Contains(all, "自己打款") || !strings.Contains(all, e.refundCol(rid, "refund_no")) {
				t.Errorf("应有一条运营提醒说清哪张退款单要自己打款，现在的提醒：%s", all)
			} else if strings.Contains(all, "通过前先不要打款") {
				t.Errorf("已经通过了，不能再说先不要打款：%s", all)
			}
			var logs string
			_ = globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(string_agg(description, '｜' ORDER BY id), '') FROM operation_records WHERE user_id = $1 AND description LIKE '%' || $2 || '%'`,
				admin, e.refundCol(rid, "refund_no")).Scan(&logs)
			if strings.Count(logs, "自己打款") != 2 {
				t.Errorf("发起、审批两条操作日志都应写明要自己打款：%s", logs)
			}
			// 英文后台：渠道名不能还是中文的插件标题（外部插件的标题是作者起的，没有译名，除外）
			for _, n := range RefundNotices(e.ctx, "en", rid) {
				if n.Key == NoticeManualPayout && i18n.T("en", "pay_method."+m, nil) != "pay_method."+m && hasHan(n.Message) {
					t.Errorf("英文提示里混了中文：%s", n.Message)
				}
			}
			// 客户端：知道是人工打款，不会看到别的后台字段
			list, _ := Get().ListRefund(e.ctx, e.reqCtx(""), &payment.ListRefundReq{Page: 1, Limit: 50})
			for _, r := range list.List {
				if r.Id == rid && !r.GetExtra().GetFields()["manual_payout"].GetBoolValue() {
					t.Errorf("客户的退款记录应带 manual_payout，页面才不会写成「已退到原支付账户」：%v", r.GetExtra())
				}
			}
		})
	}
}

// 线下充值退款：充值的钱已经在余额里，退款是把钱退出去，不能「退到余额」。默认仍是原路退回，同样提示要自己打款。
func TestRefundManualPayout_RechargeStaysOriginal(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	e.seedCash("100")
	e.enableManualChannels()
	no := e.r4Payment(0, 1, `{}`)
	e.r4Exec(`UPDATE payments SET type = 'recharge', payment_method = 'offline', related_type = 'asset_account' WHERE payment_no = $1`, no)
	if _, rc := Get().CreateRefund(e.ctx, e.reqCtx(""), &payment.CreateRefundReq{PaymentId: e.paymentID(no), RefundAmount: "88"}); rc != code.RefundSuccess {
		t.Fatalf("申请 code=%d", rc)
	}
	rid := e.r4Last(no)
	if got := e.refundCol(rid, `extra->>'refund_method'`); got != "original" {
		t.Errorf("充值单退款只能退出去，得到 %q", got)
	}
	if rc := e.r4Approve(rid); rc != codeManualPayout {
		t.Errorf("审批应提示要自己打款（%d），得到 %d", codeManualPayout, rc)
	}
	if got := e.cashBalance(); got != "12.00" {
		t.Errorf("充值退款应从余额扣 88，剩 12，得到 %s", got)
	}
}

// 对照：会自动打款的渠道照旧。默认原路退回、渠道收到一次退款请求，回原来的成功码，没有「自己打款」的标记和提醒。
func TestRefundManualPayout_AutoChannelUnchanged(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	e.seedCash("0")
	admin := e.newRefundAdmin()
	g := e.newRecPay("t_mp_auto")
	oid, no := e.unappliedPay(g.name)
	before := e.opsNoticeCount(e.orderNo(oid))
	rc, data := e.callDupRefund(admin, e.paymentID(no), `{}`)
	rid := e.r4Last(no)
	if rc != code.RefundSuccess || data["refund_method"] != "original" || data["manual_payout"] == true {
		t.Fatalf("默认应照旧原路退回：code=%d data=%v", rc, data)
	}
	if arc := e.r4Approve(rid); arc != code.RefundSuccess {
		t.Fatalf("审批应照旧回 %d，得到 %d", code.RefundSuccess, arc)
	}
	if len(g.reqs) != 1 || g.reqs[0].Amount != "100.00" || e.cashBalance() != "0.00" {
		t.Fatalf("应由渠道退 100、余额不动：%+v 余额 %s", g.reqs, e.cashBalance())
	}
	if mp := e.refundCol(rid, `extra->>'manual_payout'`); mp != "" {
		t.Errorf("不该标要自己打款：%q", mp)
	}
	if after := e.opsNoticeCount(e.orderNo(oid)); after != before {
		t.Errorf("不该多发运营提醒：%d → %d", before, after)
	}
}

// 后台支付记录：能「退回多收的钱」的单，告诉弹窗原路退回要不要自己打款、默认该选哪个。
func TestRefundManualPayout_PaymentRecordTellsDialog(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	e.enableManualChannels()
	g := e.newRecPay("t_mp_dlg")
	for m, want := range map[string]string{"offline": "true balance", g.name: "false original"} {
		_, no := e.unappliedPay(m)
		info, rc := Get().AdminGetPayment(e.ctx, e.reqCtx(""), &payment.AdminGetPaymentReq{Id: e.paymentID(no)})
		if rc != code.PaymentModSuccess {
			t.Fatalf("支付记录详情 code=%d", rc)
		}
		ex := info.GetExtra().GetFields()
		if got := fmt.Sprintf("%v %s", ex["refund_manual_payout"].GetBoolValue(), ex["refund_default_method"].GetStringValue()); got != want {
			t.Errorf("%s：要自己打款、默认方式应为 %q，得到 %q", m, want, got)
		}
	}
}

// textOf 查一个文本值。
func textOf(e *gwEnv, sql string, args ...any) string {
	e.t.Helper()
	var s string
	if err := globals.DB.Pool.QueryRow(e.ctx, sql, args...).Scan(&s); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}

// 机器还有别的付款时列出来的清单（订单号、账单号、自动续费）是系统拼的中文，英文提示里要换掉；存着的那份不变。
func TestRefundNotice_OrdersFollowLanguage(t *testing.T) {
	const orders = "SO1、账单 INV1、自动续费"
	ns := []RefundNotice{{Key: NoticeInstanceKept, Vars: map[string]string{"instance": "web #1", "orders": orders}}}
	if got := withMessages("en", ns)[0].Message; hasHan(got) || !strings.Contains(got, "SO1, invoice INV1, auto-renewal") {
		t.Errorf("英文提示：%s", got)
	}
	if got := withMessages("zh", ns)[0].Message; !strings.Contains(got, orders) {
		t.Errorf("中文提示：%s", got)
	}
	if ns[0].Vars["orders"] != orders {
		t.Errorf("存库的值被改了：%s", ns[0].Vars["orders"])
	}
}
