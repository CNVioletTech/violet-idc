package usage_service

import (
	"Printf/backend_template/biz/middleware"
	"context"

	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListUsageRecord 用户端: 查询自己的用量记录
// - 必须由 service 层从上下文注入 tenant_id 做隔离
// - 支持按 service_instance_id + product_id + metric_code + 时间区间过滤
// - 按 billing_period_start DESC 排序 (架构 §6.11)
func (s *UsageService) ListUsageRecord(ctx context.Context, c *app.RequestContext, req *usage.ListUsageRecordReq) (*usage.ListUsageRecordResp, int) {
	resp := &usage.ListUsageRecordResp{
		List:  []*usage.UsageRecordInfo{},
		Count: 0,
	}

	// 时间区间合法性校验
	if req.StartTime != nil && req.EndTime != nil &&
		*req.StartTime != "" && *req.EndTime != "" &&
		*req.StartTime > *req.EndTime {
		return resp, code.UsageInvalidDateRange
	}

	repoReq := &repo.ListUsageRecordReq{
		Page:              req.Page,
		Limit:             req.Limit,
		ServiceInstanceId: req.ServiceInstanceId,
		ProductId:         req.ProductId,
		MetricCode:        req.MetricCode,
		StartTime:         req.StartTime,
		EndTime:           req.EndTime,
	}

	// 多租户隔离：从上下文取 tenant_id
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.UsageRecordNotFound
	}
	repoReq.TenantId = &tid

	result := s.usageRepo.ListUsageRecord(ctx, repoReq)
	if result == nil {
		return resp, code.UsageQuerySuccess
	}

	resp.List = make([]*usage.UsageRecordInfo, 0, len(result.List))
	for i := range result.List {
		resp.List = append(resp.List, toUsageRecordInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return resp, code.UsageQuerySuccess
}
