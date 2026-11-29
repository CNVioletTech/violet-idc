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
