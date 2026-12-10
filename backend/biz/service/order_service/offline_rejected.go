package order_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// OfflineRejected 订单最近一次线下付款被驳回（订单详情里提示客户，v26-polish A3）。
//
// 线下入款被驳回只关支付单、订单不动（仍是待支付，见 approval_service 线下入款的 execReject），
// 客户在订单详情里只看到「待支付」，不知道自己转的账被驳回了、为什么。
type OfflineRejected struct {
	PaymentID     int64  `json:"payment_id"`
	PaymentNo     string `json:"payment_no"`
	PaymentMethod string `json:"payment_method"` // offline 对公转账 / usdt
	Reason        string `json:"reason"`         // 管理员填的驳回原因本身（同支付记录的 reject_reason），不带操作人
	RejectedAt    string `json:"rejected_at"`    // 关闭时间
}

// OfflineRejectedOf 这张订单**最近的一张**支付单是被驳回关闭的线下付款单时返回它，否则 nil
// （客户之后又发起了付款、订单已经付了、从没被驳回过）。驳回的标志是 extra 里有 reject_reason
// （order_service.ClosePendingPayment 驳回时写的；超时关闭、随订单取消关闭的没有）。
func OfflineRejectedOf(ctx context.Context, orderID int64) *OfflineRejected {
	if orderID <= 0 {
		return nil
	}
	return OfflineRejectedFor(ctx, []int64{orderID})[orderID]
}

// OfflineRejectedFor 一批订单各自的 OfflineRejectedOf（订单列表用，2.6.0.0 跟进 #27）：一条 SQL，
// 每张订单取最近的一张支付单，判断口径和详情完全一样。返回的 map 里只有被驳回的订单，其余取出来是 nil。
// 查询失败只记日志、按都没有处理（提示性字段，不能因为它把整个列表打挂）。
func OfflineRejectedFor(ctx context.Context, orderIDs []int64) map[int64]*OfflineRejected {
	out := map[int64]*OfflineRejected{}
	ids := make([]int64, 0, len(orderIDs))
	for _, id := range orderIDs {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT ON (related_id)
		       related_id, id, payment_no, COALESCE(payment_method, ''), status,
		       COALESCE(extra, '{}'::jsonb) ? 'reject_reason', COALESCE(extra->>'reject_reason', ''), updated_at
		  FROM payments
		 WHERE related_type = 'order' AND related_id = ANY($1)
		 ORDER BY related_id, id DESC`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "orders %v: 读最近的支付单失败: %v", ids, err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			orderID int64
			r       OfflineRejected
			status  int16
			has     bool
			at      time.Time
		)
		if err := rows.Scan(&orderID, &r.PaymentID, &r.PaymentNo, &r.PaymentMethod, &status, &has, &r.Reason, &at); err != nil {
			hlog.CtxWarnf(ctx, "orders %v: 读最近的支付单失败: %v", ids, err)
			return map[int64]*OfflineRejected{}
		}
		if status != paymentStatusClosed || !has {
			continue
		}
		r.RejectedAt = at.Format("2006-01-02 15:04:05")
		out[orderID] = &r
	}
	if err := rows.Err(); err != nil {
		hlog.CtxWarnf(ctx, "orders %v: 读最近的支付单失败: %v", ids, err)
		return map[int64]*OfflineRejected{}
	}
	return out
}

// OrderWithRejected 订单详情 / 列表的一项：原字段平铺，另加 offline_payment_rejected（没有时为 null）。
type OrderWithRejected struct {
	*order.OrderInfo
	OfflinePaymentRejected *OfflineRejected `json:"offline_payment_rejected"`
}

// WithOfflineRejected 给订单详情加上 offline_payment_rejected（不改 proto，在回包里平铺加字段）。
func WithOfflineRejected(ctx context.Context, info *order.OrderInfo) any {
	if info == nil {
		return info
	}
	return OrderWithRejected{OrderInfo: info, OfflinePaymentRejected: OfflineRejectedOf(ctx, info.Id)}
}

// OrderListWithRejected 订单列表（2.6.0.0 跟进 #27）：list / count 两个字段和原来一样，每一项原字段平铺，
// 另加 offline_payment_rejected（同详情：对象或 null）。前端订单页不用再对每张待支付订单单独查详情。
type OrderListWithRejected struct {
	List  []OrderWithRejected `json:"list"`
	Count int64               `json:"count"`
}

// WithOfflineRejectedList 给订单列表的每一项加上 offline_payment_rejected（不改 proto，整页一条 SQL）。
func WithOfflineRejectedList(ctx context.Context, list []*order.OrderInfo, count int64) OrderListWithRejected {
	ids := make([]int64, 0, len(list))
	for _, o := range list {
		if o != nil {
			ids = append(ids, o.Id)
		}
	}
	rej := OfflineRejectedFor(ctx, ids)
	out := OrderListWithRejected{List: make([]OrderWithRejected, 0, len(list)), Count: count}
	for _, o := range list {
		if o == nil {
			continue
		}
		out.List = append(out.List, OrderWithRejected{OrderInfo: o, OfflinePaymentRejected: rej[o.Id]})
	}
	return out
}
