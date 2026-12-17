package approval_service_test

// 安全检查第 2 条：升级时第一次补进审批中心的权限点，会按老权限点自动授给老角色。以前「通过 / 驳回」两项也这样授：
// 只要角色有任一类老的通过 / 驳回权限点，就被勾上审批中心的通过 / 驳回；centerGate 看到它就对所有类放行，
// 步骤里配了角色时 roleAllowed 只核对角色。于是只有开票审批权限的老角色，被配进退款或确认收款的步骤后，
// 就能执行退款、确认收款。现在自动授权只给查看类三项；老角色照旧靠路由层的替代权限点进审批中心，每一类仍按原权限点把关。

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/admin_role_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
)

func TestUpgradeGrantKeepsPerKindGate(t *testing.T) {
	f := setup(t)
	center := []string{"admin:approvals:get", "admin:approvals:::get", "admin:approval-records:get",
		"admin:approvals:::approve:post", "admin:approvals:::reject:post"}
	// 升级前的老角色：只有开票申请的查看、开票、驳回
	fp := f.role("老开票审批", "admin:fapiao-requests:get", "admin:fapiao-requests::issue:post", "admin:fapiao-requests::reject:post")

	// 模拟升级：审批中心的权限点第一次补进库，按老权限点自动授权
	f.exec(`UPDATE menus SET deleted = true WHERE authority = ANY($1) AND deleted = false`, center)
	admin_role_service.EnsureAuthorityPoints(f.ctx, globals.DB.Pool)
	middleware.InvalidateCachedAuthorities(fp)
	has := func(auth string) bool {
		return f.int(`SELECT COUNT(*) FROM roles r, jsonb_array_elements(r.menu) e WHERE r.id = $1 AND e->>'authority' = $2`, fp, auth) > 0
	}
	for _, a := range center[:3] {
		if !has(a) {
			t.Fatalf("查看类 %s 应自动授给老开票角色", a)
		}
	}
	for _, a := range center[3:] {
		if has(a) {
			t.Fatalf("%s 不应自动授给老角色（会让「按类把关」失效）", a)
		}
	}

	a := f.admin(fp)
	only := fmt.Sprintf(`[{"name":"审核","role_ids":[%d]}]`, fp)

	// 被配进退款的步骤：不能审退款，钱不动
	f.setFlow("refund", only, true)
	bal := f.balance()
	rf := f.refund("25")
	mustCode(t, "老开票角色审退款", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", rf), nil), code.ApprovalRoleDenied)
	if s := f.status("refunds", rf); s != 0 {
		t.Fatalf("老开票角色不能执行退款，退款单状态 %d", s)
	}
	mustCode(t, "老开票角色驳回退款", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/reject", rf), map[string]any{"comment": "x"}), code.ApprovalRoleDenied)

	// 确认收款同理
	f.setFlow("offline_payment", only, true)
	o := f.offline("30")
	mustCode(t, "老开票角色确认收款", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/approve", o), nil), code.ApprovalRoleDenied)
	if s := f.status("payments", o); s != 0 {
		t.Fatalf("老开票角色不能确认收款，支付单状态 %d", s)
	}
	if b := f.balance(); !eqAmt(b, money.Sub(bal, "25")) {
		t.Fatalf("余额不该因为这些被拒的审批变化：%s → %s", bal, b)
	}

	// 开票照旧能在审批中心审：路由层靠替代权限点（老的开票权限）进来，本类按原权限点把关
	f.setFlow("fapiao", only, true)
	fq := f.fapiao("10")
	mustOK(t, "老开票角色在审批中心开票", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/fapiao/%d/approve", fq),
		map[string]any{"file_url": "https://files.example.com/fp.pdf"}))
	if s := f.status("fapiao_requests", fq); s != 2 {
		t.Fatalf("开票应已完成，申请状态 %d", s)
	}
}
