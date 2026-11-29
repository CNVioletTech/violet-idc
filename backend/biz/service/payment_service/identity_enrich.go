package payment_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
)

// 管理端支付/退款/流水列表的身份富化。
//
// payments / refunds / transaction_records 三张表都只存 tenant_id，
// 租户名和归属用户不在表上，不补的话运营看到的只有 "#311"，
// 判断这笔钱是谁的必须再开一个页面查租户。
// 三个入口都走 repo.EnrichTenantIdentity：整页只多一次 SQL，与行数无关。
//
// 归属用户经 tenants.user_id 反查 —— 这三张表都没有 user_id 列。

// enrichPaymentOrderNos 补齐支付列表「关联订单号」。
//
// 本轮的「富化不一致」样本：fillPaymentRelatedOne 已把 related_id 摊平回填了
// order_id，但同一个 PaymentInfo 上的 order_no 一直没人填，前端只能拿 ID 当单号显示。
// order_id 在 payments 上、order_no 在 orders 上，走通用富化框架一次 = ANY(?) 取回。
//
// 必须在 enrichPaymentInfos（内部 fillPaymentRelatedOne 才会填好 order_id）之后调用，
// 否则 idOf 恒取到 0。整页只多一条 SQL，与行数无关。
func enrichPaymentOrderNos(ctx context.Context, infos []*payment.PaymentInfo) {
	repo.EnrichByID(ctx, infos,
		func(i *payment.PaymentInfo) int64 {
			if i == nil {
				return 0
			}
			return i.OrderId
		},
		repo.FindOrderNos,
		func(i *payment.PaymentInfo, no string) {
			i.OrderNo = no
		})
}

func enrichPaymentIdentities(ctx context.Context, infos []*payment.PaymentInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *payment.PaymentInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *payment.PaymentInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
			i.UserId = id.UserId
			i.Username = id.Username
		})
}

func enrichRefundIdentities(ctx context.Context, infos []*payment.RefundInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *payment.RefundInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *payment.RefundInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
			i.UserId = id.UserId
			i.Username = id.Username
		})
}

// enrichTransactionIdentities 只补 user_id：TransactionRecordInfo 里没有租户名/用户名字段，
// 不能为了富化去动 proto（那是前端契约）
func enrichTransactionIdentities(ctx context.Context, infos []*payment.TransactionRecordInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *payment.TransactionRecordInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *payment.TransactionRecordInfo, id repo.TenantIdentity) {
			i.UserId = id.UserId
		})
}
