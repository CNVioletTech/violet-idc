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
	enrichRefundInfos(utils.RequestLang(ctx, c), resp.List, result.List)
	enrichRefundIdentities(ctx, resp.List)
	for _, info := range resp.List {
		trimClientRefundExtra(info)
	}
	resp.Count = result.Count
	return resp, code.RefundSuccess
}

// clientRefundExtraKeys 客户端退款记录的 extra 只留这几项。refunds.extra 里还有后台用的东西——
// 后台「退回多收的钱」记的发起管理员 initiated_by_admin / initiated_for（第四轮复核 四-P2-1）等——不给客户看。
// 前端读的是顶层 refund_method，extra 里留一份同名的只为兼容老前端。
// manual_payout：这笔由站点人工打款，页面不能写成「已退到原支付账户」。
var clientRefundExtraKeys = map[string]bool{"refund_method": true, "manual_payout": true}

// trimClientRefundExtra 按白名单裁掉客户端退款记录 extra 里的其它键；裁完是空的就整个去掉。
func trimClientRefundExtra(info *payment.RefundInfo) {
	if info == nil || info.Extra == nil {
		return
	}
	for k := range info.Extra.GetFields() {
		if !clientRefundExtraKeys[k] {
			delete(info.Extra.Fields, k)
		}
	}
	if len(info.Extra.GetFields()) == 0 {
		info.Extra = nil
	}
}
