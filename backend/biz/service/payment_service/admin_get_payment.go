package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminGetPayment 管理端支付详情
func (s *PaymentService) AdminGetPayment(ctx context.Context, c *app.RequestContext, req *payment.AdminGetPaymentReq) (*payment.PaymentInfo, int) {
	if req.GetId() <= 0 {
		return &payment.PaymentInfo{}, code.PaymentModNotFound
	}
	p := s.paymentRepo.AdminGetPayment(ctx, req.GetId())
	if p == nil {
		return &payment.PaymentInfo{}, code.PaymentModNotFound
	}
	info := utils.Copy[payment.PaymentInfo](p)
	if info == nil {
		info = &payment.PaymentInfo{}
	}
	enrichPaymentInfo(info, p)
	enrichPaymentIdentities(ctx, []*payment.PaymentInfo{info})
	enrichPaymentOrderNos(ctx, []*payment.PaymentInfo{info})
	enrichDuplicateRefundable(ctx, []*payment.PaymentInfo{info})
	return info, code.PaymentModSuccess
}
