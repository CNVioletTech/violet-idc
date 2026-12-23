package payment_service

// 退款通过以后还要管理员自己处理的事（下面叫「提示」）。
//
// 有些事系统不会替管理员做：渠道没有退款接口，钱要自己打。以前退款单直接显示「已完成」，没人知道还差这一步。
// 现在同一条提示给四个地方：审批接口的回包、退款单 extra.notices（退款列表 / 详情）、审批中心的详情和审批结果、运营提醒。
// 审批之前也能看到：还没处理的退款单按「现在通过会怎样」预告，见 RefundNotices。

import (
	"context"
	"maps"
	"slices"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"google.golang.org/protobuf/types/known/structpb"
)

// NoticeManualPayout 渠道不会自动打款，钱要管理员自己打给客户（vars：channel 渠道名、method 渠道代码、amount 金额）。
const NoticeManualPayout = "manual_payout"

// NoticeBalanceUnsure 查不到当初扣的是赠送还是现金，先整笔退到了不能提现的余额，要管理员核对（vars：amount）。
const NoticeBalanceUnsure = "balance_unsure"

// RefundNotice 一条提示。Key 给前端认，Message 是按请求语言拼好的话，Vars 是拼话用的值。
// 文案在 pkg/i18n/locales 的 refund.notice.<key>。
type RefundNotice struct {
	Key     string            `json:"key"`
	Message string            `json:"message,omitempty"`
	Vars    map[string]string `json:"vars,omitempty"`
	// 还没审批的预告，和通过以后说的话不一样时，用这条文案；Key 不变，前端照样认
	pendingText string
}

func withMessages(lang string, ns []RefundNotice) []RefundNotice {
	for i := range ns {
		text := ns[i].Key
		if ns[i].pendingText != "" {
			text = ns[i].pendingText
		}
		ns[i].Message = i18n.T(lang, "refund.notice."+text, localVars(lang, ns[i].Vars))
	}
	return ns
}

// localVars 把值里系统自己拼的中文换成请求语言的，不然英文提示会中英混着：渠道名（插件标题只有中文）、付款清单里的
// 「账单」「自动续费」和顿号。外部插件的标题没有译名，照旧。返回新的一份，原来的还要存库、回给前端。
func localVars(lang string, vars map[string]string) map[string]string {
	out := maps.Clone(vars)
	if key := "pay_method." + vars["method"]; i18n.T(lang, key, nil) != key {
		out["channel"] = i18n.T(lang, key, nil)
	}
	if vars["orders"] != "" {
		part := func(k string) string { return i18n.T(lang, "refund.notice.part_"+k, nil) }
		out["orders"] = strings.NewReplacer("账单", part("invoice"), "自动续费", part("auto_renew"), "、", part("sep")).Replace(vars["orders"])
	}
	return out
}

func hasNotice(ns []RefundNotice, key string) bool {
	for _, n := range ns {
		if n.Key == key {
			return true
		}
	}
	return false
}

func joinMessages(ns []RefundNotice) string {
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, n.Message)
	}
	return strings.Join(out, "\n")
}

// refundDoc 算提示要用到的退款单信息。
type refundDoc struct {
	refundNo, amount, method   string
	status                     int16
	payType, payMethod, payNo  string
	orderNo                    string
	orderID                    int64 // 退的钱算进了这张订单；不是订单、或没算进订单的收款是 0
	clearsPayment              bool  // 退完这笔，这张支付单就退完了
	manualDone, balanceUnsure  bool
	storedNotices, gatewayRfID string
}

