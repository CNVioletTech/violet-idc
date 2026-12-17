package approval_service_test

// 复查第二轮（前端复查「必须先修」第 1 条的根治）：通过 / 驳回带上调用方以为的步骤（step、total_steps），
// 和单据现在的步骤对不上就拒绝（73015），回现在的真实步骤，钱和进度都不动。
//
// 复现的场景：退款配成两步。超级管理员打开对话框时看到「第 1 / 2 步，通过后钱不动」；
// 这期间专员审过了第 1 步。超管点确认——以前后端直接把第 2 步（最后一步）审掉、当场退款。
// 不带这两个参数时行为和以前一样（老前端、原接口）。

import (
	"fmt"
	"testing"

	"Printf/backend_template/pkg/code"
)

func TestExpectedStepRejectsStaleAction(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	a1 := f.admin(r1)
	boss := f.superAdmin() // 超级管理员不受步骤角色限制，两步都能审
	f.setFlow("refund", twoSteps(r1, r2), true)

	rf := f.refund("30")
	path := fmt.Sprintf("/api/v1/admin/approvals/refund/%d", rf)
	mustOK(t, "专员通过第 1 步", f.call(a1, "POST", path+"/approve", map[string]any{"comment": "初审", "step": 1, "total_steps": 2}))
	bal := f.balance()

	// 超管按打开对话框时看到的「第 1 步」提交：拒绝，回现在的真实步骤
	r := f.call(boss, "POST", path+"/approve", map[string]any{"comment": "我以为是初审", "step": 1, "total_steps": 2})
	mustCode(t, "按旧步骤通过", r, code.ApprovalStepChanged)
	if r.Data["current_step"] != float64(2) || r.Data["total_steps"] != float64(2) || r.Data["final_step"] != true ||
		r.Data["current_step_name"] != "财务主管复核" || r.Data["status"] != "pending" {
		t.Fatalf("73015 应带现在的真实步骤，得到 %v", r.Data)
	}
	if s := f.status("refunds", rf); s != 0 {
		t.Fatalf("步骤对不上时退款单不能动，得到状态 %d", s)
	}
	if b := f.balance(); !eqAmt(b, bal) {
		t.Fatalf("步骤对不上时不能退钱：余额 %s → %s", bal, b)
	}
	if got := f.records("refund", rf); got != "1:approve:center:false" {
		t.Fatalf("步骤对不上时不能写记录，得到 %q", got)
	}
	if n := f.int(`SELECT current_step FROM approval_progress WHERE biz_type = 'refund' AND biz_id = $1`, rf); n != 2 {
		t.Fatalf("进度应仍停在第 2 步，得到 %d", n)
	}

	// 驳回同样要对得上
	mustCode(t, "按旧步骤驳回", f.call(boss, "POST", path+"/reject", map[string]any{"comment": "不对", "step": 1, "total_steps": 2}), code.ApprovalStepChanged)
	if s := f.status("refunds", rf); s != 0 {
		t.Fatalf("步骤对不上时不能驳回，得到状态 %d", s)
	}

	// 刷新后按真实步骤提交：通过、退款
	res := f.call(boss, "POST", path+"/approve", map[string]any{"comment": "复核", "step": 2, "total_steps": 2})
	mustOK(t, "按真实步骤通过", res)
	if res.Data["finished"] != true || f.status("refunds", rf) != 3 {
		t.Fatalf("按真实步骤通过应执行退款: %v，状态 %d", res.Data, f.status("refunds", rf))
	}
	if got := f.records("refund", rf); got != "1:approve:center:false,2:approve:center:true" {
		t.Fatalf("审批记录 %q", got)
	}

	// 单据已经处理完：带不带步骤都是 73003（状态不对不需要另带）
	mustCode(t, "已处理的单据", f.call(boss, "POST", path+"/approve", map[string]any{"step": 2, "total_steps": 2}), code.ApprovalNotPending)

	// 不带 step / total_steps：和以前一样（兼容老前端和原接口）
	rf2 := f.refund("20")
	p2 := fmt.Sprintf("/api/v1/admin/approvals/refund/%d", rf2)
	mustOK(t, "不带步骤：第 1 步", f.call(a1, "POST", p2+"/approve", map[string]any{"comment": "初审"}))
	mustOK(t, "不带步骤：第 2 步", f.call(boss, "POST", p2+"/approve", map[string]any{"comment": "复核"}))
	if s := f.status("refunds", rf2); s != 3 {
		t.Fatalf("不带步骤时行为应和以前一样（退款完成），得到状态 %d", s)
	}
}

// 还没开始审的单据：列表按当时的配置显示「第 1 / 2 步」，这期间管理员把流程改成 1 步——
// 步骤号一样都是 1，但现在第 1 步就是最后一步。带上 total_steps 才能发现。
func TestExpectedTotalCatchesFlowChange(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	boss := f.superAdmin()
	f.setFlow("refund", twoSteps(r1, r2), false)
	rf := f.refund("10")
	path := fmt.Sprintf("/api/v1/admin/approvals/refund/%d", rf)

	d := f.call(boss, "GET", path, nil)
	mustOK(t, "详情", d)
	if d.Data["current_step"] != float64(1) || d.Data["total_steps"] != float64(2) {
		t.Fatalf("改配置前应是第 1 / 2 步: %v", d.Data)
	}
	f.setFlow("refund", `[{"name":"审核","role_ids":[]}]`, true)

	r := f.call(boss, "POST", path+"/approve", map[string]any{"step": 1, "total_steps": 2})
	mustCode(t, "流程改成 1 步后按旧的总步数提交", r, code.ApprovalStepChanged)
	if r.Data["current_step"] != float64(1) || r.Data["total_steps"] != float64(1) || r.Data["final_step"] != true {
		t.Fatalf("73015 应带现在的真实步骤，得到 %v", r.Data)
	}
	if s := f.status("refunds", rf); s != 0 {
		t.Fatalf("总步数对不上时退款单不能动，得到状态 %d", s)
	}
	if n := f.int(`SELECT COUNT(*) FROM approval_progress WHERE biz_type = 'refund' AND biz_id = $1`, rf); n != 0 {
		t.Fatalf("还没开始审的单据被拒后不能留下进度行，得到 %d 行", n)
	}
	mustOK(t, "按新配置提交", f.call(boss, "POST", path+"/approve", map[string]any{"step": 1, "total_steps": 1}))
	if s := f.status("refunds", rf); s != 3 {
		t.Fatalf("按新配置通过应退款，得到状态 %d", s)
	}
}
