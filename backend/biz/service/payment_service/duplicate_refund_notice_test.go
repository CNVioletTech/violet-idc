package payment_service

// 提醒里的退款流程（2.6.3.1）：没算进订单的钱改由管理员在后台「支付记录」里点「退回多收的钱」发起退款（见 admin_duplicate_refund.go）。

import (
	"strings"
	"testing"

	"Printf/backend_template/pkg/code"
)

// 提醒里的退款流程改成新入口（2.6.3.1）：重复收款的提醒、换渠道放行时「查不了单」的提醒都教管理员在后台「支付记录」里
// 点「退回多收的钱」再到「审批中心」通过；不再让客户去用户中心申请（新控制台客户侧没有这个页面）。
func TestDuplicateNotices_TellAdminToUseRefundExtraButton(t *testing.T) {
	e := newGwEnv(t)
	oid, _, _ := e.dupPayment("t_dr4")
	e.opsNoticeCount(e.orderNo(oid)) // 提醒是后台发的：等条数稳定
	dupNotice := strings.Join(e.opsNoticeContents(e.orderNo(oid)), "\n")

	a, b := e.newSwPay("t_dr4_c"), e.newSwPay("t_dr4_d")
	oid2 := e.newOrder("66")
	e.mustPend(a.name, oid2)
	if err := e.pm.SetEnabled(e.ctx, a.name, false); err != nil {
		t.Fatal(err)
	}
	if _, rc := e.payWith(b.name, oid2); rc != code.OrderSuccess {
		t.Fatalf("前提：a 停用时换 b 放行：rc=%d", rc)
	}
	e.opsNoticeCount(e.orderNo(oid2))
	unprobeable := strings.Join(e.opsNoticeContents(e.orderNo(oid2)), "\n")
	t.Logf("重复收款提醒：%s\n查不了单提醒：%s", dupNotice, unprobeable)
	for name, s := range map[string]string{"重复收款": dupNotice, "查不了单": unprobeable} {
		if !strings.Contains(s, "「支付记录」里对这张支付单点「退回多收的钱」，再到「审批中心」通过") {
			t.Errorf("%s的提醒应教管理员用「退回多收的钱」：%q", name, s)
		}
		if strings.Contains(s, "用户中心") || strings.Contains(s, "可在系统里退款") {
			t.Errorf("%s的提醒不应再让客户去用户中心申请 / 只说可在系统里退款：%q", name, s)
		}
	}
}
