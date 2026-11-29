package usage_service

import (
	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
)

// QueryUsage 内部接口：查询实时用量（聚合）架构 §6.11
func (s *UsageService) QueryUsage(ctx context.Context, c *app.RequestContext, req *usage.QueryUsageReq) (*usage.QueryUsageResp, int) {
	resp := &usage.QueryUsageResp{}

	if req.ServiceInstanceId <= 0 || req.MetricCode == "" {
		return resp, code.InvalidMetricCode
	}

	args := []any{req.ServiceInstanceId, req.MetricCode}
	where := "service_instance_id = $1 AND metric_name = $2"
	if req.StartAt != nil {
		args = append(args, *req.StartAt)
		where += " AND billing_period_start >= $" + strconv.Itoa(len(args))
	}
	if req.EndAt != nil {
		args = append(args, *req.EndAt)
		where += " AND billing_period_end <= $" + strconv.Itoa(len(args))
	}

	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(metric_value::numeric),0)::text AS total,
		        COALESCE(MAX(unit),'') AS unit,
		        COUNT(*) AS cnt
		 FROM usage_records WHERE `+where, args...)
	var total, unit string
	var cnt int64
	if err := row.Scan(&total, &unit, &cnt); err != nil {
		return resp, code.UsageSuccess
	}
	resp.TotalQuantity = total
	resp.Unit = unit
	resp.RecordCount = cnt
	return resp, code.UsageSuccess
}
