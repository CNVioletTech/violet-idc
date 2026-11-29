package usage_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminCreateUsageRecord 管理端: 手动录入用量记录 (源: manual)
// 校验:
//  1. metric_code 必须在已知集合中 (cpu_hours / memory_gb_hours / bandwidth_gb / requests / storage_gb_hours)
//  2. usage_start < usage_end
//  3. usage_value > 0
//  4. service_instance 必须存在
func (s *UsageService) AdminCreateUsageRecord(ctx context.Context, c *app.RequestContext, req *usage.AdminCreateUsageRecordReq) (*usage.CommonResp, int) {
	resp := &usage.CommonResp{}

	if req.ServiceInstanceId <= 0 {
		return resp, code.InvalidServiceInstance
	}
	if req.MetricCode == "" || !repo.IsSupportedMetricCode(req.MetricCode) {
		hlog.CtxWarnf(ctx, "AdminCreateUsageRecord: invalid metric_code=%q", req.MetricCode)
		return resp, code.InvalidMetricCode
	}
	if req.MetricName == "" {
		return resp, code.InvalidMetricCode
	}
	if req.UsageValue == "" {
		return resp, code.InvalidUsageValue
	}
	// 用量必须是合法非负数（对齐文档约定 usage_value > 0 的意图）：负值会在出账
	// SUM 时冲减其它用量，变相退款且绕过 adjustment 对账口径。
	if v, err := money.ParseStrict(req.UsageValue); err != nil || v.IsNegative() {
		return resp, code.InvalidUsageValue
	}
	if req.Unit == "" {
		return resp, code.InvalidUsageUnit
	}
	if req.UsageStart == "" || req.UsageEnd == "" || req.UsageStart >= req.UsageEnd {
		return resp, code.InvalidUsagePeriod
	}

	// 服务实例存在性校验 (轻量, 失败直接返回)
	si := getServiceInstanceQuick(ctx, req.ServiceInstanceId)
	if si == nil {
		return resp, code.InvalidServiceInstance
	}

	repoReq := &repo.AdminCreateUsageRecordReq{
		ServiceInstanceId: req.ServiceInstanceId,
		MetricCode:        req.MetricCode,
		MetricName:        req.MetricName,
		UsageValue:        req.UsageValue,
		Unit:              req.Unit,
		UsageStart:        req.UsageStart,
		UsageEnd:          req.UsageEnd,
		Remark:            req.Remark,
	}

	created, ok := s.usageRepo.AdminCreateUsageRecord(ctx, repoReq)
	if !ok || created == nil {
		hlog.CtxErrorf(ctx, "AdminCreateUsageRecord: persist failed")
		return resp, code.UsageReportFailed
	}

	resp.Code = 0
	return resp, code.UsageSuccess
}
