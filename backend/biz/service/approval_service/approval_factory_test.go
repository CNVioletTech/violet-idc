package approval_service_test

// 出厂配置（每类 1 步、不限角色）：两个版本都跑。
//
// 守的是「行为必须和现在完全一样」：原接口（退款 / 提现 / 确认收款）走真实路由、真实鉴权，
// 结果与改造前相同，只是多写了一条审批记录；审批中心的通过 / 驳回执行的是同一段原逻辑。

import (
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"

	"Printf/backend_template/pkg/code"
)

// 财务专员：原有的查看 / 审批权限点 + 审批中心的权限点。
var finAuthorities = []string{
	"admin:refunds:get", "admin:refunds::approve:post", "admin:refunds::reject:post",
	"admin:withdrawals:get", "admin:withdrawals::approve:post", "admin:withdrawals::reject:post",
	"admin:payments:get", "admin:payments::confirm:post",
	"admin:fapiao-requests:get", "admin:fapiao-requests::issue:post", "admin:fapiao-requests::reject:post",
	"admin:approvals:get", "admin:approvals:::get", "admin:approvals:::approve:post", "admin:approvals:::reject:post",
	"admin:approval-records:get",
}

func TestFactoryLegacyEndpointsUnchanged(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务专员", finAuthorities...))

	// ---- 退款：原接口通过 → 钱原路退回，记一条 legacy 记录 ----
	r1 := f.refund("30")
	if b := f.balance(); !eqAmt(b, "970") {
		t.Fatalf("下单后余额应为 970，得到 %s", b)
	}
	mustOK(t, "原接口退款通过", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", r1), map[string]any{"remark": "同意退款"}))
	if s := f.status("refunds", r1); s != 3 {
		t.Fatalf("退款单应为已完成(3)，得到 %d", s)
	}
	if b := f.balance(); !eqAmt(b, "1000") {
		t.Fatalf("退款后余额应回到 1000，得到 %s", b)
	}
	if got := f.records("refund", r1); got != "1:approve:legacy:true" {
		t.Fatalf("审批记录 %q", got)
	}
	if c := f.scalar(`SELECT comment FROM approval_records WHERE biz_type = 'refund' AND biz_id = $1`, r1); c != "同意退款" {
		t.Fatalf("记录里的意见应取原接口的 remark，得到 %q", c)
	}
	// 重复通过：原接口照旧回「已处理」，不写第二条记录
	if r := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", r1), nil); r.Success || r.Code != code.RefundAlreadyProcessed {
		t.Fatalf("重复通过应回 %d，得到 %d", code.RefundAlreadyProcessed, r.Code)
	}
	if got := f.records("refund", r1); got != "1:approve:legacy:true" {
		t.Fatalf("重复通过不该多写记录: %q", got)
	}

	// ---- 退款：原接口驳回（原因必填的校验照旧）----
	r2 := f.refund("20")
	if r := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/reject", r2), map[string]any{}); r.Success {
		t.Fatal("原驳回接口不填原因应失败（与改造前一致）")
	}
	if got := f.records("refund", r2); got != "" {
		t.Fatalf("失败的驳回不该写记录: %q", got)
	}
	mustOK(t, "原接口退款驳回", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/reject", r2), map[string]any{"reject_reason": "不符合退款条件"}))
	if s := f.status("refunds", r2); s != 4 {
		t.Fatalf("退款单应为已拒绝(4)，得到 %d", s)
	}
	if b := f.balance(); !eqAmt(b, "980") {
		t.Fatalf("驳回不动钱，余额应为 980，得到 %s", b)
	}
	if got := f.records("refund", r2); got != "1:reject:legacy:true" {
		t.Fatalf("审批记录 %q", got)
	}

	// ---- 提现：放款只解冻；驳回原样退回余额（不填说明也行，与改造前一致）----
	w1 := f.withdrawal("50")
	mustOK(t, "原接口放款", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/approve", w1), map[string]any{"payout_ref": "BANK-001", "note": "已打款"}))
	if s := f.status("withdrawals", w1); s != 1 {
		t.Fatalf("提现单应为已放款(1)，得到 %d", s)
	}
	if b, fr := f.balance(), f.frozen(); !eqAmt(b, "930") || !eqAmt(fr, "0") {
		t.Fatalf("放款后余额/冻结应为 930/0，得到 %s/%s", b, fr)
	}
	w2 := f.withdrawal("40")
	mustOK(t, "原接口驳回提现（空请求体）", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/reject", w2), nil))
	if b, fr := f.balance(), f.frozen(); !eqAmt(b, "930") || !eqAmt(fr, "0") {
		t.Fatalf("驳回后余额/冻结应为 930/0，得到 %s/%s", b, fr)
	}
	if got := f.records("withdrawal", w1) + "|" + f.records("withdrawal", w2); got != "1:approve:legacy:true|1:reject:legacy:true" {
		t.Fatalf("提现审批记录 %q", got)
	}

	// ---- 线下入款：确认收款入账；重复确认照旧回「已确认」、不重复入账、不多写记录 ----
	o1 := f.offline("100")
	mustOK(t, "原接口确认收款", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", o1), map[string]any{"trade_no": "BANK-FLOW-1", "remark": "到账"}))
	if s := f.status("payments", o1); s != 1 {
		t.Fatalf("支付单应为已支付(1)，得到 %d", s)
	}
	if b := f.balance(); !eqAmt(b, "1030") {
		t.Fatalf("确认收款后余额应为 1030，得到 %s", b)
	}
	if r := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", o1), nil); !r.Success || r.Code != code.PaymentModAlreadyConfirmed {
		t.Fatalf("重复确认应回成功码 %d，得到 %d", code.PaymentModAlreadyConfirmed, r.Code)
	}
	if b := f.balance(); !eqAmt(b, "1030") {
		t.Fatalf("重复确认不能重复入账，余额 %s", b)
	}
	if got := f.records("offline_payment", o1); got != "1:approve:legacy:true" {
		t.Fatalf("线下入款审批记录 %q", got)
	}
	// 不存在的单据：守卫不介入，原接口照旧回它自己的错误
	if r := f.call(a, "POST", "/api/v1/admin/refunds/987654321987/approve", nil); r.Success || r.Code != code.RefundNotFound {
		t.Fatalf("不存在的退款单应回 %d，得到 %d", code.RefundNotFound, r.Code)
	}
}

func TestFactoryApprovalCenter(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务专员", finAuthorities...))

	// 列表：能看到的类型 + 待审数
	r3 := f.refund("25")
	w3 := f.withdrawal("15")
	o2 := f.offline("60")
	list := f.call(a, "GET", "/api/v1/admin/approvals?status=pending&keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "审批中心列表", list)
	items, _ := list.Data["list"].([]any)
	if len(items) != 3 {
		t.Fatalf("这个客户应有 3 张待审单据，得到 %d: %v", len(items), list.Data)
	}
	for _, it := range items {
		m := it.(map[string]any)
		if m["current_step"].(float64) != 1 || m["total_steps"].(float64) != 1 || m["final_step"] != true || m["can_approve"] != true {
			t.Fatalf("出厂 1 步：当前第 1 步、共 1 步、通过即执行、能审，得到 %v", m)
		}
	}

	// 退款：审批中心通过 = 原退款逻辑
	res := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r3), map[string]any{"comment": "同意"})
	mustOK(t, "审批中心退款通过", res)
	if res.Data["finished"] != true || res.Data["status"] != "approved" {
		t.Fatalf("1 步通过应直接执行: %v", res.Data)
	}
	if s := f.status("refunds", r3); s != 3 {
		t.Fatalf("退款单应为已完成，得到 %d", s)
	}
	if got := f.records("refund", r3); got != "1:approve:center:true" {
		t.Fatalf("审批记录 %q", got)
	}
	mustCode(t, "已处理的单据再通过", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r3), nil), code.ApprovalNotPending)

	// 提现：审批中心驳回必须填原因
	mustCode(t, "驳回不填原因", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/reject", w3), map[string]any{}), code.ApprovalReasonRequired)
	mustOK(t, "审批中心驳回提现", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/reject", w3), map[string]any{"comment": "收款账号有误"}))
	if s := f.status("withdrawals", w3); s != 2 {
		t.Fatalf("提现单应为已驳回(2)，得到 %d", s)
	}
	if fr := f.frozen(); !eqAmt(fr, "0") {
		t.Fatalf("驳回后冻结应归零，得到 %s", fr)
	}
	if note := f.scalar(`SELECT COALESCE(review_note, '') FROM withdrawals WHERE id = $1`, w3); note != "收款账号有误" {
		t.Fatalf("驳回原因应写进提现单，得到 %q", note)
	}

	// 线下入款驳回：必须填原因；驳回 = 关闭待支付单，余额不动
	o3 := f.offline("45")
	mustCode(t, "线下入款驳回不填原因", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/reject", o3), map[string]any{}), code.ApprovalReasonRequired)
	before := f.balance()
	rj := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/reject", o3), map[string]any{"comment": "没收到这笔转账"})
	mustOK(t, "线下入款驳回", rj)
	if rj.Data["finished"] != true || rj.Data["status"] != "rejected" {
		t.Fatalf("驳回后单据应为已驳回: %v", rj.Data)
	}
	// 列表里也是「已驳回」（超时 / 订单取消关掉的支付单才算「已关闭」）
	if d := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d", o3), nil); d.Data["status"] != "rejected" || d.Data["raw_status"].(float64) != 3 {
		t.Fatalf("详情里驳回的线下入款应为 rejected、原状态 3: %v %v", d.Data["status"], d.Data["raw_status"])
	}
	if s := f.status("payments", o3); s != 3 {
		t.Fatalf("驳回后支付单应为已关闭(3)，得到 %d", s)
	}
	if b := f.balance(); b != before {
		t.Fatalf("驳回不动钱：%s → %s", before, b)
	}
	if rm := f.scalar(`SELECT COALESCE(remark, '') FROM payments WHERE id = $1`, o3); rm != "[线下入款驳回：没收到这笔转账]" || strings.Contains(rm, "操作人") {
		t.Fatalf("备注里只写驳回原因、不带操作人（客户端会原样看到 remark），得到 %q", rm)
	}
	if got := f.records("offline_payment", o3); got != "1:reject:center:true" {
		t.Fatalf("审批记录 %q", got)
	}
	// 客户在自己的支付记录里看到干净的驳回原因（不带操作人、不带内部备注）
	cl := f.call(f.customer(), "GET", "/api/v1/payments?page=1&limit=50", nil)
	mustOK(t, "客户支付记录", cl)
	seen := false
	for _, it := range cl.Data["list"].([]any) {
		m := it.(map[string]any)
		if m["id"].(float64) == float64(o3) {
			seen = true
			if m["reject_reason"] != "没收到这笔转账" {
				t.Fatalf("客户看到的驳回原因应只是原因本身，得到 %q", m["reject_reason"])
			}
		} else if m["reject_reason"] != "" {
			t.Fatalf("没被驳回的支付单 reject_reason 应为空: %v", m)
		}
	}
	if !seen {
		t.Fatal("客户支付记录里没有这张被驳回的支付单")
	}
	// 关掉以后原「确认收款」接口也确认不了（与超时关闭的支付单一样）
	if r := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", o3), nil); r.Success {
		t.Fatal("已关闭的线下支付单不能再确认收款")
	}
	mustCode(t, "关闭后再驳回", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/reject", o3), map[string]any{"comment": "x"}), code.ApprovalNotPending)
	before = f.balance()
	mustOK(t, "审批中心确认到账", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/approve", o2), map[string]any{"trade_no": "BANK-FLOW-2"}))
	if s := f.status("payments", o2); s != 1 {
		t.Fatalf("支付单应为已支付，得到 %d", s)
	}
	if b := f.balance(); num(t, b)-num(t, before) != 60 {
		t.Fatalf("确认到账应入账 60：%s → %s", before, b)
	}
	if tn := f.scalar(`SELECT COALESCE(gateway_transaction_id, '') FROM payments WHERE id = $1`, o2); tn != "BANK-FLOW-2" {
		t.Fatalf("流水号应写进支付单，得到 %q", tn)
	}

	// 详情：单据原始字段 + 流程 + 记录
	d := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/approvals/refund/%d", r3), nil)
	mustOK(t, "详情", d)
	if biz, _ := d.Data["biz"].(map[string]any); biz == nil || biz["payment_method"] != "balance" {
		t.Fatalf("详情里应有退款单与原支付单信息: %v", d.Data["biz"])
	}
	if recs, _ := d.Data["records"].([]any); len(recs) != 1 {
		t.Fatalf("详情里应有 1 条审批记录: %v", d.Data["records"])
	}
	// 审批记录列表
	rl := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/approval-records?tenant_id=%d", f.tenantID), nil)
	mustOK(t, "审批记录", rl)
	if rl.Data["count"].(float64) != 4 {
		t.Fatalf("这个客户应有 4 条审批记录，得到 %v", rl.Data["count"])
	}
	mustCode(t, "未知类型", f.call(a, "POST", "/api/v1/admin/approvals/nope/1/approve", nil), code.ApprovalTypeUnknown)
}

// 出厂配置下「谁能审」与改造前一样：没有原审批权限点的角色，在审批中心也审不了；
// 看不到原列表的类型，在审批中心也看不到。
func TestFactoryPermissionsUnchanged(t *testing.T) {
	f := setup(t)
	center := []string{"admin:approvals:get", "admin:approvals:::get", "admin:approvals:::approve:post", "admin:approvals:::reject:post", "admin:approval-records:get"}
	viewer := f.admin(f.role("只能看退款", append([]string{"admin:refunds:get"}, center...)...))
	nobody := f.admin(f.role("什么都看不到", center...))

	r := f.refund("10")
	w := f.withdrawal("10")
	mustCode(t, "没有退款通过权限的角色在审批中心通过", f.call(viewer, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r), nil), code.ApprovalRoleDenied)
	if s := f.status("refunds", r); s != 0 {
		t.Fatalf("被拒后退款单不能动，得到 %d", s)
	}
	mustCode(t, "看不到提现的角色审提现", f.call(viewer, "GET", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d", w), nil), code.ApprovalRoleDenied)

	l := f.call(viewer, "GET", "/api/v1/admin/approvals", nil)
	mustOK(t, "列表", l)
	types, _ := l.Data["types"].([]any)
	if len(types) != 1 || types[0].(map[string]any)["type"] != "refund" {
		t.Fatalf("只有退款查看权限，页签应只有退款: %v", types)
	}
	l2 := f.call(nobody, "GET", "/api/v1/admin/approvals", nil)
	mustOK(t, "列表", l2)
	if types, _ := l2.Data["types"].([]any); len(types) != 0 {
		t.Fatalf("没有任何原列表权限，应一类都看不到: %v", types)
	}
	// 原接口本身仍按原权限点鉴权：没有提现放款权限的角色调原接口是 403
	if res := f.call(viewer, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/approve", w), nil); res.Success {
		t.Fatal("没有放款权限点的角色调原放款接口应被拒")
	}
}

func num(t *testing.T, s string) float64 {
	t.Helper()
	var v float64
	if _, err := fmt.Sscan(s, &v); err != nil {
		t.Fatalf("金额 %q: %v", s, err)
	}
	return v
}

// 有任一类老查看权限就能进审批中心（列表、详情、审批记录），不用另勾审批中心的权限点；
// 进去后只看得到有老查看权限的那几类。通过 / 驳回仍要审批中心自己的权限点，按钮不会亮着点了 403。
func TestOldViewPermissionEntersCenter(t *testing.T) {
	f := setup(t)
	onlyRefundView := f.admin(f.role("只勾了老退款查看", "admin:refunds:get"))
	refundOld := f.admin(f.role("老退款查看加通过", "admin:refunds:get", "admin:refunds::approve:post"))
	unrelated := f.admin(f.role("无关权限", "admin:products:get"))

	r := f.refund("12")
	w := f.withdrawal("8")
	l := f.call(onlyRefundView, "GET", "/api/v1/admin/approvals?keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "只有老退款查看权限进审批中心列表", l)
	types, _ := l.Data["types"].([]any)
	if len(types) != 1 || types[0].(map[string]any)["type"] != "refund" {
		t.Fatalf("只应看到退款这一类: %v", types)
	}
	items, _ := l.Data["list"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"].(float64) != float64(r) {
		t.Fatalf("列表里只应有这张退款单: %v", items)
	}
	if it := items[0].(map[string]any); it["can_approve"] != false || it["blocked_reason"] != "role" {
		t.Fatalf("没有退款通过权限：不能审、原因 role，得到 %v", it)
	}
	mustOK(t, "详情（退款）", f.call(onlyRefundView, "GET", fmt.Sprintf("/api/v1/admin/approvals/refund/%d", r), nil))
	mustCode(t, "详情（提现，看不到）", f.call(onlyRefundView, "GET", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d", w), nil), code.ApprovalRoleDenied)
	mustOK(t, "审批记录", f.call(onlyRefundView, "GET", "/api/v1/admin/approval-records", nil))
	if res := f.call(onlyRefundView, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r), nil); res.Success {
		t.Fatal("没有审批中心「通过」权限点，不能通过")
	}

	// 有老退款通过权限、没勾审批中心「通过」：也能在审批中心审退款（替代权限点），但只能审退款
	l2 := f.call(refundOld, "GET", "/api/v1/admin/approvals?keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "列表", l2)
	it := l2.Data["list"].([]any)[0].(map[string]any)
	if it["can_approve"] != true || it["can_reject"] != false || (it["blocked_reason"] != nil && it["blocked_reason"] != "") {
		t.Fatalf("有老退款通过权限：能通过、不能驳回（没有老退款驳回权限），得到 %v", it)
	}
	// 没有任何一类的驳回权限：接口鉴权就拦下（403）
	if res := f.call(refundOld, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/reject", r), map[string]any{"comment": "x"}); res.Success {
		t.Fatal("没有任何驳回权限的角色不能在审批中心驳回")
	}
	res := f.call(refundOld, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r), map[string]any{"comment": "同意"})
	mustOK(t, "老退款通过权限在审批中心通过", res)
	if s := f.status("refunds", r); s != 3 {
		t.Fatalf("应已退款，得到 %d", s)
	}
	// 不多给：有退款通过权限，不能顺带审提现（看得到也不行）
	payout := f.admin(f.role("退款通过加提现查看", "admin:refunds:get", "admin:refunds::approve:post", "admin:withdrawals:get"))
	mustCode(t, "老退款通过权限审提现", f.call(payout, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w), nil), code.ApprovalRoleDenied)
	if s := f.status("withdrawals", w); s != 0 {
		t.Fatalf("提现单不能动，得到 %d", s)
	}
	// 线下入款的驳回按「确认收款」权限点
	o := f.offline("9")
	confirmer := f.admin(f.role("只有支付记录和确认收款", "admin:payments:get", "admin:payments::confirm:post"))
	mustOK(t, "确认收款权限在审批中心驳回线下入款", f.call(confirmer, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/reject", o), map[string]any{"comment": "没收到"}))
	if s := f.status("payments", o); s != 3 {
		t.Fatalf("应已关闭，得到 %d", s)
	}

	if res := f.call(unrelated, "GET", "/api/v1/admin/approvals", nil); res.Success {
		t.Fatal("没有任何一类老查看权限的角色进不了审批中心")
	}
	if res := f.call(unrelated, "GET", "/api/v1/admin/approval-records", nil); res.Success {
		t.Fatal("没有任何一类老查看权限的角色看不了审批记录")
	}
}

// 列表摘要是中文：线下入款写用途和渠道，提现写去向和户名，退款写原因。
func TestSummariesInChinese(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务专员", finAuthorities...))
	r := f.refund("5")
	w := f.withdrawal("5")
	o := f.offline("5")
	l := f.call(a, "GET", "/api/v1/admin/approvals?keyword=审批测试客户"+f.sfx, nil)
	mustOK(t, "列表", l)
	want := map[string]string{
		fmt.Sprintf("refund:%d", r):          "退款原因：测试退款",
		fmt.Sprintf("withdrawal:%d", w):      "提现到银行卡 · 张三",
		fmt.Sprintf("offline_payment:%d", o): "线下充值 · 对公转账",
	}
	for _, it := range l.Data["list"].([]any) {
		m := it.(map[string]any)
		k := fmt.Sprintf("%s:%.0f", m["type"], m["id"].(float64))
		if w, ok := want[k]; ok {
			if m["summary"] != w {
				t.Errorf("%s 摘要应为 %q，得到 %q", k, w, m["summary"])
			}
			delete(want, k)
		}
	}
	if len(want) != 0 {
		t.Fatalf("列表里少了: %v", want)
	}
}

// 复查问题 1（出厂 1 步）：原「确认收款」确认网关渠道的待支付单，行为照旧，但也要留审批记录。
func TestFactoryConfirmGatewayPaymentRecorded(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务", finAuthorities...))
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, created_at, updated_at)
		VALUES ($1, $2, 'recharge', 80, 'alipay', 'asset_account', $3, 0, NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("APVG%s%d", f.sfx, f.next()), f.tenantID, f.cashID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	f.docs["offline_payment"] = append(f.docs["offline_payment"], id)
	before := f.balance()
	mustOK(t, "出厂 1 步：原接口确认支付宝待支付单", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", id), map[string]any{"trade_no": "ALI-1"}))
	if s, b := f.status("payments", id), f.balance(); s != 1 || num(t, b)-num(t, before) != 80 {
		t.Fatalf("应照旧入账，得到 状态 %d 余额 %s→%s", s, before, b)
	}
	if rec := f.records("offline_payment", id); rec != "1:approve:legacy:true" {
		t.Fatalf("网关渠道的人工确认也要留审批记录，得到 %q", rec)
	}
}

// 复查建议 3：审批中心通过时填的「这一步的意见」只进审批记录，不写进客户能看到的备注
// （退款 remark、提现 review_note、支付单 remark）；驳回原因照旧写进原单据（那是要给客户看的）。
func TestApproveCommentStaysInternal(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务", finAuthorities...))
	const note = "内部：主管复核，流水号对上了"
	comment := func(typ string, id int64) string {
		return f.scalar(`SELECT COALESCE(string_agg(comment, ','), '') FROM approval_records WHERE biz_type = $1 AND biz_id = $2`, typ, id)
	}
	r := f.refund("5")
	mustOK(t, "退款通过", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", r), map[string]any{"comment": note}))
	if rm := f.scalar(`SELECT COALESCE(remark, '') FROM refunds WHERE id = $1`, r); rm != "original" || comment("refund", r) != note {
		t.Fatalf("退款备注应仍是申请时的退款方式、意见只在审批记录里，得到 remark=%q 记录=%q", rm, comment("refund", r))
	}
	w := f.withdrawal("5")
	mustOK(t, "提现放款", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w), map[string]any{"comment": note, "payout_ref": "B-1"}))
	if rn := f.scalar(`SELECT COALESCE(review_note, '') FROM withdrawals WHERE id = $1`, w); rn != "" || comment("withdrawal", w) != note {
		t.Fatalf("提现审核说明不该写进意见，得到 %q", rn)
	}
	o := f.offline("5")
	mustOK(t, "确认到账", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/approve", o), map[string]any{"comment": note}))
	if rm := f.scalar(`SELECT COALESCE(remark, '') FROM payments WHERE id = $1`, o); rm != "" || comment("offline_payment", o) != note {
		t.Fatalf("支付单备注不该写进意见和操作人，得到 %q", rm)
	}
	// 驳回原因照旧写进原单据
	w2 := f.withdrawal("5")
	mustOK(t, "提现驳回", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/reject", w2), map[string]any{"comment": "账号不对"}))
	if rn := f.scalar(`SELECT COALESCE(review_note, '') FROM withdrawals WHERE id = $1`, w2); rn != "账号不对" {
		t.Fatalf("驳回原因应写进提现单，得到 %q", rn)
	}
}
