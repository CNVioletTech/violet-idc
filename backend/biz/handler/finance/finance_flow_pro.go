package finance

// 审批流程配置的两个接口（商业版）。社区版没有这两个接口，路由也不注册（internal/app/finance_flows_pro.go）。

import (
	"context"

	"Printf/backend_template/biz/service/approval_service"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListApprovalFlows GET /api/v1/admin/approval-flows（商业版）
func ListApprovalFlows(ctx context.Context, c *app.RequestContext) {
	r, f := approval_service.ListFlows(ctx)
	// can_edit：只有超级管理员能改流程，配置页据此隐藏保存按钮
	respond(ctx, c, f, map[string]any{"list": r, "can_edit": approval_service.CanEditFlows(ctx, c)})
}

// SaveApprovalFlow PUT /api/v1/admin/approval-flows/:type（商业版）
func SaveApprovalFlow(ctx context.Context, c *app.RequestContext) {
	var req approval_service.SaveFlowReq
	if !bind(ctx, c, &req) {
		return
	}
	r, f := approval_service.SaveFlow(ctx, c, c.Param("type"), req)
	respond(ctx, c, f, r)
}
