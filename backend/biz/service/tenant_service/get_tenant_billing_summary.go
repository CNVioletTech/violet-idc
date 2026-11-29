package tenant_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// GetTenantBillingSummary 费用汇总（按商品聚合，默认本月）架构 §6.2
func (s *TenantService) GetTenantBillingSummary(ctx context.Context, c *app.RequestContext, req *tenant.GetTenantBillingSummaryReq) (*tenant.TenantBillingSummaryResp, int) {
	resp := &tenant.TenantBillingSummaryResp{}

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		return resp, code.TenantUserIdentityMissing
	}
	t := s.tenantRepo.FindByUserId(ctx, userID)
	if t == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户
			t = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if t == nil {
		return resp, code.TenantNotFound
	}

	period := "month"
	if req.Period != nil && *req.Period != "" {
		period = *req.Period
	}
	resp.Period = period

	now := time.Now()
	var start time.Time
	switch period {
	case "today":
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "week":
		start = now.AddDate(0, 0, -7)
	case "year":
		start = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
	default:
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	}

	// 按 product 聚合 invoice_items.amount，从 service_instance 关联得到 product_id
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT COALESCE(p.name,'-') AS product_name,
		       COALESCE(SUM(ii.amount::numeric),0)::text AS amount,
		       COUNT(DISTINCT si.id) AS instance_count
		FROM invoice_items ii
		JOIN invoices i ON i.id = ii.invoice_id
		LEFT JOIN service_instances si ON si.id = ii.service_instance_id
		LEFT JOIN products p ON p.id = si.product_id
		WHERE i.tenant_id = $1 AND i.created_at >= $2
		GROUP BY p.name`, t.Id, start)
	if err != nil {
		return resp, code.TenantSuccess
	}
	defer rows.Close()

	total := decimal.Zero
	for rows.Next() {
		var name string
		var amountStr string
		var cnt int64
		if err := rows.Scan(&name, &amountStr, &cnt); err == nil {
			amount := money.Parse(amountStr)
			total = total.Add(amount)
			resp.Items = append(resp.Items, &tenant.BillingSummaryItem{
				ProductName: name,
				Amount:      money.Format(amount),
				Count:       cnt,
			})
		}
	}
	resp.TotalAmount = money.Format(total)
	return resp, code.TenantSuccess
}
