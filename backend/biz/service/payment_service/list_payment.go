package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPayment 用户端我的支付记录
//
// 当前用户租户从 c.GetInt64("tenant_id") 注入；未注入则返回空列表。
func (s *PaymentService) ListPayment(ctx context.Context, c *app.RequestContext, req *payment.ListPaymentReq) (*payment.ListPaymentResp, int) {
	resp := &payment.ListPaymentResp{List: []*payment.PaymentInfo{}, Count: 0}

	tenantID := currentTenantID(c)
	if tenantID <= 0 {
		return resp, code.PaymentModNotFound
	}

	repoReq := &repo.ListPaymentReq{
		Page:      req.GetPage(),
		Limit:     req.GetLimit(),
		TenantId:  &tenantID,
		PayMethod: ptrIfSet(req.PayMethod),
		Status:    req.Status,
		StartTime: ptrIfSet(req.StartTime),
		EndTime:   ptrIfSet(req.EndTime),
	}
	result := s.paymentRepo.ListPayment(ctx, repoReq)
	if result == nil {
		return resp, code.PaymentModSuccess
	}

	resp.List = utils.ArrCopyPtr[payment.PaymentInfo](result.List)
	enrichPaymentInfos(resp.List, result.List)
	enrichPaymentIdentities(ctx, resp.List)
	enrichPaymentOrderNos(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.PaymentModSuccess
}
