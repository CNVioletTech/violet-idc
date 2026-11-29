package usage_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListUsageRecord 管理端: 查询全部用量记录
// 支持按 tenant / user / product / service_instance / metric / billing_status / source / 时间区间筛选
func (s *UsageService) AdminListUsageRecord(ctx context.Context, c *app.RequestContext, req *usage.AdminListUsageRecordReq) (*usage.AdminListUsageRecordResp, int) {
	resp := &usage.AdminListUsageRecordResp{
		List:  []*usage.UsageRecordInfo{},
		Count: 0,
	}

	// 时间区间合法性校验
	if req.StartTime != nil && req.EndTime != nil &&
		*req.StartTime != "" && *req.EndTime != "" &&
		*req.StartTime > *req.EndTime {
		return resp, code.UsageInvalidDateRange
	}

	repoReq := &repo.AdminListUsageRecordReq{
		Page:              req.Page,
		Limit:             req.Limit,
		TenantId:          req.TenantId,
		UserId:            req.UserId,
		ServiceInstanceId: req.ServiceInstanceId,
		ProductId:         req.ProductId,
		MetricCode:        req.MetricCode,
		BillingStatus:     req.BillingStatus,
		Source:            req.Source,
		StartTime:         req.StartTime,
		EndTime:           req.EndTime,
	}

	result := s.usageRepo.AdminListUsageRecord(ctx, repoReq)
	if result == nil {
		return resp, code.UsageQuerySuccess
	}

	resp.List = make([]*usage.UsageRecordInfo, 0, len(result.List))
	for i := range result.List {
		resp.List = append(resp.List, toUsageRecordInfo(&result.List[i]))
	}
	enrichUsageIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.UsageQuerySuccess
}
