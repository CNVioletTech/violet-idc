package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminRejectRefund 管理端驳回退款
func (s *PaymentService) AdminRejectRefund(ctx context.Context, c *app.RequestContext, req *payment.AdminRejectRefundReq) (*payment.CommonResp, int) {
	resp := &payment.CommonResp{}
	if req.GetId() <= 0 {
		return resp, code.RefundNotFound
	}
	if req.GetRejectReason() == "" {
		return resp, code.RefundInvalidStatus
	}

	operatorID := utils.CurrentAdminID(c)
	c2 := s.paymentRepo.AdminRejectRefund(ctx, req.GetId(), operatorID, req.GetRejectReason())
	if c2 != code.Success {
		hlog.CtxErrorf(ctx, "reject refund failed: code=%d id=%d", c2, req.GetId())
		return resp, mapRepoCode(c2)
	}
	resp.Code = int32(code.RefundSuccess)
	resp.Msg = "退款已驳回"
	return resp, code.RefundSuccess
}
