package seedmenu

import "Printf/backend_template/pkg/edition"

// finance 财务这一批的接口权限点（internal/app/finance_module.go）：审批中心、多步审核配置、对账。
//
// 文件名带 zz_ 前缀：init 按文件名顺序执行，排在最后追加，新库与老库已有权限点的
// sort_number 不变（见 AdminMenus 的说明）。每条带上归属的功能，与路由注册用同一张
// 版本归属表（edition.FinanceHas），某项功能改成只给商业版时两边一起变。
//
// 审批中心的列表 / 详情 / 记录按原列表页的权限点逐类过滤（能看退款的才看得到退款），
// 通过 / 驳回在步骤没配角色时按原「通过 / 驳回」接口的权限点判断——现有角色能审的不多不少；
// 「流程配置」「发起对账」单独授权。
var finance = []struct {
	Menu
	capability string
}{
	{Menu{Title: "审批中心-列表", Path: "/api/v1/admin/approvals", Authority: "admin:approvals:get"}, edition.FinanceApprovalRefund},
	{Menu{Title: "审批中心-详情", Path: "/api/v1/admin/approvals/:type/:id", Authority: "admin:approvals:::get"}, edition.FinanceApprovalRefund},
	{Menu{Title: "审批中心-通过", Path: "/api/v1/admin/approvals/:type/:id/approve", Authority: "admin:approvals:::approve:post"}, edition.FinanceApprovalRefund},
	{Menu{Title: "审批中心-驳回", Path: "/api/v1/admin/approvals/:type/:id/reject", Authority: "admin:approvals:::reject:post"}, edition.FinanceApprovalRefund},
	{Menu{Title: "审批中心-审批记录", Path: "/api/v1/admin/approval-records", Authority: "admin:approval-records:get"}, edition.FinanceApprovalRefund},
	{Menu{Title: "审批流程-查看", Path: "/api/v1/admin/approval-flows", Authority: "admin:approval-flows:get"}, edition.FinanceApprovalMultiStep},
	{Menu{Title: "审批流程-修改", Path: "/api/v1/admin/approval-flows/:type", Authority: "admin:approval-flows::put"}, edition.FinanceApprovalMultiStep},
	{Menu{Title: "对账-发起", Path: "/api/v1/admin/reconcile/runs", Authority: "admin:reconcile:runs:post"}, edition.FinanceReconcile},
	{Menu{Title: "对账-历史记录", Path: "/api/v1/admin/reconcile/runs", Authority: "admin:reconcile:runs:get"}, edition.FinanceReconcile},
	{Menu{Title: "对账-详情", Path: "/api/v1/admin/reconcile/runs/:id", Authority: "admin:reconcile:runs::get"}, edition.FinanceReconcile},
	{Menu{Title: "对账-差异明细", Path: "/api/v1/admin/reconcile/runs/:id/diffs", Authority: "admin:reconcile:runs::diffs:get"}, edition.FinanceReconcile},
}

func init() {
	for _, f := range finance {
		if edition.FinanceHas(f.capability) {
			optionalMenus = append(optionalMenus, f.Menu)
		}
	}
}
