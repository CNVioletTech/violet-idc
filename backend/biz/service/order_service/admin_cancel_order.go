package order_service

import (
	"Printf/backend_template/pkg/live"
	"context"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminCancelOrder 管理端取消订单 (跨租户)
//
// 与用户端规则一致: 仅 status=0 (待支付) 才允许取消。
func (s *OrderService) AdminCancelOrder(ctx context.Context, c *app.RequestContext, req *order.AdminCancelOrderReq) (*order.CommonResp, int) {
	resp := &order.CommonResp{}

	current := s.orderRepo.FindByID(ctx, req.GetId())
	if current == nil {
		return resp, code.OrderNotFound
	}
	defer live.Notify(live.ModuleOrders, current.TenantId, current.Id)
	if current.Status != 0 {
		return resp, code.OrderInvalidStatus
	}

	if reason := req.GetReason(); reason != "" {
		_ = s.orderRepo.UpdateRemarks(ctx, current.Id, nil, &reason, nil)
	}

	// 与用户端同一入口：取消订单必须同事务关闭 pending 支付单，
	// 否则订单取消后网关回调仍会把钱收进来（详见 cancelOrderWithPayments）。
	if !cancelOrderWithPayments(ctx, current.Id) {
		return resp, code.OrderInvalidStatus
	}

	hlog.CtxInfof(ctx, "AdminCancelOrder: order_no=%s", current.OrderNo)
	return resp, code.OrderSuccess
}
