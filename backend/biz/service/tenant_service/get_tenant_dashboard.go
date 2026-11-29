package tenant_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetTenantDashboard 计费仪表盘 (架构 §6.2)
func (s *TenantService) GetTenantDashboard(ctx context.Context, c *app.RequestContext, req *tenant.GetTenantDashboardReq) (*tenant.TenantDashboardResp, int) {
	resp := &tenant.TenantDashboardResp{}

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		return resp, code.TenantUserIdentityMissing
	}
	t := s.tenantRepo.FindByUserId(ctx, userID)
	if t == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// // 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			t = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if t == nil {
		return resp, code.TenantNotFound
	}

	resp.RealNameStatus = int32(t.RealNameStatus)
	resp.CreditLimit = string(t.CreditLimit)

	var totalBalance string
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(balance::numeric),0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, t.Id)
	_ = row.Scan(&totalBalance)
	resp.TotalBalance = money.Normalize(totalBalance)

	now := time.Now()
	// 原先按 asset_transactions 的 debit+adjust 求和：后台给客户加的余额（adjust 正数）被算成消费，
	// 网关付的订单又不在那张表里（冒烟 A-07）。改用与后台客户详情同一个口径。
	resp.CurrentMonthConsumption = money.Normalize(repo.TenantMonthConsumption(ctx, t.Id))

	var pendingCount int64
	var pendingAmount string
	row = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*), COALESCE(SUM(total_amount::numeric - paid_amount::numeric),0)::text FROM invoices WHERE tenant_id = $1 AND status = 0`, t.Id)
	if err := row.Scan(&pendingCount, &pendingAmount); err != nil {
		hlog.CtxWarnf(ctx, "scan invoices pending failed: %v", err)
	}
	resp.PendingInvoiceCount = pendingCount
	resp.PendingInvoiceAmount = money.Normalize(pendingAmount)

	var activeCount, expiringCount int64
	soon := now.Add(7 * 24 * time.Hour)
	row = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM service_instances WHERE tenant_id = $1 AND status = 1 AND deleted_at IS NULL`, t.Id)
	_ = row.Scan(&activeCount)
	row = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM service_instances WHERE tenant_id = $1 AND status = 1 AND deleted_at IS NULL AND expires_at IS NOT NULL AND expires_at <= $2`, t.Id, soon)
	_ = row.Scan(&expiringCount)
	resp.ActiveServiceCount = activeCount
	resp.ExpiringServiceCount = expiringCount

	return resp, code.TenantSuccess
}
