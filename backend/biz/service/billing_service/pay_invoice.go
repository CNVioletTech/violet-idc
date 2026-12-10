package billing_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/billing_engine"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// PayInvoice 用户端：支付账单。
//
// 业务规则（架构 §4 + §6.8）：
//  1. 校验账单存在 + 状态为 pending（0）
//  2. 校验账单归属当前租户
//  3. 仅支持 balance（余额扣费）；其它支付方式留作后续支付网关接入
//  4. 按账户优先级（gift > cash > credit）扣减资产账户余额
//  5. 写入 asset_transactions 出账流水
//  6. 更新 invoices.status=1 (paid) + paid_at
func (s *BillingService) PayInvoice(ctx context.Context, c *app.RequestContext, req *billing.PayInvoiceReq) (*billing.PayInvoiceResp, int) {
	repoReq := &repo.PayInvoiceReq{
		InvoiceId: req.GetId(),
		PayMethod: req.GetPayMethod(),
	}
	// fail-closed：身份缺失或租户解析为 0 一律拒绝。否则 repo 层 `req.TenantId > 0`
	// 归属校验被 0 短路，可强制用他人租户的余额支付其账单。
	identity, ok := middleware.GetUserIdentity(c)
	if !ok || identity == nil {
		return nil, code.InvoiceTenantMismatch
	}
	tid := s.findTenantIDByUserID(ctx, c, identity.UserID)
	if tid <= 0 {
		return nil, code.InvoiceTenantMismatch
	}
	repoReq.TenantId = tid

	result, codeRet := s.billingRepo.PayInvoice(ctx, repoReq)
	if codeRet != code.BillingSuccess {
		hlog.CtxWarnf(ctx, "PayInvoice failed: id=%v code=%d", req.GetId(), codeRet)
		return nil, codeRet
	}

	// 结清后恢复欠费/暂停的实例：此前恢复只挂在自动扣费任务上，用户手工付清后
	// 实例仍被 overdue 状态机推进到暂停/终止。RestoreTenantInstances 幂等自洽。
	// 上游解除暂停只排队、后台异步做：付款请求不等上游（复查 S6）
	billing_engine.RestoreTenantInstancesQueued(ctx, tid)

	return &billing.PayInvoiceResp{
		InvoiceNo: result.InvoiceNo,
		PayStatus: result.PayStatus,
		Amount:    result.Amount,
	}, code.BillingSuccess
}
