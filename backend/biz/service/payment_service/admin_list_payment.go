package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListPayment 管理端支付记录列表
func (s *PaymentService) AdminListPayment(ctx context.Context, c *app.RequestContext, req *payment.AdminListPaymentReq) (*payment.AdminListPaymentResp, int) {
	resp := &payment.AdminListPaymentResp{List: []*payment.PaymentInfo{}, Count: 0}

	// user_id → tenant_id：这张表只有 tenant_id，proto 里的 user_id 之前是死参数。
	tenantID, empty := repo.ResolveTenantFilter(ctx, req.UserId, req.TenantId)
	if empty {
		return resp, code.PaymentModSuccess
	}

	repoReq := &repo.AdminListPaymentReq{
		Page:      req.GetPage(),
		Limit:     req.GetLimit(),
		TenantId:  tenantID,
		PaymentNo: ptrIfSet(req.PaymentNo),
		PayMethod: ptrIfSet(req.PayMethod),
		Status:    req.Status,
		StartTime: ptrIfSet(req.StartTime),
		EndTime:   ptrIfSet(req.EndTime),
	}
	result := s.paymentRepo.AdminListPayment(ctx, repoReq)
	if result == nil {
		return resp, code.PaymentModSuccess
	}
	resp.List = utils.ArrCopyPtr[payment.PaymentInfo](result.List)
	enrichPaymentInfos(resp.List, result.List)
	enrichPaymentIdentities(ctx, resp.List)
	enrichPaymentOrderNos(ctx, resp.List)
	enrichDuplicateRefundable(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.PaymentModSuccess
}
