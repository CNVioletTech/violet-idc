package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminGetRefund 管理端退款详情
func (s *PaymentService) AdminGetRefund(ctx context.Context, c *app.RequestContext, req *payment.AdminGetRefundReq) (*payment.RefundInfo, int) {
	if req.GetId() <= 0 {
		return &payment.RefundInfo{}, code.RefundNotFound
	}
	rf := s.paymentRepo.AdminGetRefund(ctx, req.GetId())
	if rf == nil {
		return &payment.RefundInfo{}, code.RefundNotFound
	}
	info := utils.Copy[payment.RefundInfo](rf)
	if info == nil {
		info = &payment.RefundInfo{}
	}
	enrichRefundInfo(info, rf)
	enrichRefundIdentities(ctx, []*payment.RefundInfo{info})
	return info, code.RefundSuccess
}
