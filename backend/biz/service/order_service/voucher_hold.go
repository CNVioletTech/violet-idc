package order_service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/structpb"
)

// 传过付款凭证的对公转账 / USDT 订单，过了付款时限先留着等财务确认（pay-17，规矩见 repo.VoucherHoldDays）。
//
// 提前放开的办法：财务在审批中心驳回（支付单关掉，下一轮超时任务就取消订单）、客户或管理员取消订单；
// 财务确认到账的照常入账开通。一直没人处理的，过了上限由超时任务取消，冻结的余额退回、优惠券可以再用。

// orderVoucherHeld 这张订单现在是不是在等财务确认。查不出来按「是」算：这一轮先不取消，下一轮再看。
func orderVoucherHeld(ctx context.Context, orderID int64) bool {
	var held bool
	err := globals.DB.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.id = $1 AND o.status = 0 AND `+
		repo.VoucherHeldOrderSQL("o")+`)`, orderID).Scan(&held)
	if err != nil {
		hlog.CtxWarnf(ctx, "CancelExpiredOrders: order_id=%d 查付款凭证失败，这一轮先不取消: %v", orderID, err)
		return true
	}
	return held
}

// VoucherHoldUntil 传过凭证的待支付订单最多留到什么时候；没在等的（没传凭证、已付、已过上限）不在结果里。
func VoucherHoldUntil(ctx context.Context, orderIDs []int64) map[int64]time.Time {
	out := map[int64]time.Time{}
	if len(orderIDs) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT o.id, o.expires_at + make_interval(days => $2::int) FROM orders o
		WHERE o.id = ANY($1) AND o.status = 0 AND `+repo.VoucherHeldOrderSQL("o"), orderIDs, repo.VoucherHoldDays)
	if err != nil {
		hlog.CtxWarnf(ctx, "VoucherHoldUntil failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var at time.Time
		if rows.Scan(&id, &at) == nil {
			out[id] = at
		}
	}
	return out
}

// applyVoucherHold 待支付订单在等财务确认凭证的，extra.voucher_hold_until 带上最多留到什么时候（前端别再按 expires_at 显示「已超时」）。
func applyVoucherHold(ctx context.Context, infos []*order.OrderInfo) {
	var ids []int64
	for _, i := range infos {
		if i != nil && i.Id > 0 && i.Status == int32(orderStatusPending) {
			ids = append(ids, i.Id)
		}
	}
	until := VoucherHoldUntil(ctx, ids)
	for _, i := range infos {
		if i == nil {
			continue
		}
		at, ok := until[i.Id]
		if !ok {
			continue
		}
		if i.Extra == nil {
			i.Extra = &structpb.Struct{}
		}
		if i.Extra.Fields == nil {
			i.Extra.Fields = map[string]*structpb.Value{}
		}
		i.Extra.Fields["voucher_hold_until"] = structpb.NewStringValue(at.Local().Format(time.RFC3339))
	}
}

// voucherPayment 一张等确认的支付单，发提醒用。
type voucherPayment struct {
	orderID                     int64
	orderNo, no, method, amount string
	until                       time.Time
}

func voucherPayments(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, orderIDs []int64) []voucherPayment {
	rows, err := q.Query(ctx, `SELECT o.id, o.order_no, p.payment_no, p.payment_method, p.amount::numeric(20,2)::text,
		       COALESCE(o.expires_at, NOW()) + make_interval(days => $2::int)
		FROM payments p JOIN orders o ON o.id = p.related_id
		WHERE p.related_type = 'order' AND p.related_id = ANY($1) AND p.status = 0 AND `+repo.VoucherWaitingPaymentSQL("p")+`
		ORDER BY p.id`, orderIDs, repo.VoucherHoldDays)
	if err != nil {
		hlog.CtxWarnf(ctx, "voucherPayments failed: %v", err)
		return nil
	}
	defer rows.Close()
	var out []voucherPayment
	for rows.Next() {
		var v voucherPayment
		if rows.Scan(&v.orderID, &v.orderNo, &v.no, &v.method, &v.amount, &v.until) == nil {
			out = append(out, v)
		}
	}
	return out
}

func voucherMethodName(method string) string {
	if method == "usdt" {
		return "USDT"
	}
	return "对公转账"
}

// noticeVoucherWaiting 过了付款时限、因为传过凭证还留着的订单：提醒管理员去核对（每张支付单一次）。
func noticeVoucherWaiting(ctx context.Context, orderID int64) {
	for _, v := range voucherPayments(ctx, globals.DB.Pool, []int64{orderID}) {
		if !alert.Dedup(ctx, "pay_voucher_wait:"+v.no, (repo.VoucherHoldDays+1)*24*time.Hour) {
			continue
		}
		detail := fmt.Sprintf("订单 %s 的付款时限已过，但它的%s支付单 %s（%s）已经提交了付款凭证或正在审核，所以先不取消，最多留到 %s。",
			v.orderNo, voucherMethodName(v.method), v.no, v.amount, v.until.Local().Format("2006-01-02 15:04"))
		notifyVoucher(ctx, v, "收款待确认：订单 "+v.orderNo+" 已过付款时限，付款凭证还没审", detail,
			"请到「审批中心 → 线下入款」核对：钱到了就通过，没到就驳回（驳回后订单会自动取消）。到时还没处理，订单会自动取消。")
	}
}

// noticeVoucherGaveUp 等到上限还没人处理、已经自动取消的订单：提醒管理员核对钱到了没有。
func noticeVoucherGaveUp(ctx context.Context, list []voucherPayment) {
	for _, v := range list {
		detail := fmt.Sprintf("订单 %s 的%s支付单 %s（%s）提交过付款凭证，过了付款时限又等了 %s 天还没有确认，订单已自动取消，这张支付单已关闭，订单上冻结的余额已退回。",
			v.orderNo, voucherMethodName(v.method), v.no, v.amount, strconv.Itoa(repo.VoucherHoldDays))
		notifyVoucher(ctx, v, "收款待核对：订单 "+v.orderNo+" 传过付款凭证，一直没确认，已自动取消", detail, voucherCheckAdvice)
	}
}

// noticeVoucherCancelled 客户或管理员自己取消了传过凭证、还没确认的订单：钱可能已经转出来了，而支付单一关，
// 「线下入款」里就没有这一笔了，所以提醒管理员去核对。
func noticeVoucherCancelled(ctx context.Context, list []voucherPayment, byAdmin bool) {
	who, tail := "客户", "已被客户取消"
	if byAdmin {
		who, tail = "管理员", "已在后台取消"
	}
	for _, v := range list {
		detail := fmt.Sprintf("%s取消了订单 %s。对应的%s支付单 %s（%s）提交过付款凭证、还没确认，已一起关闭，订单上冻结的余额已退回。",
			who, v.orderNo, voucherMethodName(v.method), v.no, v.amount)
		notifyVoucher(ctx, v, "收款待核对：订单 "+v.orderNo+" 提交过付款凭证，"+tail, detail, voucherCheckAdvice)
	}
}

// voucherCheckAdvice 传过凭证的订单没等到确认就关掉了，管理员该怎么核对。
const voucherCheckAdvice = "请核对这笔钱到了没有：到了的话，在后台「支付记录」里对这张支付单点「确认收款」，会记成「没算进订单」，再点「退回多收的钱」退给客户。"

func notifyVoucher(ctx context.Context, v voucherPayment, subject, detail, advice string) {
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate, subject, detail+"\n"+advice,
		map[string]string{"order_no": v.orderNo, "payment_no": v.no, "pay_method": v.method, "amount": v.amount, "detail": detail})
}
