package admin_role_service

// 审批中心（后台改造批次 C）把退款、提现、线下入款（确认收款）、开票四个审批页并成一个，
// 前端会把原来几页的地址跳到审批中心。新权限点第一次补进库时，**只把查看类三项**授给原来有任一类查看权限的角色，
// 免得升级后财务人员突然看不到审批中心。
//
// 通过 / 驳回两项不自动授（安全检查第 2 条）：centerGate 看到角色有审批中心的「通过 / 驳回」就对所有类型放行，
// 步骤里配了角色时 roleAllowed 只核对角色——自动授的话，只有开票权限的老角色被配进退款或确认收款的步骤后，
// 就能执行退款、确认收款，「按类把关」对升级前的角色失效。不授也不影响老角色审批：路由层把各类原来的通过 /
// 驳回权限点登记成审批中心这两个接口的替代权限点（internal/app/finance_module.go），老角色照旧进得来，
// 进来以后每一类仍按它原来的权限点把关（biz/service/approval_service 的 centerGate）。
//
// 「审批流程配置」「对账」是新能力，不在这里，由管理员在角色管理里按需授权。
func init() {
	view := []string{"admin:refunds:get", "admin:withdrawals:get", "admin:payments:get", "admin:fapiao-requests:get"}
	impliedAnyOf["admin:approvals:get"] = view
	impliedAnyOf["admin:approvals:::get"] = view
	impliedAnyOf["admin:approval-records:get"] = view
}
