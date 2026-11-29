package notify_service

import (
	"context"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/money"
)

// 业务侧触发点（订单/开通/工单/实名）的通知构造。
//
// 与 billing_notices.go 一样：文案走 pkg/i18n/locales 的 notice.* 键、按租户语言渲染，
// 后台若为该事件配了邮件/短信模板则由 Dispatch 覆盖外发内容，站内信始终用这里的文案。
// 所有函数都 SkipNoRcp：这些事件没有联系方式就是没有，不值得每次记一条失败。

// build 组装一条业务通知。
func build(ctx context.Context, tenantID int64, event, key string, vars map[string]string) *Notice {
	lang := localeOfTenant(ctx, tenantID)
	return &Notice{
		TenantID:  tenantID,
		Event:     event,
		Subject:   i18n.T(lang, "notice."+key+".subject", vars),
		Content:   i18n.T(lang, "notice."+key+".content", vars),
		Vars:      vars,
		SkipNoRcp: true,
	}
}

// payMethodLabels 支付方式展示名。
var payMethodLabels = map[string]string{
	"balance": "余额支付", "alipay": "支付宝", "wechat": "微信支付", "wechatpay": "微信支付",
	"credit": "信用额度", "offline": "线下转账", "manual": "人工确认",
}

// NotifyOrderCreated 新订单已创建（客户收到付款提醒；运营渠道收到"有客户下单"）。
// 下单主流程不等它：邮件/企微发送可能要几秒，别拖住下单接口。
func NotifyOrderCreated(ctx context.Context, ord *entity.Order) {
	if ord == nil || ord.TenantId <= 0 {
		return
	}
	amount := fmtAmount(money.Normalize(ord.PayableAmount))
	expires := ""
	if t := time.Time(ord.ExpiresAt); !t.IsZero() {
		expires = t.Local().Format("2006-01-02 15:04")
	}
	bg := context.WithoutCancel(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("notify: order.created panic: %v", r)
			}
		}()
		Dispatch(bg, build(bg, ord.TenantId, EventOrderCreated, "order_created", map[string]string{
			"order_no": ord.OrderNo, "amount": amount, "expires_at": expires,
		}))
	}()
}

// NotifyOrderPaid 订单支付成功。
func NotifyOrderPaid(ctx context.Context, ord *entity.Order, payMethod string) {
	if ord == nil || ord.TenantId <= 0 {
		return
	}
	pm := payMethodLabels[strings.ToLower(strings.TrimSpace(payMethod))]
	if pm == "" {
		pm = payMethod
	}
	amount := money.Normalize(ord.PaidAmount)
	if amount == "" || amount == "0" || amount == "0.00" {
		amount = money.Normalize(ord.PayableAmount)
	}
	Dispatch(ctx, build(ctx, ord.TenantId, EventOrderPaid, "order_paid", map[string]string{
		"order_no": ord.OrderNo, "amount": fmtAmount(amount), "pay_method": pm,
	}))
}

// changeTypeLabels 变配类型展示名。
var changeTypeLabels = map[string]string{"upgrade": "升配", "downgrade": "降配"}

// NotifyServiceChanged 实例开通/续费/变配完成（changeType: purchase/renew/upgrade/downgrade）。
func NotifyServiceChanged(ctx context.Context, si *entity.ServiceInstance, orderNo, changeType string) {
	if si == nil || si.TenantId <= 0 {
		return
	}
	expires := ""
	if t := time.Time(si.ExpiresAt); !t.IsZero() {
		expires = t.Local().Format("2006-01-02 15:04:05")
	}
	vars := map[string]string{
		"name": si.Name, "identifier": string(si.Identifier),
		"expires_at": expires, "order_no": orderNo,
	}
	switch changeType {
	case "renew":
		Dispatch(ctx, build(ctx, si.TenantId, EventServiceRenewed, "service_renewed", vars))
	case "upgrade", "downgrade":
		vars["change_type"] = changeTypeLabels[changeType]
		Dispatch(ctx, build(ctx, si.TenantId, EventServiceUpgraded, "service_upgraded", vars))
	default:
		Dispatch(ctx, build(ctx, si.TenantId, EventServiceActivated, "service_activated", vars))
	}
}

// NotifyTicketReplied 管理端回复了工单。
func NotifyTicketReplied(ctx context.Context, t *entity.Ticket, replier string) {
	if t == nil || t.TenantId <= 0 {
		return
	}
	if strings.TrimSpace(replier) == "" {
		replier = "客服"
	}
	Dispatch(ctx, build(ctx, t.TenantId, EventTicketReplied, "ticket_replied", map[string]string{
		"ticket_no": t.TicketNo, "title": t.Title, "replier": replier,
	}))
}

// NotifyRealNameReviewed 实名人工审核结果。
func NotifyRealNameReviewed(ctx context.Context, tenantID int64, approved bool, reason string) {
	if tenantID <= 0 {
		return
	}
	if approved {
		Dispatch(ctx, build(ctx, tenantID, EventRealNameApproved, "realname_approved", map[string]string{}))
		return
	}
	Dispatch(ctx, build(ctx, tenantID, EventRealNameRejected, "realname_rejected", map[string]string{
		"reason": strings.TrimSpace(reason),
	}))
}
