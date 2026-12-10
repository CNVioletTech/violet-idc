package payment_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/payment"

	"github.com/bytedance/sonic"
)

// enrichPaymentInfos 回填按字段名拷贝拿不到的项：
//   - PayMethod：实体列名 payment_method，与 proto 的 pay_method 不同名；
//   - VoucherUrl：线下渠道用户上传的付款凭证，存在 callback_data.voucher_url。
//
// 列表/详情接口共用，避免管理端"支付方式为空、看不到凭证"。
func enrichPaymentInfos(infos []*payment.PaymentInfo, rows []entity.Payment) {
	byNo := make(map[string]*entity.Payment, len(rows))
	for i := range rows {
		byNo[rows[i].PaymentNo] = &rows[i]
	}
	for _, info := range infos {
		row, ok := byNo[info.PaymentNo]
		if !ok {
			continue
		}
		enrichPaymentInfo(info, row)
	}
}

func enrichPaymentInfo(info *payment.PaymentInfo, row *entity.Payment) {
	if info == nil || row == nil {
		return
	}
	fillPaymentRelatedOne(info, row)
	if info.PayMethod == "" {
		info.PayMethod = row.PaymentMethod
	}
	if info.ThirdPartyNo == "" {
		info.ThirdPartyNo = string(row.GatewayTransactionId)
	}
	info.RejectReason = rejectReasonOf(row)
	if row.CallbackData == nil {
		return
	}
	raw, err := sonic.Marshal(row.CallbackData)
	if err != nil {
		return
	}
	var cb struct {
		VoucherURL string `json:"voucher_url"`
	}
	if sonic.Unmarshal(raw, &cb) == nil {
		info.VoucherUrl = cb.VoucherURL
	}
}

// paymentStatusClosedValue payments.status = 3 已关闭（口径见 repo/payment_repo.go）
const paymentStatusClosedValue int16 = 3

// rejectReasonOf 线下入款被驳回的原因（给客户看）：只有已关闭、而且是被驳回关掉的支付单才有。
// 原因存在 extra.reject_reason（order_service.ClosePendingPayment 写的，只有驳回原因本身，
// 不带操作人）；超时关闭、随订单取消关掉的没有这一项，为空。万一关掉以后又到账了（USDT 监听回调），
// 支付单已不是「已关闭」，也不再显示。
func rejectReasonOf(row *entity.Payment) string {
	if row == nil || row.Status != paymentStatusClosedValue {
		return ""
	}
	if m, ok := row.Extra.(map[string]any); ok {
		if s, ok := m["reject_reason"].(string); ok {
			return s
		}
	}
	return ""
}
