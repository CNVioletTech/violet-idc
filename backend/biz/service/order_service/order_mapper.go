package order_service

import (
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"google.golang.org/protobuf/types/known/structpb"
)

// orderTypeCode 是 orderTypeName 的反查：entity 的 type 字符串 → proto 的 int32。
// 反查而不是再写一张表，是为了让映射只有一份定义、两边不会漂移
// （payment_service.transactionTypeCode 用的是同一手法）。
func orderTypeCode(name string) int32 {
	for t := int32(1); t <= orderTypeAddon; t++ {
		if n, ok := orderTypeName(t); ok && n == name {
			return t
		}
	}
	return 0
}

// fillOrderInfo 回填 utils.Copy 拷不过去的订单字段。
//
//   - type→order_type：名字不同且 entity 是字符串、proto 是 int32 枚举，
//     泛型拷贝直接丢弃，实测库里 type='new' 而接口返回 order_type=0，
//     订单列表的「类型」列对每一行都显示不出来；
//   - total_amount→original_amount：同样名字不同，库里 208.40 而接口返回空串，
//     订单详情的「原价」恒为空，用户看不出优惠前的金额。
//
// completed_at / domain_id 等 proto 上也有、但 orders 表根本没有对应列，
// 不在这里编造。currency 已经是 orders 的真实列（多币种），泛型拷贝直接命中。billing_type / billing_cycle / service_instance_id 则是 orders 没有、
// order_items 有，在 enrichOrderInfo 里补。
func fillOrderInfo(info *order.OrderInfo, row *entity.Order) {
	if info == nil || row == nil {
		return
	}
	info.OrderType = orderTypeCode(row.Type)
	info.OriginalAmount = row.TotalAmount
	info.Fulfillment = orderFulfillment(row.Extra)
	// 待支付截止时间：前端要画倒计时。OrderInfo 没有这一列，借 extra 带出去
	if t := time.Time(row.ExpiresAt); !t.IsZero() {
		extra := map[string]any{}
		if info.Extra != nil {
			extra = info.Extra.AsMap()
		}
		extra["expires_at"] = t.Format(time.RFC3339)
		if st, err := structpb.NewStruct(extra); err == nil {
			info.Extra = st
		}
	}
}

// orderBillingTypeCode / orderBillingCycleCode 把 order_items 的字符串列换算成
// proto 的数字枚举（billing_type: 1包周期 2按量 3一次性；billing_cycle: 1月 2季 3半年 4年）。
// 取值域与 service_instance_service / pricing_service 里的同名换算保持一致；
// 两套周期词（yearly / annually）都收录，因为出账与定价两条链路写入的词不同。
func orderBillingTypeCode(s string) int32 {
	switch s {
	case "prepaid":
		return 1
	case "postpaid":
		return 2
	case "one_time":
		return 3
	}
	return 0
}

func orderBillingCycleCode(s string) int32 {
	switch s {
	case "monthly", "1m":
		return 1
	case "quarterly", "3m":
		return 2
	case "half_yearly", "semi_annually", "6m":
		return 3
	case "yearly", "annually", "1y":
		return 4
	}
	return 0
}

// orderFulfillment 取 orders.extra.fulfillment（付款后的开通结果，见 ext_fulfillment.go）。
//
// orders.status 付了款就是「已支付」，域名注册失败退了一部分钱也还是已支付，
// 列表上看不出这单其实只开通了一半（冒烟 C-04）。只认约定的五个值，其余（含没有）回空串。
func orderFulfillment(extra any) string {
	m, ok := extra.(map[string]any)
	if !ok {
		return ""
	}
	s, _ := m["fulfillment"].(string)
	switch s {
	case FulfillProcessing, FulfillDone, FulfillPartial, FulfillFailed, FulfillSuspended:
		return s
	}
	return ""
}
