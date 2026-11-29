package service_instance_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

// GetServiceInstanceBillingHistory 计费历史（按 invoice_items 关联到此实例的账单）架构 §6.6
func (s *ServiceInstanceService) GetServiceInstanceBillingHistory(ctx context.Context, c *app.RequestContext, req *service_instance.GetServiceInstanceBillingHistoryReq) (*service_instance.GetServiceInstanceBillingHistoryResp, int) {
	resp := &service_instance.GetServiceInstanceBillingHistoryResp{}

	// 同 GetServiceInstanceUsage：:id 是实例 ID 而非身份，缺了归属校验就能
	// 按实例 ID 遍历出别人租户的账单号与金额。不匹配时按"实例不存在"返回
	tenantID, ok := middleware.MustTenantID(c)
	if !ok {
		return resp, code.ServiceInstanceNotFound
	}
	si := s.service_instanceRepo.FindByID(ctx, req.Id)
	if si == nil || si.TenantId != tenantID {
		return resp, code.ServiceInstanceNotFound
	}

	page := int32(1)
	limit := int32(20)
	if req.Page != nil && *req.Page > 0 {
		page = *req.Page
	}
	if req.Limit != nil && *req.Limit > 0 {
		limit = *req.Limit
	}
	offset := (page - 1) * limit

	// 按 invoice_items.service_instance_id 找出此实例参与的所有账单
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(DISTINCT i.id) FROM invoices i
		 JOIN invoice_items ii ON ii.invoice_id = i.id
		 WHERE ii.service_instance_id = $1`, req.Id)
	var total int64
	_ = row.Scan(&total)

	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT i.id, i.invoice_no, i.billing_period_start, i.billing_period_end,
		        i.total_amount::text, i.paid_amount::text, i.status, COALESCE(i.paid_at, '1970-01-01'::timestamptz)
		 FROM invoices i
		 JOIN invoice_items ii ON ii.invoice_id = i.id
		 WHERE ii.service_instance_id = $1
		 GROUP BY i.id
		 ORDER BY i.id DESC LIMIT $2 OFFSET $3`,
		req.Id, limit, offset)
	if err != nil {
		return resp, code.UsageSuccess
	}
	defer rows.Close()

	for rows.Next() {
		var status int16
		// 三个时间列是 timestamptz，pgx 不能直接扫进 int64：原来直接扫 item 上的
		// int64 字段，每行 Scan 都报错走 continue，接口于是恒返回 count>0 而 list=null，
		// 实例详情的「账单」页签永远是空的。与同目录 get_service_instance_usage.go
		// 一致：先扫 time.Time 再转 Unix 秒（DTO 约定就是 Unix 秒）
		var periodStart, periodEnd, paidAt *time.Time
		item := &service_instance.BillingHistoryItem{}
		if err := rows.Scan(&item.InvoiceId, &item.InvoiceNo, &periodStart, &periodEnd,
			&item.TotalAmount, &item.PaidAmount, &status, &paidAt); err != nil {
			continue
		}
		// 订单项的周期起止可能为空（一次性商品），扫成指针再判空
		if periodStart != nil && !periodStart.IsZero() {
			item.BillingPeriodStart = periodStart.Unix()
		}
		if periodEnd != nil && !periodEnd.IsZero() {
			item.BillingPeriodEnd = periodEnd.Unix()
		}
		item.Status = int32(status)
		// SQL 里未支付的 paid_at 被 COALESCE 成 1970-01-01，Unix() 正好是 0，
		// 前端据此显示「-」
		if paidAt != nil && paidAt.Unix() > 0 {
			item.PaidAt = paidAt.Unix()
		}
		resp.List = append(resp.List, item)
	}
	resp.Count = total
	return resp, code.UsageSuccess
}