func loadRefundDoc(ctx context.Context, refundID int64) (*refundDoc, error) {
	d := &refundDoc{}
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT r.refund_no, r.amount::numeric::text, r.status, COALESCE(NULLIF(r.extra->>'refund_method', ''), r.remark, ''),
		       COALESCE(p.type, ''), COALESCE(p.payment_method, ''), COALESCE(p.payment_no, ''), COALESCE(o.order_no, ''),
		       COALESCE((r.extra->>'manual_payout')::boolean, false), COALESCE((r.extra->>$3)::boolean, false), COALESCE((r.extra->'notices')::text, ''),
		       COALESCE(r.gateway_refund_id, ''),
		       CASE WHEN COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of' THEN 0 ELSE COALESCE(o.id, 0) END,
		       COALESCE((SELECT SUM(x.amount) FROM refunds x WHERE x.payment_id = r.payment_id AND x.status = $2 AND x.id <> r.id), 0) + r.amount >= COALESCE(p.amount, 0)
		  FROM refunds r LEFT JOIN payments p ON p.id = r.payment_id
		  LEFT JOIN orders o ON p.related_type = 'order' AND o.id = p.related_id
		 WHERE r.id = $1`, refundID, refundStatusSuccessValue, repo.RefundExtraBalanceUnsure).
		Scan(&d.refundNo, &d.amount, &d.status, &d.method, &d.payType, &d.payMethod, &d.payNo, &d.orderNo,
			&d.manualDone, &d.balanceUnsure, &d.storedNotices, &d.gatewayRfID, &d.orderID, &d.clearsPayment)
	return d, err
}

func (d *refundDoc) manualNotice() RefundNotice {
	return RefundNotice{Key: NoticeManualPayout, Vars: map[string]string{
		"channel": service_instance_service.PayMethodName(d.payMethod), "method": d.payMethod, "amount": money.Normalize(d.amount)}}
}

// RefundNotices 一张退款单的提示：通过了的给通过时记下的，还没处理的按「现在通过会怎样」预告，驳回的没有。
func RefundNotices(ctx context.Context, lang string, refundID int64) []RefundNotice {
	d, err := loadRefundDoc(ctx, refundID)
	if err != nil {
		hlog.CtxWarnf(ctx, "refund %d: 读提示失败: %v", refundID, err)
		return nil
	}
	var ns []RefundNotice
	switch d.status {
	case refundStatusSuccessValue:
		ns = decodeNotices(d.storedNotices)
		if !hasNotice(ns, NoticeManualPayout) && manualPayoutID(d.gatewayRfID) {
			ns = append(ns, d.manualNotice()) // 加这条提示以前就通过了的老单
		}
	case refundStatusRejected:
	default:
		if repo.RefundNeedsManualPayout(d.payType, d.payMethod, d.method) {
			n := d.manualNotice()
			n.pendingText = "manual_payout_pending" // 还没审就说「请你自己打款」，有人会当场去打、审完再打一次
			ns = append(ns, n)
		}
		if d.orderID > 0 {
			p, err := planOrderRefund(ctx, globals.DB.Pool, d.orderID, money.Parse(d.amount), false)
			switch {
			case err != nil:
				hlog.CtxWarnf(ctx, "refund %d: 预告订单和机器会怎样失败: %v", refundID, err)
			case !p.full && d.clearsPayment:
				ns = append(ns, p.partialNotice())
			default:
				ns = append(ns, p.notices...)
			}
		}
	}
	return withMessages(lang, ns)
}

func decodeNotices(raw string) []RefundNotice {
	var ns []RefundNotice
	if raw != "" {
		_ = sonic.UnmarshalString(raw, &ns)
	}
	return ns
}

// manualPayoutID 渠道退款号带这几个前缀的，是只登记、没打款的退款（老单没有 extra.manual_payout，按它认）。
func manualPayoutID(gatewayRefundID string) bool {
	for _, p := range []string{"offline-", "usdt-", "epay-"} {
		if strings.HasPrefix(gatewayRefundID, p) {
			return true
		}
	}
	return false
}

// settleRefundNotices 退款通过以后收尾：把提示记到退款单上，并给管理员发一条运营提醒。没有提示就什么也不做。
// 钱已经退了，这里失败只记日志。
// kept 是订单、机器那边的提示（applyRefundSideEffects 返回的）。
func settleRefundNotices(ctx context.Context, lang string, refundID int64, kept []RefundNotice) []RefundNotice {
	d, err := loadRefundDoc(ctx, refundID)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] refund %d: 退款已通过，读退款单失败，提示没发出去: %v", refundID, err)
		return nil
	}
	var ns []RefundNotice
	if d.manualDone {
		ns = append(ns, d.manualNotice())
	}
	if d.balanceUnsure {
		ns = append(ns, RefundNotice{Key: NoticeBalanceUnsure, Vars: map[string]string{"amount": money.Normalize(d.amount)}})
	}
	ns = append(ns, kept...)
	if len(ns) == 0 {
		return nil
	}
	raw, _ := sonic.MarshalString(ns)
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE refunds SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('notices', $2::jsonb) WHERE id = $1`, refundID, raw); err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] refund %d: 提示没记到退款单上: %v；%s", refundID, err, raw)
	}
	if slices.ContainsFunc(ns, func(n RefundNotice) bool { return !quietNotices[n.Key] }) {
		notifyRefundNeedsAction(ctx, d, joinMessages(withMessages(i18n.Default, ns)))
	}
	return withMessages(lang, ns)
}

// notifyRefundNeedsAction 退款通过了、还有事要管理员做的运营提醒。沿用「收款待核对」那个事件（pay.duplicate），不另加事件。
func notifyRefundNeedsAction(ctx context.Context, d *refundDoc, detail string) {
	amount := money.Normalize(d.amount)
	about := "支付单 " + d.payNo
	if d.orderNo != "" {
		about = "订单 " + d.orderNo + "，" + about
	}
	detail = "退款单 " + d.refundNo + "（" + about + "，" + amount + "）已经通过，还有事要你处理：\n" + detail
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate,
		"退款要你处理：退款单 "+d.refundNo+"（"+amount+"）", detail,
		map[string]string{"order_no": d.orderNo, "payment_no": d.payNo, "amount": amount, "pay_method": d.payMethod, "detail": detail})
}

// fillRefundNotices 退款列表 / 详情：extra.manual_payout 补上老单的，extra.notices 补上请求语言的话。
func fillRefundNotices(lang string, info *payment.RefundInfo, row *entity.Refund) {
	if info == nil || row == nil {
		return
	}
	if row.Status == refundStatusSuccessValue && manualPayoutID(string(row.GatewayRefundId)) {
		setExtra(&info.Extra, "manual_payout", true)
	}
	if ex, ok := row.Extra.(map[string]any); ok && ex["notices"] != nil {
		raw, _ := sonic.MarshalString(ex["notices"])
		setExtra(&info.Extra, "notices", noticesAsAny(withMessages(lang, decodeNotices(raw))))
	}
}

func noticesAsAny(ns []RefundNotice) []any {
	raw, _ := sonic.Marshal(ns)
	var out []any
	_ = sonic.Unmarshal(raw, &out)
	return out
}

func setExtra(ex **structpb.Struct, key string, val any) {
	v, err := structpb.NewValue(val)
	if err != nil {
		return
	}
	if *ex == nil {
		*ex = &structpb.Struct{}
	}
	if (*ex).Fields == nil {
		(*ex).Fields = map[string]*structpb.Value{}
	}
	(*ex).Fields[key] = v
}
