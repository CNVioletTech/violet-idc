package service_instance_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"context"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// GetServiceInstanceUsage 服务实例用量 (架构 §6.6)
func (s *ServiceInstanceService) GetServiceInstanceUsage(ctx context.Context, c *app.RequestContext, req *service_instance.GetServiceInstanceUsageReq) (*service_instance.GetServiceInstanceUsageResp, int) {
	resp := &service_instance.GetServiceInstanceUsageResp{}

	// 路径上的 :id 是实例 ID，不是身份：只判断实例存在就返回用量，
	// 等于任何登录客户遍历一遍 ID 就能拿到别的租户的全部计量明细。
	// 归属以上下文租户为准，不匹配时按"实例不存在"返回，不泄露它是否存在
	tenantID, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.ServiceInstanceNotFound
	}
	si := s.service_instanceRepo.FindByID(ctx, req.Id)
	if si == nil || si.TenantId != tenantID {
		return resp, code.ServiceInstanceNotFound
	}

	args := []any{req.Id}
	where := "service_instance_id = $1"
	if req.StartAt != nil {
		args = append(args, *req.StartAt)
		where += " AND billing_period_start >= $" + strconv.Itoa(len(args))
	}
	if req.EndAt != nil {
		args = append(args, *req.EndAt)
		where += " AND billing_period_end <= $" + strconv.Itoa(len(args))
	}
	if req.MetricCode != nil && *req.MetricCode != "" {
		args = append(args, *req.MetricCode)
		where += " AND metric_name = $" + strconv.Itoa(len(args))
	}

	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT id, metric_name, metric_value::text, COALESCE(unit,''), billing_period_start, billing_period_end, billed
		 FROM usage_records WHERE `+where+` ORDER BY billing_period_start DESC LIMIT 500`, args...)
	if err != nil {
		return resp, code.UsageSuccess
	}
	defer rows.Close()

	totalQty := decimal.Zero
	for rows.Next() {
		var billStart, billEnd time.Time
		item := &service_instance.ServiceInstanceUsageItem{}
		if err := rows.Scan(&item.Id, &item.MetricCode, &item.Quantity, &item.Unit, &billStart, &billEnd, &item.Billed); err != nil {
			continue
		}
		if !billStart.IsZero() {
			item.PeriodStart = billStart.Unix()
		}
		if !billEnd.IsZero() {
			item.PeriodEnd = billEnd.Unix()
		}
		if q, err := money.ParseStrict(item.Quantity); err == nil {
			totalQty = totalQty.Add(q)
		}
		resp.List = append(resp.List, item)
	}
	resp.Count = int64(len(resp.List))
	resp.TotalQuantity = money.Format4(totalQty)
	return resp, code.UsageSuccess
}
