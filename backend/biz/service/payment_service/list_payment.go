package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ClientPayment 客户端「我的支付记录」的一条：只返回客户该看到的字段（安全检查第 9 条）。
//
// 不含 remark（里面有确认收款、驳回时追加的内部说明）和 extra（内部扩展字段）；驳回原因单独放在 reject_reason。
// 用白名单逐个字段拷，而不是把 PaymentInfo 整个交出去再删：以后 PaymentInfo 加了内部字段，也不会自动带给客户。
// 管理端的支付记录照旧用 PaymentInfo。
type ClientPayment struct {
	Id            int64  `json:"id"`
	PaymentNo     string `json:"payment_no"`
	TenantId      int64  `json:"tenant_id"`
	TenantName    string `json:"tenant_name"`
	UserId        int64  `json:"user_id"`
	Username      string `json:"username"`
	OrderId       int64  `json:"order_id"`
	OrderNo       string `json:"order_no"`
	InvoiceId     int64  `json:"invoice_id"`
	InvoiceNo     string `json:"invoice_no"`
	Amount        string `json:"amount"`
	Currency      string `json:"currency"`
	ForeignAmount string `json:"foreign_amount"`
	PayMethod     string `json:"pay_method"`
	ThirdPartyNo  string `json:"third_party_no"`
	Status        int32  `json:"status"`
	PaidAt        string `json:"paid_at"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
	VoucherUrl    string `json:"voucher_url"`
	RejectReason  string `json:"reject_reason"`
}

// ClientPaymentList 客户端支付记录分页结果（结构与原来的 {list, count} 一样）。
type ClientPaymentList struct {
	List  []ClientPayment `json:"list"`
	Count int64           `json:"count"`
}

func clientPayment(p *payment.PaymentInfo) ClientPayment {
	return ClientPayment{
		Id: p.Id, PaymentNo: p.PaymentNo, TenantId: p.TenantId, TenantName: p.TenantName,
		UserId: p.UserId, Username: p.Username, OrderId: p.OrderId, OrderNo: p.OrderNo,
		InvoiceId: p.InvoiceId, InvoiceNo: p.InvoiceNo, Amount: p.Amount, Currency: p.Currency,
		ForeignAmount: p.ForeignAmount, PayMethod: p.PayMethod, ThirdPartyNo: p.ThirdPartyNo, Status: p.Status,
		PaidAt: p.PaidAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, VoucherUrl: p.VoucherUrl,
		RejectReason: p.RejectReason,
	}
}

// ListPayment 用户端我的支付记录（只返回客户该看到的字段，见 ClientPayment）
//
// 当前用户租户从 c.GetInt64("tenant_id") 注入；未注入则返回空列表。
func (s *PaymentService) ListPayment(ctx context.Context, c *app.RequestContext, req *payment.ListPaymentReq) (*ClientPaymentList, int) {
	resp := &ClientPaymentList{List: []ClientPayment{}, Count: 0}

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

	infos := utils.ArrCopyPtr[payment.PaymentInfo](result.List)
	enrichPaymentInfos(infos, result.List)
	enrichPaymentIdentities(ctx, infos)
	enrichPaymentOrderNos(ctx, infos)
	for _, p := range infos {
		resp.List = append(resp.List, clientPayment(p))
	}
	resp.Count = result.Count
	return resp, code.PaymentModSuccess
}
