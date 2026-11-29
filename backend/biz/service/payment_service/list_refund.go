package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListRefund 用户端我的退款记录
func (s *PaymentService) ListRefund(ctx context.Context, c *app.RequestContext, req *payment.ListRefundReq) (*payment.ListRefundResp, int) {
	resp := &payment.ListRefundResp{List: []*payment.RefundInfo{}, Count: 0}
	tenantID := currentTenantID(c)
	if tenantID <= 0 {
		return resp, code.RefundNotFound
	}
	repoReq := &repo.ListRefundReq{
		Page:      req.GetPage(),
		Limit:     req.GetLimit(),
		TenantId:  &tenantID,
		Status:    req.Status,
		StartTime: ptrIfSet(req.StartTime),
		EndTime:   ptrIfSet(req.EndTime),
	}
	result := s.paymentRepo.ListRefund(ctx, repoReq)
	if result == nil {
		return resp, code.RefundSuccess
	}
	resp.List = utils.ArrCopyPtr[payment.RefundInfo](result.List)
	enrichRefundInfos(resp.List, result.List)
	enrichRefundIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.RefundSuccess
}
