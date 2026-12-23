package repo

import "strconv"

// VoucherHoldDays 客户传过付款凭证（或审批中心已经开始审）的对公转账 / USDT 订单，过了付款时限以后最多再等财务几天（pay-17）。
//
// 这类单没有网关可以查「付没付」，到时限直接取消的话，客户的钱可能已经转出来了。但也不能一直等：订单挂着，
// 冻结的余额、用着的优惠券就一直占着，所以有上限。从订单的付款时限算起（不从传凭证的时间算，重新传一次不会往后推）。
// 天数和线下充值单的出厂值一样；那边的设置项填 0 是「不自动关」，这里不能不限，所以不跟着它走。
const VoucherHoldDays = 7

// VoucherHeldOrderSQL 「这张待支付订单在等财务确认、先不能取消」的条件，o 是 orders 表在外层语句里的名字。
// 只看付款时限和名下的待支付单，订单是不是待支付（status = 0）由外层自己判。
//
// 超时取消（order_service.CancelExpiredOrders）和优惠券占用（coupon_policy）必须用同一句：订单还留着、
// 券却被当成没人用，别的单拿去核销了，财务确认时这笔钱反而算不进订单。
func VoucherHeldOrderSQL(o string) string {
	return `(` + o + `.expires_at > NOW() - interval '` + strconv.Itoa(VoucherHoldDays) + ` days'
	  AND EXISTS (SELECT 1 FROM payments hp WHERE hp.related_type = 'order' AND hp.related_id = ` + o + `.id
	                AND hp.status = 0 AND ` + VoucherWaitingPaymentSQL("hp") + `))`
}

// VoucherWaitingPaymentSQL 「没有网关可查、客户已经传了凭证或审批中心已经开始审」的支付单，p 是 payments 表的名字。
func VoucherWaitingPaymentSQL(p string) string {
	return `(` + p + `.payment_method IN ('offline', 'usdt')
	  AND (COALESCE(` + p + `.callback_data->>'voucher_url', '') <> ''
	       OR EXISTS (SELECT 1 FROM approval_progress hap WHERE hap.biz_type = 'offline_payment' AND hap.biz_id = ` + p + `.id)))`
}
