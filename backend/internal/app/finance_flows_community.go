package app

import hertzapp "github.com/cloudwego/hertz/pkg/app"

// registerApprovalFlowRoutes 社区版没有审批流程配置（商业版见 finance_flows_pro.go）。
func registerApprovalFlowRoutes(func(method, path string, on bool, h hertzapp.HandlerFunc), bool) {}
