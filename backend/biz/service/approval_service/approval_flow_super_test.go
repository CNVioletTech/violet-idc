package approval_service_test

// 安全检查第 8 条（主人 2026-12-03 定）：审批流程只有超级管理员能改。有「审批流程-修改」权限点的非超管也不行——
// 否则能把自己的角色配进每一步、再打开连审，多步审核形同虚设。查看照旧按「审批流程-查看」权限点；
// 列表接口的 can_edit 告诉配置页要不要出保存按钮。商业版（多步配置只在商业版）。

import (
	"fmt"
	"testing"

	"Printf/backend_template/pkg/code"
)

func TestOnlySuperAdminEditsFlows(t *testing.T) {
	f := setup(t)
	cfgRole := f.role("流程配置", "admin:approval-flows:get", "admin:approval-flows::put")
	a := f.admin(cfgRole)
	sa := f.superAdmin()

	body := map[string]any{"steps": []any{map[string]any{"role_ids": []int64{cfgRole}}, map[string]any{"role_ids": []int64{cfgRole}}},
		"allow_same_approver": true}
	mustCode(t, "非超管改流程", f.call(a, "PUT", "/api/v1/admin/approval-flows/refund", body), code.ApprovalFlowSuperOnly)
	if n := f.int(`SELECT COUNT(*) FROM approval_flows WHERE biz_type = 'refund'`); n != 0 {
		t.Fatalf("非超管改流程被拒后不能落配置，得到 %d 行", n)
	}

	l := f.call(a, "GET", "/api/v1/admin/approval-flows", nil)
	mustOK(t, "有查看权限点的人看流程", l)
	if l.Data["can_edit"] != false {
		t.Fatalf("非超管 can_edit 应为 false，得到 %v", l.Data["can_edit"])
	}

	l = f.call(sa, "GET", "/api/v1/admin/approval-flows", nil)
	mustOK(t, "超管看流程", l)
	if l.Data["can_edit"] != true {
		t.Fatalf("超管 can_edit 应为 true，得到 %v", l.Data["can_edit"])
	}
	res := f.call(sa, "PUT", "/api/v1/admin/approval-flows/refund", map[string]any{"steps": []any{
		map[string]any{"name": "初审", "role_ids": []int64{cfgRole}}, map[string]any{"name": "复核"}}, "allow_same_approver": false})
	mustOK(t, "超管改流程", res)
	if got := f.scalar(`SELECT jsonb_array_length(steps) || ':' || allow_same_approver || ':' || updated_by FROM approval_flows WHERE biz_type = 'refund'`); got != fmt.Sprintf("2:false:%d", sa.id) {
		t.Fatalf("超管改的流程应落库并记下改的人，得到 %q", got)
	}
}
