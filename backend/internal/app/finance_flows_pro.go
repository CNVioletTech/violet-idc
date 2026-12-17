package app

import (
	financehandler "Printf/backend_template/biz/handler/finance"

	hertzapp "github.com/cloudwego/hertz/pkg/app"
)

// registerApprovalFlowRoutes 审批流程配置的两个接口（商业版）。社区版构建里是空函数（finance_flows_community.go）。
func registerApprovalFlowRoutes(add func(method, path string, on bool, h hertzapp.HandlerFunc), on bool) {
	add("GET", "/approval-flows", on, financehandler.ListApprovalFlows)
	add("PUT", "/approval-flows/:type", on, financehandler.SaveApprovalFlow)
}
