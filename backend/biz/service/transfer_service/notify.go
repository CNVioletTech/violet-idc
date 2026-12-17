package transfer_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 通知事件。一个事件只发给一方，后台「邮件模板」页可以分别改两边的文案。
// 文案走 pkg/i18n/locales 的 notice.transfer_* 键，按各自租户的语言渲染；
// 渠道只走站内信（Dispatch 恒写）+ 邮件。
const (
	EventIncoming    = "instance.transfer_incoming"   // → 接收方：有人想把实例转给你
	EventOutgoing    = "instance.transfer_outgoing"   // → 发起方：你已发起过户
	EventDoneOut     = "instance.transfer_done_out"   // → 发起方：已过户给对方
	EventDoneIn      = "instance.transfer_done_in"    // → 接收方：实例已转到你名下
	EventClosedOut   = "instance.transfer_closed_out" // → 发起方：过户没成（被拒 / 已撤回 / 超时 / 平台取消）
	EventClosedIn    = "instance.transfer_closed_in"  // → 接收方：过户已关闭
	notifyChannelSet = "email"
)

func init() {
	vars := []notify_service.VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "transfer_no", Label: "过户单号"},
		{Name: "deadline", Label: "处理截止时间"}, {Name: "expires_at", Label: "实例到期时间"},
		{Name: "renewal_price", Label: "续费价"}, {Name: "billing_cycle", Label: "计费周期"},
		{Name: "result", Label: "结果"},
	}
	reg := func(key, label, subject, body string) {
		notify_service.RegisterEvent(notify_service.EventDef{Key: key, Label: label, Category: "product", Vars: vars})
		notify_service.RegisterSeedTemplate(key, subject, body, "")
	}
	reg(EventIncoming, "实例过户-待你接受", "有人想把实例「{name}」过户给你",
		`<p>有客户想把实例「{name}」（过户单号 {transfer_no}）过户给你。</p><p>续费价 {renewal_price} 元/{billing_cycle}，到期时间 {expires_at}。</p><p>请在 {deadline} 前登录控制台，在「实例过户 › 待我接受」里接受或拒绝，逾期自动失效。</p>`)
	reg(EventOutgoing, "实例过户-已发起", "你已发起实例「{name}」的过户",
		`<p>你已发起实例「{name}」的过户，过户单号 {transfer_no}。</p><p>对方需在 {deadline} 前接受，接受前你可以随时撤回。</p>`)
	reg(EventDoneOut, "实例过户-已转出", "实例「{name}」已过户给对方",
		`<p>实例「{name}」（过户单号 {transfer_no}）已过户给对方，实例及其附加资源、自动续费设置一并转出。</p><p>你名下这台实例未支付的续费账单已作废。</p>`)
	reg(EventDoneIn, "实例过户-已转入", "实例「{name}」已过户到你的账号",
		`<p>实例「{name}」（过户单号 {transfer_no}）已过户到你的账号，到期时间 {expires_at}。</p><p>之后的续费由你的账号支付。</p>`)
	reg(EventClosedOut, "实例过户-未完成（发起方）", "实例「{name}」的过户未完成",
		`<p>实例「{name}」的过户（过户单号 {transfer_no}）未完成：{result}。</p>`)
	reg(EventClosedIn, "实例过户-已关闭（接收方）", "实例「{name}」的过户已关闭",
		`<p>实例「{name}」的过户（过户单号 {transfer_no}）已关闭：{result}。</p>`)
}

// cycleLabels 计费周期展示名。
var cycleLabels = map[string]string{
	"monthly": "月", "quarterly": "季", "semi_annually": "半年", "semiannually": "半年",
	"annually": "年", "biennially": "两年", "triennially": "三年", "hourly": "小时", "daily": "天",
}

// resultLabels 终态在通知里的说法（模板变量 {result}；站内信 / 默认邮件正文走 i18n 键）。
var resultLabels = map[string][2]string{ // [发起方, 接收方]
	entity.TransferStatusRejected:       {"对方已拒绝", "你已拒绝"},
	entity.TransferStatusCancelled:      {"你已撤回", "对方已撤回"},
	entity.TransferStatusExpired:        {"超过 72 小时没人处理，已自动失效", "超过 72 小时没人处理，已自动失效"},
	entity.TransferStatusAdminCancelled: {"已被平台取消", "已被平台取消"},
}

// resultKeys 终态对应的 i18n 键前缀（notice.<key>_out / _in）。
var resultKeys = map[string]string{
	entity.TransferStatusRejected:       "transfer_rejected",
	entity.TransferStatusCancelled:      "transfer_cancelled",
	entity.TransferStatusExpired:        "transfer_expired",
	entity.TransferStatusAdminCancelled: "transfer_revoked",
}

func baseVars(t *entity.InstanceTransfer) map[string]string {
	exp := time.Time(t.InstanceExpiresAt)
	dl := time.Time(t.ExpiresAt)
	cycle := cycleLabels[t.BillingCycle]
	if cycle == "" {
		cycle = t.BillingCycle
	}
	return map[string]string{
		"name": t.InstanceName, "transfer_no": t.TransferNo,
		"deadline": fmtTime(&dl), "expires_at": fmtTime(&exp),
		"renewal_price": money.Normalize(t.RenewalPrice), "billing_cycle": cycle,
	}
}

func send(ctx context.Context, tenantID int64, event, key string, vars map[string]string) {
	if tenantID <= 0 {
		return
	}
	bg := context.WithoutCancel(ctx)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("transfer notify %s panic: %v", event, r)
			}
		}()
		n := notify_service.BuildNotice(bg, tenantID, event, key, vars)
		n.Channels = []string{notifyChannelSet}
		notify_service.Dispatch(bg, n)
	}()
}

func notifyCreated(ctx context.Context, t *entity.InstanceTransfer) {
	vars := baseVars(t)
	send(ctx, t.ToTenantId, EventIncoming, "transfer_incoming", vars)
	send(ctx, t.FromTenantId, EventOutgoing, "transfer_outgoing", vars)
}

func notifyAccepted(ctx context.Context, t *entity.InstanceTransfer) {
	vars := baseVars(t)
	send(ctx, t.FromTenantId, EventDoneOut, "transfer_done_out", vars)
	send(ctx, t.ToTenantId, EventDoneIn, "transfer_done_in", vars)
}

func notifyClosed(ctx context.Context, t *entity.InstanceTransfer) {
	key, ok := resultKeys[t.Status]
	if !ok {
		return
	}
	labels := resultLabels[t.Status]
	out := baseVars(t)
	out["result"] = labels[0]
	in := baseVars(t)
	in["result"] = labels[1]
	send(ctx, t.FromTenantId, EventClosedOut, key+"_out", out)
	send(ctx, t.ToTenantId, EventClosedIn, key+"_in", in)
}
