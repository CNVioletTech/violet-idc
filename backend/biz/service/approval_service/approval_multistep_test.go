package approval_service_test

// 多步审核（商业版）：配成两步后，第一步通过不会放款 / 退款 / 入账 / 开票，第二步通过才执行；
// 任一步驳回后不执行。原接口按方案 C：前置步骤没审完回 73006，钱和状态都不动。

import (
	"fmt"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// twoSteps 第一步只给 r1、第二步只给 r2，不能连审。
func twoSteps(r1, r2 int64) string {
	return fmt.Sprintf(`[{"name":"财务初审","role_ids":[%d]},{"name":"财务主管复核","role_ids":[%d]}]`, r1, r2)
}

func TestTwoStepRefund(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	a1, a2 := f.admin(r1), f.admin(r2)
	f.setFlow("refund", twoSteps(r1, r2), false)

	rf := f.refund("40")
	path := fmt.Sprintf("/api/v1/admin/approvals/refund/%d", rf)
	trBefore := f.int(`SELECT COUNT(*) FROM transaction_records WHERE tenant_id = $1 AND type = 'refund'`, f.tenantID)

	// 第一步只能 r1 审
	mustCode(t, "主管审第一步", f.call(a2, "POST", path+"/approve", nil), code.ApprovalRoleDenied)
	// 原接口：还有前置步骤，不放行，钱和状态都不动
	mustCode(t, "原接口在第一步", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", rf), nil), code.ApprovalPriorSteps)
	mustCode(t, "原接口在第一步（主管）", f.call(a2, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", rf), nil), code.ApprovalPriorSteps)

	// 「待我审批」：第一步时 a1 有、a2 没有
	if n := mineCount(f, a1, "refund"); n != 1 {
		t.Fatalf("第一步时专员的待我审批应有 1 张，得到 %d", n)
	}
	if n := mineCount(f, a2, "refund"); n != 0 {
		t.Fatalf("第一步时主管的待我审批应为 0，得到 %d", n)
	}

	res := f.call(a1, "POST", path+"/approve", map[string]any{"comment": "初审通过"})
	mustOK(t, "第一步通过", res)
	if res.Data["finished"] != false || res.Data["next_step"].(float64) != 2 || res.Data["next_step_name"] != "财务主管复核" {
		t.Fatalf("第一步通过只流转: %v", res.Data)
	}
	// 第一步通过后：退款单仍待审、钱没退、没有退款流水
	if s := f.status("refunds", rf); s != 0 {
		t.Fatalf("第一步通过后退款单应仍为待审核，得到 %d", s)
	}
	if b := f.balance(); !eqAmt(b, "960") {
		t.Fatalf("第一步通过后不能退钱，余额应为 960，得到 %s", b)
	}
	if n := f.int(`SELECT COUNT(*) FROM transaction_records WHERE tenant_id = $1 AND type = 'refund'`, f.tenantID); n != trBefore {
		t.Fatalf("第一步通过后不能有退款流水")
	}
	if n := mineCount(f, a2, "refund"); n != 1 {
		t.Fatalf("第二步时主管的待我审批应有 1 张，得到 %d", n)
	}
	// 第二步只能 r2；r1 的人（就算是另一个人）也不行
	mustCode(t, "专员审第二步", f.call(f.admin(r1), "POST", path+"/approve", nil), code.ApprovalRoleDenied)
	// 详情：第 1 步已通过、第 2 步当前
	d := f.call(a2, "GET", path, nil)
	mustOK(t, "详情", d)
	fl := d.Data["flow"].(map[string]any)
	steps := fl["steps"].([]any)
	if fl["current_step"].(float64) != 2 || steps[0].(map[string]any)["state"] != "approved" || steps[1].(map[string]any)["state"] != "current" {
		t.Fatalf("详情流程不对: %v", fl)
	}

	// 第二步：主管用原接口执行（当前就是最后一步，原接口放行）
	mustOK(t, "原接口执行最后一步", f.call(a2, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", rf), map[string]any{"remark": "复核同意"}))
	if s := f.status("refunds", rf); s != 3 {
		t.Fatalf("第二步通过后退款单应为已完成，得到 %d", s)
	}
	if b := f.balance(); !eqAmt(b, "1000") {
		t.Fatalf("第二步通过后钱应退回，余额 1000，得到 %s", b)
	}
	if got := f.records("refund", rf); got != "1:approve:center:false,2:approve:legacy:true" {
		t.Fatalf("审批记录 %q", got)
	}
}

func TestTwoStepWithdrawalRejectAtSecondStep(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	a1, a2 := f.admin(r1), f.admin(r2)
	f.setFlow("withdrawal", twoSteps(r1, r2), true)

	w := f.withdrawal("60")
	path := fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d", w)
	mustOK(t, "第一步通过", f.call(a1, "POST", path+"/approve", map[string]any{"comment": "信息无误"}))
	if s, fr := f.status("withdrawals", w), f.frozen(); s != 0 || !eqAmt(fr, "60") {
		t.Fatalf("第一步通过后不能放款：状态 %d、冻结 %s", s, fr)
	}
	// 当前已是最后一步，但这一步只给主管：专员用原接口放款被拦
	mustCode(t, "专员用原接口放款（第二步不归他）", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/approve", w), nil), code.ApprovalRoleDenied)
	if s, fr := f.status("withdrawals", w), f.frozen(); s != 0 || !eqAmt(fr, "60") {
		t.Fatalf("被拦下后不能放款：状态 %d、冻结 %s", s, fr)
	}
	// 第二步驳回：原驳回逻辑执行，钱退回余额，不放款
	mustOK(t, "第二步驳回", f.call(a2, "POST", path+"/reject", map[string]any{"comment": "金额异常，退回"}))
	if s := f.status("withdrawals", w); s != 2 {
		t.Fatalf("驳回后应为已驳回(2)，得到 %d", s)
	}
	if b, fr := f.balance(), f.frozen(); !eqAmt(b, "1000") || !eqAmt(fr, "0") {
		t.Fatalf("驳回后余额/冻结应为 1000/0，得到 %s/%s", b, fr)
	}
	mustCode(t, "驳回后再通过", f.call(a2, "POST", path+"/approve", nil), code.ApprovalNotPending)
	if got := f.records("withdrawal", w); got != "1:approve:center:false,2:reject:center:true" {
		t.Fatalf("审批记录 %q", got)
	}

	// 第一步就驳回（用原驳回接口）：任何一步都能驳回，驳回即结束
	w2 := f.withdrawal("30")
	mustCode(t, "主管驳回第一步（角色不对）", f.call(a2, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/reject", w2), nil), code.ApprovalRoleDenied)
	mustOK(t, "专员用原接口驳回第一步", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/reject", w2), map[string]any{"note": "账号不对"}))
	if s, b := f.status("withdrawals", w2), f.balance(); s != 2 || !eqAmt(b, "1000") {
		t.Fatalf("第一步驳回后：状态 %d 余额 %s", s, b)
	}
	if got := f.records("withdrawal", w2); got != "1:reject:legacy:true" {
		t.Fatalf("审批记录 %q", got)
	}
}

func TestTwoStepOfflinePayment(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	a1, a2 := f.admin(r1), f.admin(r2)
	f.setFlow("offline_payment", twoSteps(r1, r2), false)

	o := f.offline("200")
	path := fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d", o)
	mustCode(t, "原接口确认收款（还差一步）", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", o), nil), code.ApprovalPriorSteps)
	mustOK(t, "第一步通过", f.call(a1, "POST", path+"/approve", map[string]any{"comment": "水单已核"}))
	if s, b := f.status("payments", o), f.balance(); s != 0 || !eqAmt(b, "1000") {
		t.Fatalf("第一步通过后不能入账：状态 %d 余额 %s", s, b)
	}
	mustCode(t, "专员用原接口执行最后一步（角色不对）", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", o), nil), code.ApprovalRoleDenied)
	if s := f.status("payments", o); s != 0 {
		t.Fatalf("被拦下后支付单不能动，得到 %d", s)
	}
	mustOK(t, "第二步通过", f.call(a2, "POST", path+"/approve", map[string]any{"trade_no": "BANK-FLOW-9"}))
	if s, b := f.status("payments", o), f.balance(); s != 1 || !eqAmt(b, "1200") {
		t.Fatalf("第二步通过后应入账：状态 %d 余额 %s", s, b)
	}

	// 两步时在第 2 步驳回：挂订单的线下支付单关闭，订单仍待支付（客户可以重新发起付款），余额不动
	var orderID int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, expires_at)
		VALUES ($1, $2, 'new', 0, 88, 88, NOW() + interval '1 day') RETURNING id`, f.tenantID, "APVORD"+f.sfx).Scan(&orderID); err != nil {
		t.Fatalf("订单: %v", err)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM orders WHERE id = %d`, orderID))
	var op int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status)
		VALUES ($1, $2, 'pay', 88, 'offline', 'offline', 'order', $3, 0) RETURNING id`, "APVOP"+f.sfx, f.tenantID, orderID).Scan(&op); err != nil {
		t.Fatalf("订单的线下支付单: %v", err)
	}
	f.docs["offline_payment"] = append(f.docs["offline_payment"], op)
	before := f.balance()
	p2 := fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d", op)
	mustOK(t, "第一步通过", f.call(a1, "POST", p2+"/approve", nil))
	mustCode(t, "专员驳回第二步（角色不对）", f.call(a1, "POST", p2+"/reject", map[string]any{"comment": "x"}), code.ApprovalRoleDenied)
	mustOK(t, "主管驳回第二步", f.call(a2, "POST", p2+"/reject", map[string]any{"comment": "核对银行流水没有这笔"}))
	if s, os := f.status("payments", op), f.status("orders", orderID); s != 3 || os != 0 {
		t.Fatalf("驳回后支付单应已关闭(3)、订单仍待支付(0)，得到 %d / %d", s, os)
	}
	if b := f.balance(); b != before {
		t.Fatalf("驳回不动钱：%s → %s", before, b)
	}
	if got := f.records("offline_payment", op); got != "1:approve:center:false,2:reject:center:true" {
		t.Fatalf("审批记录 %q", got)
	}
}

// 不能连审：同一个人审过第一步，第二步（审批中心或原接口）都不能再审；换个人可以。
// 步骤没配角色：按原审批权限点判断。能连审时同一个人可以走完两步。
func TestSameApproverRule(t *testing.T) {
	f := setup(t)
	r := f.role("财务", finAuthorities...)
	x, y := f.admin(r), f.admin(r)
	f.setFlow("withdrawal", `[{"name":"初审","role_ids":[]},{"name":"复核","role_ids":[]}]`, false)

	w := f.withdrawal("20")
	path := fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d", w)
	mustOK(t, "x 审第一步", f.call(x, "POST", path+"/approve", nil))
	mustCode(t, "x 再审第二步", f.call(x, "POST", path+"/approve", nil), code.ApprovalSameApprover)
	mustCode(t, "x 用原接口审第二步", f.call(x, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/approve", w), nil), code.ApprovalSameApprover)
	if n := mineCount(f, x, "withdrawal"); n != 0 {
		t.Fatalf("x 已审过第一步，待我审批里不该再有它，得到 %d", n)
	}
	mustOK(t, "y 审第二步（原接口）", f.call(y, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/approve", w), map[string]any{"payout_ref": "B-9"}))
	if s := f.status("withdrawals", w); s != 1 {
		t.Fatalf("应已放款，得到 %d", s)
	}

	f.setFlow("withdrawal", `[{"name":"初审","role_ids":[]},{"name":"复核","role_ids":[]}]`, true)
	w2 := f.withdrawal("20")
	p2 := fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d", w2)
	mustOK(t, "x 审第一步", f.call(x, "POST", p2+"/approve", nil))
	mustOK(t, "x 审第二步（允许连审）", f.call(x, "POST", p2+"/approve", nil))
	if s := f.status("withdrawals", w2); s != 1 {
		t.Fatalf("允许连审时同一人走完两步应已放款，得到 %d", s)
	}

	// 超级管理员不受步骤角色限制
	other := f.role("别的角色", "admin:withdrawals:get")
	f.setFlow("withdrawal", fmt.Sprintf(`[{"name":"只给别的角色","role_ids":[%d]}]`, other), true)
	w3 := f.withdrawal("10")
	mustCode(t, "财务审只给别的角色的步骤", f.call(x, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w3), nil), code.ApprovalRoleDenied)
	mustOK(t, "超管审", f.call(f.superAdmin(), "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w3), nil))
}

// 单据从第一次被审批起按当时的配置走完：中途改配置只影响还没开始审的单据。
func TestFlowSnapshot(t *testing.T) {
	f := setup(t)
	r := f.role("财务", finAuthorities...)
	x, y := f.admin(r), f.admin(r)
	f.setFlow("refund", `[{"name":"初审","role_ids":[]},{"name":"复核","role_ids":[]}]`, true)

	started := f.refund("10")
	fresh := f.refund("10")
	mustOK(t, "开始审", f.call(x, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", started), nil))
	// 改回 1 步
	sf := f.call(f.superAdmin(), "PUT", "/api/v1/admin/approval-flows/refund", map[string]any{"steps": []map[string]any{{"name": "审核", "role_ids": []int64{}}}})
	mustOK(t, "改成 1 步", sf)
	if sf.Data["in_progress"].(float64) < 1 {
		t.Fatalf("配置页应显示还有进行中的单据: %v", sf.Data)
	}
	// 已开始的那张仍要走第 2 步
	d := f.call(y, "GET", fmt.Sprintf("/api/v1/admin/approvals/refund/%d", started), nil)
	if d.Data["total_steps"].(float64) != 2 || d.Data["current_step"].(float64) != 2 {
		t.Fatalf("已开始的单据应按开始时的 2 步走: %v", d.Data)
	}
	// 没开始的那张按新配置 1 步：原接口直接执行
	mustOK(t, "新配置 1 步：原接口直接退款", f.call(y, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", fresh), nil))
	if s := f.status("refunds", fresh); s != 3 {
		t.Fatalf("应已退款，得到 %d", s)
	}
	mustOK(t, "已开始的走完第 2 步", f.call(y, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", started), nil))
	if s := f.status("refunds", started); s != 3 {
		t.Fatalf("应已退款，得到 %d", s)
	}
}

func TestFlowConfigAPI(t *testing.T) {
	f := setup(t)
	sa := f.superAdmin()
	r := f.role("财务", finAuthorities...)

	l := f.call(sa, "GET", "/api/v1/admin/approval-flows", nil)
	mustOK(t, "配置列表", l)
	list := l.Data["list"].([]any)
	if len(list) != 4 {
		t.Fatalf("商业版应有 4 类，得到 %d", len(list))
	}
	for _, it := range list {
		m := it.(map[string]any)
		if m["is_default"] != true || len(m["steps"].([]any)) != 1 || m["allow_same_approver"] != true {
			t.Fatalf("出厂配置应为 1 步、可以连审: %v", m)
		}
		if m["reject_supported"] != true || m["reject_authority"] == "" {
			t.Fatalf("四类都能驳回: %v", m)
		}
	}
	put := func(body map[string]any) apiResp {
		return f.call(sa, "PUT", "/api/v1/admin/approval-flows/fapiao", body)
	}
	mustCode(t, "0 步", put(map[string]any{"steps": []any{}}), code.ApprovalFlowStepsInvalid)
	mustCode(t, "4 步", put(map[string]any{"steps": []any{map[string]any{}, map[string]any{}, map[string]any{}, map[string]any{}}}), code.ApprovalFlowStepsInvalid)
	mustCode(t, "不存在的角色", put(map[string]any{"steps": []any{map[string]any{"role_ids": []int64{987654321}}}}), code.ApprovalFlowRoleInvalid)
	mustCode(t, "名称太长", put(map[string]any{"steps": []any{map[string]any{"name": "一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三"}}}), code.ApprovalFlowNameTooLong)
	mustCode(t, "未知类型", f.call(sa, "PUT", "/api/v1/admin/approval-flows/nope", map[string]any{"steps": []any{map[string]any{}}}), code.ApprovalTypeUnknown)
	res := put(map[string]any{"steps": []any{
		map[string]any{"name": "", "role_ids": []int64{r, r}},
		map[string]any{"name": "主管", "role_ids": []int64{}},
	}, "allow_same_approver": false})
	mustOK(t, "保存", res)
	steps := res.Data["steps"].([]any)
	s1 := steps[0].(map[string]any)
	if len(steps) != 2 || s1["name"] != "第 1 步" || len(s1["role_ids"].([]any)) != 1 || res.Data["allow_same_approver"] != false || res.Data["is_default"] != false {
		t.Fatalf("保存结果不对（空名称补默认、角色去重）: %v", res.Data)
	}
	if roles := s1["roles"].([]any); len(roles) != 1 || roles[0].(map[string]any)["name"] == "" {
		t.Fatalf("应带上角色名称: %v", s1)
	}
	if steps[1].(map[string]any)["anyone_with_permission"] != true {
		t.Fatalf("没配角色的步骤应标为按原权限点: %v", steps[1])
	}
	// 没有配置权限点的角色调不了
	if r := f.call(f.admin(r), "PUT", "/api/v1/admin/approval-flows/fapiao", map[string]any{"steps": []any{map[string]any{}}}); r.Success {
		t.Fatal("没有「审批流程-修改」权限点的角色不能改配置")
	}
}

func mineCount(f *fixture, a *admin, typ string) int {
	f.t.Helper()
	r := f.call(a, "GET", "/api/v1/admin/approvals?mine=1&type="+typ+"&keyword=审批测试客户"+f.sfx, nil)
	mustOK(f.t, "待我审批", r)
	return int(r.Data["count"].(float64))
}

// 步骤里配了角色也不多给：靠替代权限点进审批中心（没勾审批中心「通过」）的角色，必须有这一类原来的
// 通过权限点才能审；只有别的类的通过权限，即使被配进了这一类的步骤也不行（blocked_reason=center_permission）。
func TestAlternativeApproveNeedsTypePermission(t *testing.T) {
	f := setup(t)
	refundApprover := f.role("只有退款通过", "admin:refunds:get", "admin:refunds::approve:post", "admin:withdrawals:get")
	x := f.admin(refundApprover)
	f.setFlow("withdrawal", fmt.Sprintf(`[{"name":"初审","role_ids":[%d]}]`, refundApprover), true)
	w := f.withdrawal("12")
	l := f.call(x, "GET", "/api/v1/admin/approvals?type=withdrawal&keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "列表", l)
	it := l.Data["list"].([]any)[0].(map[string]any)
	if it["can_approve"] != false || it["blocked_reason"] != "center_permission" {
		t.Fatalf("配进了提现步骤但没有提现放款权限、也没勾审批中心通过：按钮不亮，得到 %v", it)
	}
	mustCode(t, "审提现", f.call(x, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w), nil), code.ApprovalRoleDenied)
	// 勾上审批中心「通过」以后，按配置的步骤角色可以审（这是管理员明确配的）
	y := f.admin(f.role("退款通过加审批中心通过", "admin:refunds:get", "admin:refunds::approve:post", "admin:withdrawals:get", "admin:approvals:::approve:post"))
	f.setFlow("withdrawal", fmt.Sprintf(`[{"name":"初审","role_ids":[%d]}]`, y.role), true)
	mustOK(t, "勾了审批中心通过、配在步骤里", f.call(y, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w), nil))
}

// 复查问题 1：多步时，只能审第 1 步的人不能用原「确认收款」接口一个人确认任何渠道的待支付单
// （以前只拦对公转账 / USDT，支付宝 / 微信 / 易支付的单子直接入账、没有审批记录）。
// 其他渠道的单子要走同一条审批流：在审批中心按单据号审第 1 步，之后出现在列表里，最后一步才入账。
func TestConfirmAnyChannelCannotBypassFlow(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("专员", finAuthorities...), f.role("主管", finAuthorities...)
	a1, a2 := f.admin(r1), f.admin(r2)
	f.setFlow("offline_payment", twoSteps(r1, r2), false)

	for _, method := range []string{"alipay", "wechat", "epay"} {
		var id int64
		if err := globals.DB.Pool.QueryRow(f.ctx, `
			INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, created_at, updated_at)
			VALUES ($1, $2, 'recharge', 500, $3, 'asset_account', $4, 0, NOW(), NOW()) RETURNING id`,
			fmt.Sprintf("APVX%s%d", f.sfx, f.next()), f.tenantID, method, f.cashID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		f.docs["offline_payment"] = append(f.docs["offline_payment"], id)
		before := f.balance()
		for _, who := range []*admin{a1, a2} {
			res := f.call(who, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", id), map[string]any{"trade_no": "fake"})
			if res.Success || res.Code != code.ApprovalPriorSteps {
				t.Fatalf("%s 待支付单：多步时原确认收款接口必须被拦（73006），得到 code=%d success=%v", method, res.Code, res.Success)
			}
		}
		if s, b, rec := f.status("payments", id), f.balance(), f.records("offline_payment", id); s != 0 || b != before || rec != "" {
			t.Fatalf("%s：被拦后支付单、余额、审批记录都不能动，得到 状态 %d 余额 %s→%s 记录 %q", method, s, before, b, rec)
		}
		// 默认列表里没有还没开始审的网关渠道待支付单
		if inList(f, a1, "offline_payment", id) {
			t.Fatalf("%s 待支付单还没开始审，不该出现在默认列表里", method)
		}
		// 走审批流：专员在审批中心审第 1 步 → 出现在列表里 → 主管审第 2 步才入账
		if r := f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/approve", id), map[string]any{"comment": "核对过"}); !r.Success || r.Data["finished"] != false {
			t.Fatalf("%s：专员在审批中心审第 1 步应成功并流转，得到 %+v", method, r)
		}
		if s, b := f.status("payments", id), f.balance(); s != 0 || b != before {
			t.Fatalf("%s：第 1 步通过后不能入账", method)
		}
		if !inList(f, a2, "offline_payment", id) {
			t.Fatalf("%s：开始审以后应出现在审批中心列表里", method)
		}
		mustOK(t, method+" 主管用原接口执行第 2 步", f.call(a2, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", id), map[string]any{"trade_no": "T-" + method}))
		if s, b := f.status("payments", id), f.balance(); s != 1 || num(t, b)-num(t, before) != 500 {
			t.Fatalf("%s：第 2 步通过后才入账，得到 状态 %d 余额 %s→%s", method, s, before, b)
		}
		if rec := f.records("offline_payment", id); rec != "1:approve:center:false,2:approve:legacy:true" {
			t.Fatalf("%s 审批记录 %q", method, rec)
		}
	}
}

func inList(f *fixture, a *admin, typ string, id int64) bool {
	f.t.Helper()
	r := f.call(a, "GET", "/api/v1/admin/approvals?type="+typ+"&limit=200&keyword=审批测试客户"+f.sfx, nil)
	mustOK(f.t, "列表", r)
	for _, it := range r.Data["list"].([]any) {
		if it.(map[string]any)["id"].(float64) == float64(id) {
			return true
		}
	}
	return false
}
