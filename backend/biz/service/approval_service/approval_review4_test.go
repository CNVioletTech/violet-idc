package approval_service_test

// 后台「退回多收的钱」第四轮复核（2.6.3.1）：复核员 TestR4P 改写成正式用例。
// 权限只认「退款-通过」、别名不放宽别的路由（原样钉住）；四-P2-4「允许发起人自己审批」（很多站只有一个超管），
// 但审批详情要让前端认出「发起人就是当前审批人」（biz.initiated_by_admin / initiated_by_me），操作日志里发起和审批各有一条。

import (
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
)

func TestR4P_DuplicateRefund_Permissions_SelfApproveAllowed(t *testing.T) {
	f := setup(t)
	pid := f.dupGatewayPayment("5")
	path := fmt.Sprintf("/api/v1/admin/payments/%d/duplicate-refund", pid)
	body := map[string]any{"refund_method": "balance"}
	refunds := func() int64 { return f.int(`SELECT COUNT(*) FROM refunds WHERE payment_id = $1`, pid) }

	denied := []struct {
		name string
		auth []string
	}{
		{"只有退款-驳回", []string{"admin:refunds::reject:post"}},
		{"退款列表 / 详情查看", []string{"admin:refunds:get", "admin:refunds::get"}},
		{"审批中心-通过（新入口的点）", []string{"admin:approvals:get", "admin:approvals:::get", "admin:approvals:::approve:post"}},
		{"字面勾了新地址的权限点", []string{"admin:payments::duplicate-refund:post"}},
		{"支付记录全套 + 确认收款", []string{"admin:payments:get", "admin:payments::get", "admin:payments::sync:post", "admin:payments::confirm:post"}},
	}
	for _, d := range denied {
		a := f.admin(f.role(d.name, d.auth...))
		r := f.call(a, "POST", path, body)
		t.Logf("%-24s → success=%v code=%d；退款单 %d 张", d.name, r.Success, r.Code, refunds())
		if r.Success || refunds() != 0 {
			t.Errorf("%s 不应能发起", d.name)
		}
	}
	cust := f.customer()
	rc := f.call(cust, "POST", path, body)
	t.Logf("客户令牌调后台接口 → success=%v code=%d", rc.Success, rc.Code)
	if rc.Success || refunds() != 0 {
		t.Error("客户令牌不应能调")
	}

	// 别名没有放宽别的路由：只有「退款-通过」的角色调支付记录的其它接口
	approver := f.admin(f.role("只有退款-通过", "admin:refunds::approve:post"))
	others := []struct{ method, path string }{
		{"GET", "/api/v1/admin/payments?page=1&limit=10"},
		{"GET", fmt.Sprintf("/api/v1/admin/payments/%d", pid)},
		{"POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", pid)},
		{"POST", fmt.Sprintf("/api/v1/admin/payments/%d/sync", pid)},
	}
	for _, o := range others {
		r := f.call(approver, o.method, o.path, nil)
		t.Logf("只有退款-通过 调 %s %s → success=%v code=%d", o.method, o.path, r.Success, r.Code)
		if r.Success {
			t.Errorf("别名不应放宽 %s %s", o.method, o.path)
		}
	}

	// 有「退款-通过」的能点；同一个人在审批中心把自己发起的这张批掉（出厂 1 步流程）：允许
	r1 := f.call(approver, "POST", path, body)
	mustOK(t, "只有退款-通过的角色点", r1)
	rid := int64(r1.Data["refund_id"].(float64))
	rno, _ := r1.Data["refund_no"].(string)
	f.docs["refund"] = append(f.docs["refund"], rid)

	// 审批详情：发起人 id / 用户名，以及「是不是当前这个人发起的」。审批人要能看详情，给他补个只读权限的角色不合适，
	// 这里用另一个「退款审批」角色看（同样能看到发起人），再让发起人自己看（initiated_by_me=true）。
	self := f.admin(f.role("退款审批", finAuthorities...))
	r1b := f.call(self, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/duplicate-refund", f.dupGatewayPayment("6")), body)
	mustOK(t, "退款审批角色点", r1b)
	rid2 := int64(r1b.Data["refund_id"].(float64))
	rno2, _ := r1b.Data["refund_no"].(string)
	f.docs["refund"] = append(f.docs["refund"], rid2)
	other := f.admin(f.role("另一个退款审批", finAuthorities...))
	detail := func(a *admin, id int64) map[string]any {
		t.Helper()
		d := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/approvals/refund/%d", id), nil)
		mustOK(t, "审批详情", d)
		biz, _ := d.Data["biz"].(map[string]any)
		return biz
	}
	bSelf, bOther := detail(self, rid2), detail(other, rid2)
	t.Logf("发起人自己看：%v / %v / %v；别人看：%v / %v / %v", bSelf["initiated_by_admin"], bSelf["initiated_by_admin_name"], bSelf["initiated_by_me"],
		bOther["initiated_by_admin"], bOther["initiated_by_admin_name"], bOther["initiated_by_me"])
	if bSelf["initiated_by_admin"] != float64(self.id) || bSelf["initiated_by_me"] != true {
		t.Fatalf("发起人自己看详情：initiated_by_admin 应是自己、initiated_by_me=true：%v", bSelf)
	}
	if bOther["initiated_by_admin"] != float64(self.id) || bOther["initiated_by_admin_name"] != self.name || bOther["initiated_by_me"] != false {
		t.Fatalf("别人看详情：发起人是 %d、initiated_by_me=false：%v", self.id, bOther)
	}

	// 发起人自己在审批中心通过：允许，钱退出去
	bal := f.balance()
	r2 := f.call(self, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", rid2), map[string]any{"comment": "自己发起自己批"})
	t.Logf("发起人自己在审批中心通过 → success=%v code=%d；退款单 status=%d；余额 %s → %s", r2.Success, r2.Code, f.status("refunds", rid2), bal, f.balance())
	mustOK(t, "发起人自己审批", r2)
	if f.status("refunds", rid2) != 3 {
		t.Fatalf("自己批了应完成，得到 %d", f.status("refunds", rid2))
	}
	// 只有「退款-通过」的人发起、超管从原退款接口批：同样记一条审批日志（审批人是超管、不是发起人）
	boss := f.superAdmin()
	r3 := f.call(boss, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", rid), map[string]any{"remark": "核过"})
	mustOK(t, "超管从原退款接口批", r3)

	// 操作日志：发起、审批各一条（模块 payment，内容带退款单号）
	logs := func(adminID int64, no string) []string {
		t.Helper()
		rows, err := globals.DB.Pool.Query(f.ctx, `SELECT description || '｜' || COALESCE(comments, '') FROM operation_records
			WHERE user_id = $1 AND module = 'payment' AND description LIKE '%' || $2 || '%' ORDER BY id`, adminID, no)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	selfLogs, approverLogs, bossLogs := logs(self.id, rno2), logs(approver.id, rno), logs(boss.id, rno)
	t.Logf("自己发起自己批的日志：%q；只有退款-通过的人发起：%q；超管审批：%q", selfLogs, approverLogs, bossLogs)
	if len(selfLogs) != 2 || !strings.Contains(selfLogs[0], "退回多收的钱：") || !strings.Contains(selfLogs[1], "审批通过") || !strings.Contains(selfLogs[1], "发起人自己审批") {
		t.Fatalf("自己发起自己批：发起、审批各一条，审批那条注明发起人自己审批：%q", selfLogs)
	}
	if len(approverLogs) != 1 || len(bossLogs) != 1 || !strings.Contains(bossLogs[0], "审批通过") || strings.Contains(bossLogs[0], "发起人自己审批") ||
		!strings.Contains(bossLogs[0], fmt.Sprintf("id=%d", approver.id)) {
		t.Fatalf("别人发起、超管审批：发起人一条、审批人一条（写明发起人）：%q / %q", approverLogs, bossLogs)
	}
}
