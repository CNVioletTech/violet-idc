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

// ListOrder 当前租户的订单列表 (按 tenant_id 过滤)
func (s *OrderService) ListOrder(ctx context.Context, c *app.RequestContext, req *order.ListOrderReq) (*order.ListOrderResp, int) {
	resp := &order.ListOrderResp{List: []*order.OrderInfo{}, Count: 0}

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "ListOrder: missing user identity")
		return resp, code.OrderUserIdentityMissing
	}
	tenant := s.tenantRepo.FindByUserId(ctx, userID)
	if tenant == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			tenant = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if tenant == nil {
		hlog.CtxWarnf(ctx, "ListOrder: tenant not found for user_id=%v", userID)
		return resp, code.OrderUserIdentityMissing
	}

	tenantID := tenant.Id
	filters := &orderListFilters{tenantId: &tenantID}
	if req.Status != nil {
		v := *req.Status
		filters.status = &v
	}
	if !filters.applyCommon(req.GetOrderType(), req.GetProductId(), req.GetStartTime(), req.GetEndTime()) {
		// 筛选值非法，返回空集而不是忽略条件后返回该租户全量
		hlog.CtxInfof(ctx, "ListOrder: invalid filter order_type=%d start_time=%q end_time=%q",
			req.GetOrderType(), req.GetStartTime(), req.GetEndTime())
		return resp, code.OrderSuccess
	}

	result := s.orderRepo.FindListFiltered(ctx,
		filters.toRepoReq(normalizePage(req.GetPage()), normalizeLimit(req.GetLimit())))
	if result == nil {
		return resp, code.OrderSuccess
	}

	resp.List = utils.ArrCopyPtr[order.OrderInfo](result.List)
	// 商品/规格存于 order_items 快照，整页一次批量补齐（固定 1 条 SQL，与行数无关）
	enrichOrderInfos(ctx, s.orderRepo, resp.List, result.List)
	// 用户端也补：整页同属一个租户，去重后就一个 ID，多的这一次查询是常数
	enrichOrderIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.OrderSuccess
}

// normalizePage 默认 1
func normalizePage(p int32) int32 {
	if p < 1 {
		return 1
	}
	return p
}

// normalizeLimit 默认 20, 上限 200
func normalizeLimit(l int32) int32 {
	if l <= 0 {
		return 20
	}
	if l > 200 {
		return 200
	}
	return l
}
