package order_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminUpdateOrder 管理端更新订单 (备注 / 扩展信息)
//
// 仅支持白名单字段, 防止管理员误改金额/状态等敏感字段。
func (s *OrderService) AdminUpdateOrder(ctx context.Context, c *app.RequestContext, req *order.AdminUpdateOrderReq) (*order.CommonResp, int) {
	resp := &order.CommonResp{}

	current := s.orderRepo.FindByID(ctx, req.GetId())
	if current == nil {
		return resp, code.OrderNotFound
	}

	var (
		remark *string
		extra  any
	)
	if req.Remark != nil {
		v := *req.Remark
		remark = &v
	}
	if req.Extra != nil {
		extra = structToMap(req.Extra)
	}

	if remark == nil && extra == nil {
		// 没有可更新字段, 视为成功
		return resp, code.OrderSuccess
	}

	if !s.orderRepo.UpdateRemarks(ctx, current.Id, remark, nil, extra) {
		hlog.CtxErrorf(ctx, "AdminUpdateOrder: update failed id=%v", req.GetId())
		return resp, code.OrderUpdateFailed
	}

	return resp, code.OrderSuccess
}
