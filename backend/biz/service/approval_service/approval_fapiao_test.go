package approval_service_test

// 开票（跟着电子发票，只在商业版）：出厂 1 步原接口照旧；两步时第一步通过不开票，
// 最后一步缺开票信息时原逻辑报错、进度不前进，补齐后才开票；原驳回接口任何一步都能用。

import (
	"fmt"
	"testing"

	"Printf/backend_template/pkg/code"
)

func TestFapiaoFactoryAndTwoStep(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	a1, a2 := f.admin(r1), f.admin(r2)

	// 出厂：原接口开票、驳回
	fp1 := f.fapiao("88")
	if d := f.call(a1, "GET", fmt.Sprintf("/api/v1/admin/approvals/fapiao/%d", fp1), nil); d.Data["summary"] != "电子普票 · 账单 INV-T-"+f.sfx {
		t.Fatalf("开票摘要: %v", d.Data["summary"])
	}
	mustOK(t, "原接口开票", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/fapiao-requests/%d/issue", fp1), map[string]any{"file_url": "https://example.com/fp1.pdf"}))
	if s := f.status("fapiao_requests", fp1); s != 2 {
		t.Fatalf("应为已开票(2)，得到 %d", s)
	}
	fp2 := f.fapiao("66")
	mustOK(t, "原接口驳回", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/fapiao-requests/%d/reject", fp2), map[string]any{"reason": "抬头有误"}))
	if s := f.status("fapiao_requests", fp2); s != 3 {
		t.Fatalf("应为已驳回(3)，得到 %d", s)
	}
	if got := f.records("fapiao", fp1) + "|" + f.records("fapiao", fp2); got != "1:approve:legacy:true|1:reject:legacy:true" {
		t.Fatalf("审批记录 %q", got)
	}

	// 两步
	f.setFlow("fapiao", twoSteps(r1, r2), false)
	fp3 := f.fapiao("120")
	path := fmt.Sprintf("/api/v1/admin/approvals/fapiao/%d", fp3)
	mustCode(t, "原接口开票（还差一步）", f.call(a2, "POST", fmt.Sprintf("/api/v1/admin/fapiao-requests/%d/issue", fp3), map[string]any{"file_url": "https://example.com/x.pdf"}), code.ApprovalPriorSteps)
	mustOK(t, "第一步通过", f.call(a1, "POST", path+"/approve", map[string]any{"comment": "金额核对无误"}))
	if s := f.status("fapiao_requests", fp3); s != 1 {
		t.Fatalf("第一步通过后不能开票，得到 %d", s)
	}
	// 最后一步缺文件地址：原逻辑报错，进度不前进、不写记录
	mustCode(t, "最后一步缺开票信息", f.call(a2, "POST", path+"/approve", nil), code.FapiaoIssueInfoRequired)
	if got := f.records("fapiao", fp3); got != "1:approve:center:false" {
		t.Fatalf("失败不该写记录: %q", got)
	}
	mustOK(t, "第二步开票", f.call(a2, "POST", path+"/approve", map[string]any{"file_url": "https://example.com/fp3.pdf", "comment": "已开"}))
	if s := f.status("fapiao_requests", fp3); s != 2 {
		t.Fatalf("应为已开票，得到 %d", s)
	}
	if rm := f.scalar(`SELECT COALESCE(remark, '') FROM fapiao_requests WHERE id = $1`, fp3); rm != "" {
		t.Fatalf("审批意见不该写进开票申请备注（客户能看到），得到 %q", rm)
	}
	if u := f.scalar(`SELECT file_url FROM fapiao_requests WHERE id = $1`, fp3); u != "https://example.com/fp3.pdf" {
		t.Fatalf("文件地址应写进开票申请，得到 %q", u)
	}

	// 原驳回接口在第一步驳回即结束
	fp4 := f.fapiao("50")
	mustOK(t, "原接口驳回第一步", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/fapiao-requests/%d/reject", fp4), map[string]any{"reason": "重复申请"}))
	if s := f.status("fapiao_requests", fp4); s != 3 {
		t.Fatalf("应为已驳回，得到 %d", s)
	}
}

// 最后一步原逻辑执行失败：整体回滚——不留进度、不留记录，认领也撤销（下一次能马上再审）。
func TestFinalFailureLeavesNothing(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务", finAuthorities...))
	fp := f.fapiao("30")
	path := fmt.Sprintf("/api/v1/admin/approvals/fapiao/%d/approve", fp)
	mustCode(t, "电子票不填文件地址", f.call(a, "POST", path, nil), code.FapiaoIssueInfoRequired)
	if n := f.int(`SELECT COUNT(*) FROM approval_progress WHERE biz_type = 'fapiao' AND biz_id = $1`, fp); n != 0 {
		t.Fatalf("第一次审批就失败：进度行应整行撤掉，得到 %d 行", n)
	}
	if rec := f.records("fapiao", fp); rec != "" {
		t.Fatalf("失败不留记录，得到 %q", rec)
	}
	mustOK(t, "马上再审", f.call(a, "POST", path, map[string]any{"file_url": "https://example.com/x.pdf"}))
	if s := f.status("fapiao_requests", fp); s != 2 {
		t.Fatalf("应已开票，得到 %d", s)
	}
}
