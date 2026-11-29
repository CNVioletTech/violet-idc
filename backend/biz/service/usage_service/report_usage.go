package usage_service

import (
	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ReportUsage 内部接口：批量上报用量 (架构 §6.11)
func (s *UsageService) ReportUsage(ctx context.Context, c *app.RequestContext, req *usage.ReportUsageReq) (*usage.ReportUsageResp, int) {
	resp := &usage.ReportUsageResp{}

	if len(req.Items) == 0 {
		return resp, code.UsageSuccess
	}

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return resp, code.UsageReportFailed
	}
	defer tx.Rollback(ctx)

	for _, item := range req.Items {
		if item.ServiceInstanceId <= 0 || item.MetricCode == "" {
			resp.Skipped++
			continue
		}
		// 校验 metric_code 在白名单
		if !repo.SupportedMetricCodes[item.MetricCode] {
			resp.Skipped++
			continue
		}
		// 用量必须是合法非负数：负值会在出账 SUM 时冲减其它用量，
		// 变相退款并绕过 adjustment 对账口径（手工出账已有同类防御）。
		if q, err := money.ParseStrict(item.Quantity); err != nil || q.IsNegative() {
			resp.Skipped++
			continue
		}
		source := repo.UsageSourceMeteringAPI
		if item.Source != nil && *item.Source != "" {
			source = *item.Source
		}
		agg := repo.UsageAggregationSum
		if item.AggregationType != nil && *item.AggregationType != "" {
			agg = *item.AggregationType
		}
		// 每行独立 savepoint：单行 INSERT 失败只回滚该行，不会把整批事务打成 aborted。
		// 此前直接 continue 会让后续所有 INSERT 撞 "current transaction is aborted"，
		// 整批被误判为 Skipped 且 Commit 失败，一条脏数据丢掉整批用量。
		sp, err := tx.Begin(ctx)
		if err != nil {
			resp.Skipped++
			continue
		}
		// 列名与 entity/usage_record 对齐: metric_value / recorded_at；
		// aggregation_type 无独立列，归档进 raw_data
		_, err = sp.Exec(ctx,
			`INSERT INTO usage_records (service_instance_id, metric_name, metric_value, unit, billing_period_start, billing_period_end, source, raw_data, billed, recorded_at, created_at)
			 VALUES ($1, $2, $3::numeric, $4, to_timestamp($5), to_timestamp($6), $7, jsonb_build_object('aggregation_type', $8::text), false, NOW(), NOW())`,
			item.ServiceInstanceId, item.MetricCode, item.Quantity, item.Unit, item.PeriodStart, item.PeriodEnd, source, agg)
		if err != nil {
			_ = sp.Rollback(ctx)
			resp.Skipped++
			continue
		}
		if err := sp.Commit(ctx); err != nil {
			resp.Skipped++
			continue
		}
		resp.Inserted++
	}
	if err := tx.Commit(ctx); err != nil {
		return resp, code.UsageReportFailed
	}
	return resp, code.UsageSuccess
}
