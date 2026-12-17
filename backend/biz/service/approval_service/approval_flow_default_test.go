package approval_service_test

// 安全检查第 6 条：多步时「同一个人能否连审」默认不允许；出厂的单步不受影响；已保存的多步配置不被改掉。商业版。

import (
	"testing"
)

func TestMultiStepDefaultsToNoSameApprover(t *testing.T) {
	f := setup(t)
	sa := f.superAdmin()
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	put := func(typ string, body map[string]any) apiResp {
		return f.call(sa, "PUT", "/api/v1/admin/approval-flows/"+typ, body)
	}
	two := []any{map[string]any{"role_ids": []int64{r1}}, map[string]any{"role_ids": []int64{r2}}}

	// 多步、不传 allow_same_approver：默认不允许连审
	res := put("refund", map[string]any{"steps": two})
	mustOK(t, "两步不传连审", res)
	if res.Data["allow_same_approver"] != false {
		t.Fatalf("多步默认应不允许连审，得到 %v", res.Data["allow_same_approver"])
	}
	// 单步、不传：照旧允许（出厂口径）
	res = put("withdrawal", map[string]any{"steps": []any{map[string]any{}}})
	mustOK(t, "单步不传连审", res)
	if res.Data["allow_same_approver"] != true {
		t.Fatalf("单步默认应和出厂一样允许，得到 %v", res.Data["allow_same_approver"])
	}
	// 明确传了就按传的
	res = put("offline_payment", map[string]any{"steps": two, "allow_same_approver": true})
	mustOK(t, "两步明确允许连审", res)
	if res.Data["allow_same_approver"] != true {
		t.Fatalf("明确传 true 应按传的保存，得到 %v", res.Data["allow_same_approver"])
	}
	// 已保存的多步配置：再保存时不传这一项，不改掉原来存的值
	res = put("offline_payment", map[string]any{"steps": two})
	mustOK(t, "再保存不传连审", res)
	if res.Data["allow_same_approver"] != true {
		t.Fatalf("已保存的多步配置不传连审时应保留原值 true，得到 %v", res.Data["allow_same_approver"])
	}
	// 出厂（没保存过）的类型照旧单步、允许连审
	l := f.call(sa, "GET", "/api/v1/admin/approval-flows", nil)
	mustOK(t, "流程列表", l)
	for _, it := range l.Data["list"].([]any) {
		m := it.(map[string]any)
		if m["type"] == "fapiao" && (m["is_default"] != true || m["allow_same_approver"] != true) {
			t.Fatalf("出厂单步配置不受影响: %v", m)
		}
	}
}
