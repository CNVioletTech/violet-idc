package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListRefund 管理端退款列表
func (s *PaymentService) AdminListRefund(ctx context.Context, c *app.RequestContext, req *payment.AdminListRefundReq) (*payment.AdminListRefundResp, int) {
	resp := &payment.AdminListRefundResp{List: []*payment.RefundInfo{}, Count: 0}

	// user_id → tenant_id：这张表只有 tenant_id，proto 里的 user_id 之前是死参数。
	tenantID, empty := repo.ResolveTenantFilter(ctx, req.UserId, req.TenantId)
	if empty {
		return resp, code.RefundSuccess
	}

	repoReq := &repo.AdminListRefundReq{
		Page:      req.GetPage(),
		Limit:     req.GetLimit(),
		TenantId:  tenantID,
		RefundNo:  ptrIfSet(req.RefundNo),
		Status:    req.Status,
		StartTime: ptrIfSet(req.StartTime),
		EndTime:   ptrIfSet(req.EndTime),
	}
	result := s.paymentRepo.AdminListRefund(ctx, repoReq)
	if result == nil {
		return resp, code.RefundSuccess
	}
	resp.List = utils.ArrCopyPtr[payment.RefundInfo](result.List)
	enrichRefundInfos(utils.RequestLang(ctx, c), resp.List, result.List)
	enrichRefundIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.RefundSuccess
}
