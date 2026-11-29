package order_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminGetOrder 管理端订单详情 (跨租户)
func (s *OrderService) AdminGetOrder(ctx context.Context, c *app.RequestContext, req *order.AdminGetOrderReq) (*order.OrderInfo, int) {
	result := s.orderRepo.FindByID(ctx, req.GetId())
	if result == nil {
		hlog.CtxWarnf(ctx, "AdminGetOrder: not found id=%v", req.GetId())
		return nil, code.OrderNotFound
	}
	info := utils.Copy[order.OrderInfo](result)
	enrichOrderInfo(ctx, s.orderRepo, info, result)
	enrichOrderIdentities(ctx, []*order.OrderInfo{info})
	return info, code.OrderSuccess
}
