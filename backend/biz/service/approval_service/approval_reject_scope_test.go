package approval_service_test

// 复查第二轮建议修第 2 条：「线下入款」的范围扩到所有渠道后，有确认收款权限的人能在审批中心
// 「驳回」（关掉）客户正在付的支付宝 / 微信付款单，客户随后付成功了钱却入不了账。
// 现在：只有对公转账、USDT 的待支付单能驳回；其他渠道的单子在审批中心只能通过（人工确认收款），
// reject_supported / can_reject 对它们是 false，调驳回回 73007，支付单不动。两个版本都跑。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// gatewayPayment 一张支付宝的订单付款单（待支付：客户扫了码还没付完）。
func (f *fixture) gatewayPayment(method, amount string) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status, created_at, updated_at)
		VALUES ($1, $2, 'pay', $3::numeric, $4, $4, 'order', $5, 0, NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("APVG%s%d", f.sfx, f.next()), f.tenantID, amount, method, int64(7_000_000_000)+time.Now().UnixNano()%1e9).Scan(&id); err != nil {
		f.t.Fatalf("网关支付单: %v", err)
	}
	f.docs["offline_payment"] = append(f.docs["offline_payment"], id)
	return id
}

func TestGatewayPendingPaymentCannotBeRejected(t *testing.T) {
	f := setup(t)
	// 只有「支付记录查看 + 确认收款」的角色：复查人复现时用的就是它
	confirmer := f.admin(f.role("确认收款", "admin:payments:get", "admin:payments::confirm:post"))

	for _, method := range []string{"alipay", "wechat", "epay"} {
		pay := f.gatewayPayment(method, "88")
		path := fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d", pay)

		mustCode(t, method+" 驳回", f.call(confirmer, "POST", path+"/reject", map[string]any{"comment": "没收到"}), code.ApprovalRejectUnsupported)
		if s := f.status("payments", pay); s != 0 {
			t.Fatalf("%s 待支付单被驳回关掉了（状态 %d），客户随后付款会入不了账", method, s)
		}
		if n := f.int(`SELECT COUNT(*) FROM payments WHERE id = $1 AND extra ? 'reject_reason'`, pay); n != 0 {
			t.Fatalf("%s 待支付单不应写驳回原因", method)
		}
		if got := f.records("offline_payment", pay); got != "" {
			t.Fatalf("%s 驳回被拒后不能留审批记录，得到 %q", method, got)
		}
		if n := f.int(`SELECT COUNT(*) FROM approval_progress WHERE biz_type = 'offline_payment' AND biz_id = $1`, pay); n != 0 {
			t.Fatalf("%s 驳回被拒后不能留进度行", method)
		}

		d := f.call(confirmer, "GET", path, nil)
		mustOK(t, method+" 详情", d)
		if d.Data["reject_supported"] != false || d.Data["can_reject"] != false {
			t.Fatalf("%s 待支付单不能驳回：reject_supported=%v can_reject=%v", method, d.Data["reject_supported"], d.Data["can_reject"])
		}
		if d.Data["can_approve"] != true {
			t.Fatalf("%s 待支付单仍可以人工确认收款：can_approve=%v", method, d.Data["can_approve"])
		}
	}

	// 已经开始审（有进度）的网关单会出现在列表里：列表上同样不能驳回
	pay := f.gatewayPayment("alipay", "66")
	f.exec(`INSERT INTO approval_progress (biz_type, biz_id, steps, allow_same_approver, current_step, status, started_at, created_at, updated_at)
		VALUES ('offline_payment', $1, '[{"name":"审核","role_ids":[]}]'::jsonb, true, 1, 'pending', NOW(), NOW(), NOW())`, pay)
	l := f.call(confirmer, "GET", "/api/v1/admin/approvals?type=offline_payment&keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "列表", l)
	found := false
	for _, it := range l.Data["list"].([]any) {
		m := it.(map[string]any)
		if m["id"] == float64(pay) {
			found = true
			if m["reject_supported"] != false || m["can_reject"] != false || m["can_approve"] != true {
				t.Fatalf("列表里的网关单不能驳回、可以通过：%v", m)
			}
		}
	}
	if !found {
		t.Fatalf("已开始审的网关单应出现在线下入款列表里")
	}
	// 「待我审批」：能通过就还在里面
	mine := f.call(confirmer, "GET", "/api/v1/admin/approvals?mine=1&type=offline_payment&keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "待我审批", mine)
	if mine.Data["count"] != float64(1) {
		t.Fatalf("网关单能通过，应在待我审批里，得到 %v", mine.Data["count"])
	}

	// 对公转账、USDT：照旧能驳回，驳回即关单
	for _, method := range []string{"offline", "usdt"} {
		var id int64
		if method == "offline" {
			id = f.offline("50")
		} else {
			id = f.gatewayPayment("usdt", "50")
		}
		path := fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d", id)
		d := f.call(confirmer, "GET", path, nil)
		mustOK(t, method+" 详情", d)
		if d.Data["reject_supported"] != true || d.Data["can_reject"] != true {
			t.Fatalf("%s 待支付单应能驳回：%v / %v", method, d.Data["reject_supported"], d.Data["can_reject"])
		}
		mustOK(t, method+" 驳回", f.call(confirmer, "POST", path+"/reject", map[string]any{"comment": "流水里没有这笔"}))
		if s := f.status("payments", id); s != 3 {
			t.Fatalf("%s 驳回后支付单应关闭，得到 %d", method, s)
		}
	}
}
