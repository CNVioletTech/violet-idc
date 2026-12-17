package edition

// 财务这一批（审批中心 / 对账）的功能键登记表。写法与交付模块的表（delivery.go）一样，
// 登记了的全部都有。路由注册（internal/app/finance_module.go）、权限点种子
// （tools/seed/seedmenu/zz_finance.go）、审批中心能审哪几类共用这一份键名。
const (
	FinanceApprovalRefund     = "finance.approval.refund"          // 审批中心：退款
	FinanceApprovalWithdrawal = "finance.approval.withdrawal"      // 审批中心：提现
	FinanceApprovalOffline    = "finance.approval.offline_payment" // 审批中心：线下入款（对公转账 / USDT 待确认收款）
	FinanceApprovalFapiao     = "finance.approval.fapiao"          // 审批中心：开票申请
	FinanceApprovalMultiStep  = "finance.approval.multistep"       // 每类 1 到 3 步、每步指定角色、能否连审
	FinanceReconcile          = "finance.reconcile"                // 对账：发起、历史、差异明细
)

var financeCaps = map[string]bool{
	FinanceApprovalRefund:     true,
	FinanceApprovalWithdrawal: true,
	FinanceApprovalOffline:    true,
	FinanceApprovalFapiao:     true,
	FinanceApprovalMultiStep:  true,
	FinanceReconcile:          true,
}

// FinanceHas 这项功能有没有登记。登记了的全部都有；没登记的键一律 false（写错键名不会悄悄放行）。
func FinanceHas(capability string) bool { return financeCaps[capability] }

// FinanceCapabilities 全部功能键 → true（回给前端、报告与对接说明用）。
func FinanceCapabilities() map[string]bool {
	out := make(map[string]bool, len(financeCaps))
	for k := range financeCaps {
		out[k] = true
	}
	return out
}
