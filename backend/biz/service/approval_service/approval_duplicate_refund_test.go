package approval_service_test

// 后台「退回多收的钱」走真实路由（2.6.3.1）：权限沿用「退款-通过」——只勾了它的角色能点，只勾了支付记录权限的不能；
// 建出来的退款单进审批中心，详情里能看出是哪个管理员代发起的；审批中心通过以后这笔退完，支付单置已退款。

import (
	"fmt"
	"testing"

	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
)

// dupGatewayPayment 一张网关已支付、记成「没算进订单」（订单已取消后才到账）的支付单。退款方式选退到余额，审批时不连渠道。
func (f *fixture) dupGatewayPayment(amount string) int64 {
	f.t.Helper()
	orderID := int64(9_100_000_000) + int64(f.next())
	return f.int(`
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status, paid_at, extra, created_at, updated_at)
		VALUES ($1, $2, 'pay', $3::numeric, 'alipay', 'alipay', 'order', $4, 1, NOW(),
		        jsonb_build_object('duplicate_of', '', 'duplicate_reason', 'order_closed', 'duplicate_at', NOW()), NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("APVD%s%d", f.sfx, f.next()), f.tenantID, amount, orderID)
}

func TestDuplicateRefund_ViaRoute_RefundApproverOnly_ThenApprovalCenter(t *testing.T) {
	f := setup(t)
	pid := f.dupGatewayPayment("5")
	path := fmt.Sprintf("/api/v1/admin/payments/%d/duplicate-refund", pid)
	payViewer := f.admin(f.role("支付记录", "admin:payments:get", "admin:payments::get", "admin:payments::sync:post", "admin:payments::confirm:post"))
	approver := f.admin(f.role("只有退款-通过", "admin:refunds::approve:post"))
	boss := f.superAdmin()
	bal := f.balance()

	r0 := f.call(payViewer, "POST", path, map[string]any{"refund_method": "balance"})
	if r0.Success || f.int(`SELECT COUNT(*) FROM refunds WHERE payment_id = $1`, pid) != 0 {
		t.Fatalf("只有支付记录权限、没有「退款-通过」的角色不能点：code=%d", r0.Code)
	}
	r1 := f.call(approver, "POST", path, map[string]any{"refund_method": "balance"})
	mustOK(t, "能审批退款的角色点退回多收的钱", r1)
	rid := int64(r1.Data["refund_id"].(float64))
	f.docs["refund"] = append(f.docs["refund"], rid)
	if s := f.status("refunds", rid); s != 0 {
		t.Fatalf("不自动审批：退款单应待审，得到 %d", s)
	}
	if n := f.int(`SELECT COUNT(*) FROM operation_records WHERE user_id = $1 AND module = 'payment' AND description LIKE '%退回多收的钱%'`, approver.id); n != 1 {
		t.Fatalf("应写 1 条操作日志，得到 %d", n)
	}

	d := f.call(boss, "GET", fmt.Sprintf("/api/v1/admin/approvals/refund/%d", rid), nil)
	mustOK(t, "审批详情", d)
	biz, _ := d.Data["biz"].(map[string]any)
	if biz["initiated_by_admin"] != float64(approver.id) || biz["initiated_by_admin_name"] != approver.name || biz["refund_method"] != "balance" {
		t.Fatalf("审批详情应看出是哪个管理员代发起、退到余额：%v", biz)
	}
	mustOK(t, "审批中心通过", f.call(boss, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", rid), map[string]any{"comment": "核对过，退"}))
	if s := f.status("refunds", rid); s != 3 {
		t.Fatalf("通过后退款单应完成，得到 %d", s)
	}
	if s := f.status("payments", pid); s != 4 {
		t.Fatalf("整笔退完，支付单应置已退款，得到 %d", s)
	}
	if b := f.balance(); !eqAmt(b, money.Add(bal, "5")) {
		t.Fatalf("退到余额：%s → %s，应 +5", bal, b)
	}
	r2 := f.call(approver, "POST", path, nil)
	mustCode(t, "退完以后再点", r2, code.RefundAlreadyExists)
}
