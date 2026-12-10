// Package finance 财务这一批的管理端接口：审批中心（列表、详情、通过、驳回、审批记录、流程配置）
// 和对账（发起、历史、详情、差异明细）。手写路由，见 internal/app/finance_module.go。
//
// 薄层：取参数 → approval_service / reconcile_service → 统一响应。接口说明见 docs/finance-frontend-api.md。
package finance

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/approval_service"
	"Printf/backend_template/biz/service/reconcile_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func idParam(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

func qInt(c *app.RequestContext, k string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(c.Query(k)))
	return v
}

func qInt64(c *app.RequestContext, k string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(c.Query(k)), 10, 64)
	return v
}

func qList(c *app.RequestContext, k string) []string {
	v := strings.TrimSpace(c.Query(k))
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// bind 解析 JSON 请求体；空体当成 {}。
func bind(ctx context.Context, c *app.RequestContext, v any) bool {
	body := c.Request.Body()
	if len(strings.TrimSpace(string(body))) == 0 {
		return true
	}
	if err := sonic.Unmarshal(body, v); err != nil {
		utils.BadRequest(ctx, c, err)
		return false
	}
	return true
}

func respond(ctx context.Context, c *app.RequestContext, f *approval_service.Fail, data any) {
	if f != nil {
		switch {
		case f.Data != nil:
			utils.ErrorWithData(ctx, c, f.Code, f.Data)
		case f.Detail != "":
			utils.ErrorDetail(ctx, c, f.Code, f.Detail)
		default:
			utils.Error(ctx, c, f.Code)
		}
		return
	}
	utils.Ok(ctx, c, code.Success, data)
}

// ==================== 审批中心 ====================

// ListApprovals GET /api/v1/admin/approvals?type=&status=&tenant_id=&keyword=&start_time=&end_time=&mine=&page=&limit=
func ListApprovals(ctx context.Context, c *app.RequestContext) {
	mine := strings.TrimSpace(c.Query("mine"))
	r, f := approval_service.List(ctx, c, approval_service.ListReq{
		Types:     qList(c, "type"),
		Status:    strings.TrimSpace(c.Query("status")),
		TenantId:  qInt64(c, "tenant_id"),
		Keyword:   c.Query("keyword"),
		StartTime: c.Query("start_time"),
		EndTime:   c.Query("end_time"),
		Mine:      mine == "1" || mine == "true",
		Page:      qInt(c, "page"),
		Limit:     qInt(c, "limit"),
	})
	respond(ctx, c, f, r)
}

// GetApproval GET /api/v1/admin/approvals/:type/:id
func GetApproval(ctx context.Context, c *app.RequestContext) {
	r, f := approval_service.GetDetail(ctx, c, c.Param("type"), idParam(c))
	respond(ctx, c, f, r)
}

// ApproveApproval POST /api/v1/admin/approvals/:type/:id/approve
func ApproveApproval(ctx context.Context, c *app.RequestContext) {
	var in approval_service.ActionInput
	if !bind(ctx, c, &in) {
		return
	}
	r, f := approval_service.Approve(ctx, c, c.Param("type"), idParam(c), in)
	respond(ctx, c, f, r)
}

// RejectApproval POST /api/v1/admin/approvals/:type/:id/reject
func RejectApproval(ctx context.Context, c *app.RequestContext) {
	var in approval_service.ActionInput
	if !bind(ctx, c, &in) {
		return
	}
	r, f := approval_service.Reject(ctx, c, c.Param("type"), idParam(c), in)
	respond(ctx, c, f, r)
}

// ListApprovalRecords GET /api/v1/admin/approval-records?type=&biz_id=&tenant_id=&admin_id=&action=&source=&start_time=&end_time=&page=&limit=
func ListApprovalRecords(ctx context.Context, c *app.RequestContext) {
	r, f := approval_service.ListRecords(ctx, c, approval_service.RecordsReq{
		Types:     qList(c, "type"),
		BizId:     qInt64(c, "biz_id"),
		TenantId:  qInt64(c, "tenant_id"),
		AdminId:   qInt64(c, "admin_id"),
		Action:    strings.TrimSpace(c.Query("action")),
		Source:    strings.TrimSpace(c.Query("source")),
		StartTime: c.Query("start_time"),
		EndTime:   c.Query("end_time"),
		Page:      qInt(c, "page"),
		Limit:     qInt(c, "limit"),
	})
	respond(ctx, c, f, r)
}

// ==================== 对账 ====================

func respondRec(ctx context.Context, c *app.RequestContext, f *reconcile_service.Fail, data any) {
	if f != nil {
		utils.Error(ctx, c, f.Code)
		return
	}
	utils.Ok(ctx, c, code.Success, data)
}

// StartReconcile POST /api/v1/admin/reconcile/runs：发起一次对账（异步），立刻返回这一轮（status=running）。
func StartReconcile(ctx context.Context, c *app.RequestContext) {
	name := ""
	if id := middleware.CurrentAdminIdentity(c); id != nil {
		name = id.Username
	}
	r, f := reconcile_service.Start(ctx, utils.CurrentAdminID(c), name)
	respondRec(ctx, c, f, r)
}

// ListReconcileRuns GET /api/v1/admin/reconcile/runs?status=&page=&limit=
func ListReconcileRuns(ctx context.Context, c *app.RequestContext) {
	status := strings.TrimSpace(c.Query("status"))
	switch status {
	case "", "running", "succeeded", "failed":
	default:
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	r, f := reconcile_service.List(ctx, status, qInt(c, "page"), qInt(c, "limit"))
	respondRec(ctx, c, f, r)
}

// GetReconcileRun GET /api/v1/admin/reconcile/runs/:id
func GetReconcileRun(ctx context.Context, c *app.RequestContext) {
	r, f := reconcile_service.Get(ctx, idParam(c))
	respondRec(ctx, c, f, r)
}

// ListReconcileDiffs GET /api/v1/admin/reconcile/runs/:id/diffs?check=1&page=&limit=
func ListReconcileDiffs(ctx context.Context, c *app.RequestContext) {
	r, f := reconcile_service.Diffs(ctx, idParam(c), qInt(c, "check"), qInt(c, "page"), qInt(c, "limit"))
	respondRec(ctx, c, f, r)
}
