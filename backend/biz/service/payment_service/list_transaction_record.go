package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListTransactionRecord 用户端我的交易流水
func (s *PaymentService) ListTransactionRecord(ctx context.Context, c *app.RequestContext, req *payment.ListTransactionRecordReq) (*payment.ListTransactionRecordResp, int) {
	resp := &payment.ListTransactionRecordResp{List: []*payment.TransactionRecordInfo{}, Count: 0}
	tenantID := currentTenantID(c)
	if tenantID <= 0 {
		return resp, code.TransactionRecordNotFound
	}
	repoReq := &repo.ListTransactionRecordReq{
		Page:      req.GetPage(),
		Limit:     req.GetLimit(),
		TenantId:  &tenantID,
		StartTime: ptrIfSet(req.StartTime),
		EndTime:   ptrIfSet(req.EndTime),
	}
	result := s.paymentRepo.ListTransactionRecord(ctx, repoReq)
	if result == nil {
		return resp, code.TransactionRecordSuccess
	}
	resp.List = utils.ArrCopyPtr[payment.TransactionRecordInfo](result.List)
	// 与管理端同因：entity 的 Type 和 Info 的 TransactionType 名字对不上会被静默丢弃
	fillTransactionTypes(resp.List, result.List)
	enrichTransactionIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.TransactionRecordSuccess
}
