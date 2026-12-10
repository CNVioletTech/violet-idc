package app

// 财务这一批（后台改造批次 C）：审批中心（退款、提现、线下入款、开票并到一组接口，每类 1 到 3 步、每步指定角色）
// 和对账（把 docs/finance_reconcile.sql 的 5 项检查做成接口，只读）。社区版也有，不剔除。
//
// 开关 APP_MODULE_FINANCE_ENABLED（默认开）。每个接口归哪个版本统一由 edition.FinanceHas 决定
// （pkg/edition/finance.go），这里按它决定注册与否，权限点种子（tools/seed/seedmenu/zz_finance.go）
// 用同一张表，两边对得上。
//
// 原有的各类审批接口（退款 / 提现 / 确认收款 / 开票）保留，在它们各自的路由上挂了
// approval_service.LegacyGuard（见 biz/router/payment、biz/router/fapiao 的 middleware.go 与 common_routes.go）。

import (
	financehandler "Printf/backend_template/biz/handler/finance"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/approval_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/postgres/migrate"

	hertzapp "github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
)

func financeEnabled(cfg *config.Config) bool { return cfg == nil || cfg.Module.Finance.Enabled }

// FinanceMigrationEntities 财务这一批的表（模块关着也建，见 optionalMigrationEntities）。
func FinanceMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.ApprovalFlow{},
		&entity.ApprovalProgress{},
		&entity.ApprovalRecord{},
		&entity.ReconcileRun{},
		&entity.ReconcileDiff{},
	}
}

func init() {
	// 有任一类老查看权限（退款 / 提现 / 支付记录 / 开票）就能进审批中心的列表、详情、审批记录；
	// 进去后每一类能看什么仍按原列表权限点过滤。
	for _, auth := range []string{"admin:approvals:get", "admin:approvals:::get", "admin:approval-records:get"} {
		middleware.RegisterAuthorityAnyOf(auth, approval_service.ViewAuthorities()...)
	}
	// 有任一类原来的通过 / 驳回权限点就能调审批中心的通过 / 驳回接口；进去后 approval_service.centerGate
	// 按类把关，只能审它原本就能审的那一类（线下入款的驳回按「确认收款」权限点），不会多给。
	middleware.RegisterAuthorityAnyOf("admin:approvals:::approve:post", approval_service.ApproveAuthorities()...)
	middleware.RegisterAuthorityAnyOf("admin:approvals:::reject:post", approval_service.RejectAuthorities()...)
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("business.finance", financeEnabled, registerFinance),
		entities: FinanceMigrationEntities(),
		enabled:  financeEnabled,
	})
}

// approvalCenterOn 审批中心本身：四类里任何一类在本构建里有就注册（退款、提现两版都有，实际恒为真）。
func approvalCenterOn() bool {
	return edition.FinanceHas(edition.FinanceApprovalRefund) || edition.FinanceHas(edition.FinanceApprovalWithdrawal) ||
		edition.FinanceHas(edition.FinanceApprovalOffline) || edition.FinanceHas(edition.FinanceApprovalFapiao)
}

func registerFinance(r *server.Hertz) {
	admin := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	add := func(method, path string, on bool, h hertzapp.HandlerFunc) {
		if on {
			admin.Handle(method, path, h)
		}
	}
	center := approvalCenterOn()
	multi := edition.FinanceHas(edition.FinanceApprovalMultiStep)
	rec := edition.FinanceHas(edition.FinanceReconcile)

	// ---- 审批中心（能看到哪几类按原列表页的权限点逐类过滤，见 approval_service.visibleKinds）----
	add("GET", "/approvals", center, financehandler.ListApprovals)
	add("GET", "/approvals/:type/:id", center, financehandler.GetApproval)
	add("POST", "/approvals/:type/:id/approve", center, financehandler.ApproveApproval)
	add("POST", "/approvals/:type/:id/reject", center, financehandler.RejectApproval)
	add("GET", "/approval-records", center, financehandler.ListApprovalRecords)
	// 多步审核配置（商业版；社区版构建里是空函数，见 finance_flows_pro.go / finance_flows_community.go）
	registerApprovalFlowRoutes(add, multi)

	// ---- 对账（只读）----
	add("POST", "/reconcile/runs", rec, financehandler.StartReconcile)
	add("GET", "/reconcile/runs", rec, financehandler.ListReconcileRuns)
	add("GET", "/reconcile/runs/:id", rec, financehandler.GetReconcileRun)
	add("GET", "/reconcile/runs/:id/diffs", rec, financehandler.ListReconcileDiffs)
}
