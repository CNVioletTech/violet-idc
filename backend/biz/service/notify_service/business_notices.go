package notify_service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 业务侧触发点（订单/开通/工单/实名）的通知构造。
//
// 与 billing_notices.go 一样：文案走 pkg/i18n/locales 的 notice.* 键、按租户语言渲染，
// 后台若为该事件配了邮件/短信模板则由 Dispatch 覆盖外发内容，站内信始终用这里的文案。
// 所有函数都 SkipNoRcp：这些事件没有联系方式就是没有，不值得每次记一条失败。

// build 组装一条业务通知（按租户语言）。
func build(ctx context.Context, tenantID int64, event, key string, vars map[string]string) *Notice {
	return buildIn(localeOfTenant(ctx, tenantID), tenantID, event, key, vars)
}

// buildIn 同 build，语言由调用方给。
func buildIn(lang string, tenantID int64, event, key string, vars map[string]string) *Notice {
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

// orderNoticePerHour 同一客户一小时内「新订单已创建」最多外发几条（#124 plug-04）。
const orderNoticePerHour = 5

// orderNoticeSlot 占一个外发名额。ok=false 表示这一小时的名额用完了；last 表示占到的是最后一个。
// 名额各自占一小时，用缓存的「没有才写」抢，同时下很多单也不会超。缓存不可用时放行：少收付款提醒比多收几条更糟。
func orderNoticeSlot(ctx context.Context, tenantID int64) (ok, last bool) {
	cs := globals.CacheClient
	if cs == nil {
		return true, false
	}
	for i := 1; i <= orderNoticePerHour; i++ {
		got, err := cs.SetNX(ctx, fmt.Sprintf("notify:order_created:%d:%d", tenantID, i), "1", time.Hour)
		if err != nil {
			hlog.CtxWarnf(ctx, "notify: order.created limit unavailable: %v", err)
			return true, false
		}
		if got {
			return true, i == orderNoticePerHour
		}
	}
	return false, false
}

// NotifyOrderCreated 新订单已创建（客户收到付款提醒；运营渠道收到"有客户下单"）。
// 邮件、短信、公众号同一客户一小时最多 orderNoticePerHour 条：最后一条写明后面的不再逐条发，超过的只写站内信。
// 运营渠道每单都发：漏掉的话站长不知道有人下单。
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
		lang := localeOfTenant(bg, ord.TenantId)
		n := buildIn(lang, ord.TenantId, EventOrderCreated, "order_created", map[string]string{
			"order_no": ord.OrderNo, "amount": amount, "expires_at": expires,
		})
		ok, last := orderNoticeSlot(bg, ord.TenantId)
		n.SkipCustomer = !ok
		if last {
			n.Tail = i18n.T(lang, "notice.order_created.more_merged", nil)
		}
		Dispatch(bg, n)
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

// NotifyTicketReplied 管理端回复了工单。平台内部单客户看不到，不通知。
func NotifyTicketReplied(ctx context.Context, t *entity.Ticket, replier string) {
	if t == nil || t.TenantId <= 0 || repo.IsInternalTicketType(t.RelatedType) {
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

// realNameStatusLabels 手工设置实名状态后通知里的新状态（模板变量 {status}；后台出厂模板是中文，这里同为中文）。
var realNameStatusLabels = map[int16]string{0: "未实名", 1: "已实名"}

// NotifyRealNameStatusSet 管理员在后台手工设置了客户的实名状态（2.6.0.0 跟进 #10）：告诉客户新状态是什么。
// 只有已实名（1）/ 未实名（0）两种，其它值不发。
//
// 不带管理员填的原因：它是写进实名状态变更记录和操作日志的内部备注（后台弹窗写的是「会记入操作日志和变更记录」，
// 对接说明的例子是「线下核对过营业执照原件」），管理员填的时候没想过客户会看到。给客户的只有新状态和
// 「有疑问联系客服」。站内信按客户语言；邮件 / 短信走后台「通知模板」（可改）和「发送设置」（可关）。
func NotifyRealNameStatusSet(ctx context.Context, tenantID int64, status int16) {
	if _, ok := realNameStatusLabels[status]; !ok || tenantID <= 0 {
		return
	}
	if n := realNameStatusSetNotice(localeOfTenant(ctx, tenantID), tenantID, status); n != nil {
		Dispatch(ctx, n)
	}
}

// realNameStatusSetNotice 组装上面那条通知（不查库，便于单测）。站内信文案按新状态分两套（未实名时多一句「买要求实名的产品前要重新认证」）。
func realNameStatusSetNotice(lang string, tenantID int64, status int16) *Notice {
	label, ok := realNameStatusLabels[status]
	if !ok || tenantID <= 0 {
		return nil
	}
	key := "realname_set_unverified"
	if status == 1 {
		key = "realname_set_verified"
	}
	return buildIn(lang, tenantID, EventRealNameStatusSet, key, map[string]string{"status": label})
}
