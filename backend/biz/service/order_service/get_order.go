package order_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetOrder 当前租户的订单详情 (校验所有权)
func (s *OrderService) GetOrder(ctx context.Context, c *app.RequestContext, req *order.GetOrderReq) (*order.OrderInfo, int) {
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		return nil, code.OrderUserIdentityMissing
	}
	tenant := s.tenantRepo.FindByUserId(ctx, userID)
	if tenant == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			tenant = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if tenant == nil {
		return nil, code.OrderUserIdentityMissing
	}

	result := s.orderRepo.FindByID(ctx, req.GetId())
	if result == nil {
		hlog.CtxWarnf(ctx, "GetOrder: not found id=%v", req.GetId())
		return nil, code.OrderNotFound
	}
	if result.TenantId != tenant.Id {
		// 访问其他租户的订单 -> 视为不存在
		hlog.CtxWarnf(ctx, "GetOrder: tenant mismatch id=%v owner=%d viewer=%d",
			req.GetId(), result.TenantId, tenant.Id)
		return nil, code.OrderNotFound
	}

	info := utils.Copy[order.OrderInfo](result)
	hideAdminFields(info)
	enrichOrderInfo(ctx, s.orderRepo, info, result)
	enrichOrderIdentities(ctx, []*order.OrderInfo{info})
	return info, code.OrderSuccess
}
