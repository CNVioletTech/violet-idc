package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListTransactionRecord 管理端交易流水
func (s *PaymentService) AdminListTransactionRecord(ctx context.Context, c *app.RequestContext, req *payment.AdminListTransactionRecordReq) (*payment.AdminListTransactionRecordResp, int) {
	resp := &payment.AdminListTransactionRecordResp{List: []*payment.TransactionRecordInfo{}, Count: 0}

	// user_id → tenant_id：这张表只有 tenant_id，proto 里的 user_id 之前是死参数。
	tenantID, empty := repo.ResolveTenantFilter(ctx, req.UserId, req.TenantId)
	if empty {
		return resp, code.TransactionRecordSuccess
	}

	repoReq := &repo.AdminListTransactionRecordReq{
		Page:      req.GetPage(),
		Limit:     req.GetLimit(),
		TenantId:  tenantID,
		StartTime: ptrIfSet(req.StartTime),
		EndTime:   ptrIfSet(req.EndTime),
	}

	// transaction_type 是数值枚举而 transaction_records.type 是字符串，
	// 之前既没显式搬运也没转换，管理端选了类型仍然返回全量。
	// 0 视作"没筛"（proto3 数值字段的缺省值，前端清空下拉时也可能传 0/空串）。
	if req.TransactionType != nil && *req.TransactionType != 0 {
		name, ok := transactionTypeName(*req.TransactionType)
		if !ok {
			// 识别不了的类型必须返回空集：退回全量会让"筛不到"看起来像"没筛"
			return resp, code.TransactionRecordSuccess
		}
		repoReq.Type = &name
	}

	result := s.paymentRepo.AdminListTransactionRecord(ctx, repoReq)
	if result == nil {
		return resp, code.TransactionRecordSuccess
	}
	resp.List = utils.ArrCopyPtr[payment.TransactionRecordInfo](result.List)
	fillTransactionTypes(resp.List, result.List)
	enrichTransactionIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.TransactionRecordSuccess
}
