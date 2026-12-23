package payment_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/payment"
)

// 与 pkg/copy 的时间转换保持同一格式，避免同一个响应里两种时间写法
const refundTimeLayout = "2006-01-02 15:04:05"

// refunds.status 的「已驳回」。repo 里的同名常量没导出，这里按同一份枚举
// （0待审核 1已批准 2处理中 3已完成 4已拒绝，见 repo/payment_repo.go）取值
const refundStatusRejected int16 = 4

// enrichRefundInfos 回填 utils.ArrCopyPtr 拷不过去的退款字段。
//
// amount→refund_amount、completed_at→refunded_at 两对名字不同，泛型拷贝按字段名
// 配对时直接丢弃。实测库里 amount=33.4400 而接口返回 refund_amount=""：
// 退款列表的「退款金额」列恒为空，管理端和用户端都看不到退了多少钱。
func enrichRefundInfos(lang string, infos []*payment.RefundInfo, rows []entity.Refund) {
	if len(infos) != len(rows) {
		return
	}
	for i, info := range infos {
		enrichRefundInfo(info, &rows[i])
		fillRefundNotices(lang, info, &rows[i])
	}
}

func enrichRefundInfo(info *payment.RefundInfo, row *entity.Refund) {
	if info == nil || row == nil {
		return
	}
	if info.RefundAmount == "" {
		info.RefundAmount = row.Amount
	}
	if info.RefundedAt == "" {
		if t := row.CompletedAt.ToTime(); !t.IsZero() {
			info.RefundedAt = t.Format(refundTimeLayout)
		}
	}
	// refunds 表没有 reject_reason 列：驳回时 AdminRejectRefund 把理由写进 remark
	// （见 repo.PaymentRepoImpl.AdminRejectRefund 的 Set("remark", rejectReason)）。
	// 前端退款列表有一列专门读 reject_reason，不搬这一下就恒为空 ——
	// 用户看不到自己的退款为什么被驳回。只在「已驳回」状态下搬，
	// 因为通过审批时 remark 存的是审批备注，不是驳回理由。
	if info.RejectReason == "" && row.Status == refundStatusRejected {
		info.RejectReason = string(row.Remark)
	}
	// 退款方式（original 原路退回 / balance 退到余额）：申请时另存在 extra.refund_method，
	// 审批 / 驳回不会动它。这个字段上线之前的老退款单只在 remark 里有，而且审批或驳回后就被
	// 备注覆盖了：还没处理的老单从 remark 取，已处理的老单取不到、留空（不回填）。
	if info.RefundMethod == "" {
		info.RefundMethod = refundMethodFromRow(row)
	}
}

// refunds.status 0 待审核 / 1 已批准 / 2 处理中：还没被审批备注覆盖
const (
	refundStatusPendingValue    int16 = 0
	refundStatusProcessingValue int16 = 2
)

func refundMethodFromRow(row *entity.Refund) string {
	if m, ok := row.Extra.(map[string]any); ok {
		if s, ok := m["refund_method"].(string); ok && s != "" {
			return s
		}
	}
	if row.Status >= refundStatusPendingValue && row.Status <= refundStatusProcessingValue {
		switch r := string(row.Remark); r {
		case "original", "balance":
			return r
		}
	}
	return ""
}

// fillPaymentRelatedOne 把 related_type/related_id 这一对「多态外键」摊平成
// order_id / invoice_id。
//
// 实体只有 related_type + related_id，proto 却分成了两个具体字段，名字对不上，
// 泛型拷贝一个都填不了。实测库里 related_type='order'、related_id=52，
// 接口返回 order_id=0 —— 支付列表点不进对应订单。
// 列表与详情都经 enrichPaymentInfo 逐条调用，不再单独提供切片版本。
func fillPaymentRelatedOne(info *payment.PaymentInfo, row *entity.Payment) {
	if info == nil || row == nil {
		return
	}
	id := int64(row.RelatedId)
	if id == 0 {
		return
	}
	switch string(row.RelatedType) {
	case "order":
		if info.OrderId == 0 {
			info.OrderId = id
		}
	case "invoice":
		if info.InvoiceId == 0 {
			info.InvoiceId = id
		}
	}
}
