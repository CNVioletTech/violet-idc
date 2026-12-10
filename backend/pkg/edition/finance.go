package edition

// 财务这一批（审批中心 / 对账）各项功能的版本归属——**只在这一张表里改**。
//
// 写法与交付模块的表（delivery.go）一样：值为空串 = 两个版本都有；填一个功能键 = 只有编进了该功能的构建才有。
// 路由注册（internal/app/finance_module.go）、权限点种子（tools/seed/seedmenu/zz_finance.go）、
// 审批中心能审哪几类、多步配置生不生效都只问 FinanceHas，不各自判断版本。
//
// 四类审批各自跟随它原来所在的版本：退款、提现、线下入款两版都有，开票跟着电子发票（商业版）。
// 多步审核配置只给商业版：社区版审批中心固定 1 步、不限角色（与改造前一致）。对账两版都有。
const (
	FinanceApprovalRefund     = "finance.approval.refund"          // 审批中心：退款
	FinanceApprovalWithdrawal = "finance.approval.withdrawal"      // 审批中心：提现
	FinanceApprovalOffline    = "finance.approval.offline_payment" // 审批中心：线下入款（对公转账 / USDT 待确认收款）
	FinanceApprovalFapiao     = "finance.approval.fapiao"          // 审批中心：开票申请
	FinanceApprovalMultiStep  = "finance.approval.multistep"       // 每类 1 到 3 步、每步指定角色、能否连审
	FinanceReconcile          = "finance.reconcile"                // 对账：发起、历史、差异明细
)

var financeFeature = map[string]string{
	FinanceApprovalRefund:     "",
	FinanceApprovalWithdrawal: "",
	FinanceApprovalOffline:    "",
	FinanceApprovalFapiao:     FeatureFapiao,
	FinanceApprovalMultiStep:  FeatureApprovalFlow,
	FinanceReconcile:          "",
}

// FinanceHas 财务这一批的某项功能在本构建里有没有。未登记的键一律 false（写错键名不会悄悄放行）。
func FinanceHas(capability string) bool {
	f, ok := financeFeature[capability]
	if !ok {
		return false
	}
	return f == "" || Has(f)
}

// FinanceCapabilities 全部财务功能 → 本构建有没有（报告与前端对接说明用）。
func FinanceCapabilities() map[string]bool {
	out := make(map[string]bool, len(financeFeature))
	for k := range financeFeature {
		out[k] = FinanceHas(k)
	}
	return out
}
