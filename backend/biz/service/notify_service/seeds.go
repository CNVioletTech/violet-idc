package notify_service

import (
	"context"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

// seedTpl 系统内置模板种子。
type seedTpl struct {
	Event   string
	Subject string // 邮件主题
	Body    string // 邮件正文（HTML 片段，外层由 wrapMail 套壳）
	SMS     string // 短信参考文案（空 = 该事件不种短信模板）
}

// 邮件正文统一壳：称呼 + 正文 + 落款。运营改内容时整段都能改，这里只是出厂样子。
func wrapMail(body string) string {
	return `<p>尊敬的 {tenant_name}，您好：</p>` + body +
		`<p style="color:#888;font-size:12px;margin-top:24px">—— 本邮件由系统自动发送，请勿直接回复。</p>`
}

var seeds = []seedTpl{
	{EventVerifyCode, "【{purpose}】验证码：{code}",
		`<p>您正在进行<b>{purpose}</b>操作，验证码为：</p><p style="font-size:28px;letter-spacing:6px;font-weight:bold;color:#1681fd">{code}</p><p>验证码 {ttl_minutes} 分钟内有效，请勿泄露给他人。如非本人操作，请忽略本邮件。</p>`,
		"您的{purpose}验证码为{code}，{ttl_minutes}分钟内有效，请勿泄露。"},
	{EventServiceActivated, "产品开通成功：{name}",
		`<p>您购买的产品「{name}」已开通完成，标识 <b>{identifier}</b>，到期时间 {expires_at}。</p><p>可登录用户中心「我的产品」查看连接信息与管理操作。</p>`,
		"您购买的产品{name}已开通完成，到期时间{expires_at}，请登录用户中心查看。"},
	{EventServiceRenewed, "续费成功：{name}",
		`<p>您的产品「{name}」已续费成功，新的到期时间为 <b>{expires_at}</b>。</p><p>感谢您的支持。</p>`,
		"您的产品{name}已续费成功，新到期时间{expires_at}。"},
	{EventServiceUpgraded, "配置变更完成：{name}",
		`<p>您的产品「{name}」的配置变更（{change_type}）已完成。</p><p>如实例需要重启才能生效，请在用户中心执行。</p>`,
		"您的产品{name}的配置变更已完成。"},
	{"service.expiring", "服务到期提醒：{name} 还有 {days} 天到期",
		`<p>您的服务「{name}」将在 <b>{days}</b> 天后到期。</p><p>为避免服务中断，请及时续费；如已开启自动续费，请确保账户余额充足。</p>`,
		"您的服务{name}将在{days}天后到期，请及时续费以免服务中断。"},
	{EventServiceAutoRenewFailed, "自动续费扣款失败：{name}",
		`<p>您的服务「{name}」开启了自动续费（到期时间 {expires_at}），本次需从余额扣 <b>{renew_price}</b> 元，当前可用余额 {balance} 元，余额不足，扣款没有成功。</p><p>请尽快充值，系统会自动再试；到期后余额仍不足，服务将按欠费处理，逾期可能被暂停。</p>`,
		"您的服务{name}自动续费需{renew_price}元，余额{balance}元不足，扣款失败，请尽快充值以免到期（{expires_at}）后服务暂停。"},
	{"service.suspended", "服务已因欠费暂停",
		`<p>因账单逾期，您的服务实例 <b>#{instance_id}</b> 已被暂停。</p><p>完成欠费支付后服务将恢复；若长期未处理，资源将被释放且数据不可恢复。</p>`,
		"因账单逾期，您的服务实例#{instance_id}已被暂停，请尽快支付欠费。"},
	{"service.traffic_over", "流量超出配额提醒：{name}",
		`<p>您的实例「{name}」本周期流量已用 <b>{used} GB</b>，超出配额 {quota} GB，{action}。</p><p>如需继续使用请联系客服调整配额。</p>`,
		"您的实例{name}本周期流量已超出配额，{action}，如需调整请联系客服。"},
	{EventOrderCreated, "订单已创建：{order_no}",
		`<p>您的订单 <b>{order_no}</b> 已创建，应付金额 {amount}。</p><p>请在 {expires_at} 前完成支付，逾期订单将自动取消。</p>`,
		"您的订单{order_no}已创建，应付{amount}，请在{expires_at}前完成支付。"},
	{EventOrderPaid, "订单支付成功：{order_no}",
		`<p>您的订单 <b>{order_no}</b> 已支付成功，金额 {amount} 元（{pay_method}）。</p><p>系统正在为您处理后续开通，完成后将另行通知。</p>`,
		"您的订单{order_no}已支付成功，金额{amount}元。"},
	{"invoice.generated", "新账单已生成：{invoice_no}",
		`<p>您有一张新账单 <b>{invoice_no}</b>，应付金额 {amount} 元。</p><p>可在用户中心「我的账单」查看明细并完成支付。</p>`,
		"您有一张新账单{invoice_no}，应付金额{amount}元，请及时支付。"},
	{"invoice.overdue", "账单逾期提醒：{invoice_no}",
		`<p>您的账单 <b>{invoice_no}</b> 已逾期未支付。</p><p>请尽快完成支付，逾期过久服务将被暂停并可能被释放。</p>`,
		"您的账单{invoice_no}已逾期未支付，请尽快处理以免服务暂停。"},
	{EventTicketReplied, "工单有新回复：{title}",
		`<p>您的工单 <b>{ticket_no}</b>「{title}」有来自 {replier} 的新回复。</p><p>请登录用户中心「我的工单」查看。</p>`,
		"您的工单{ticket_no}有新回复，请登录用户中心查看。"},
	{"account.low_balance", "账户余额不足提醒",
		`<p>您的账户可用余额为 <b>{balance}</b> 元，已低于预警阈值。</p><p>余额不足可能导致服务到期无法自动续费或按量计费扣款失败，请及时充值。</p>`,
		"您的账户余额为{balance}元，已低于预警阈值，请及时充值。"},
	{EventRealNameApproved, "实名认证已通过",
		`<p>您提交的实名认证资料已审核通过，现在可以正常购买和使用全部产品。</p>`,
		"您的实名认证已审核通过。"},
	{EventRealNameRejected, "实名认证未通过",
		`<p>很抱歉，您提交的实名认证资料未通过审核。</p><p>原因：<b>{reason}</b></p><p>请根据以上原因修改资料后重新提交。</p>`,
		"您的实名认证未通过审核，原因：{reason}，请修改后重新提交。"},
	{EventRealNameStatusSet, "实名状态已更新：{status}",
		`<p>您账户的实名状态已由平台设置为「<b>{status}</b>」。</p><p>如有疑问，请联系客服。</p>`,
		"您账户的实名状态已由平台设置为{status}，如有疑问请联系客服。"},
	{"status.incident", "服务状态通知：{title}",
		`<p>{detail}</p><p>最新进展请查看服务状态页。</p>`, ""},
	{"insight.idle", "优化建议：{title}", `<p>{detail}</p>`, ""},
	{"insight.downsize", "优化建议：{title}", `<p>{detail}</p>`, ""},
	{"insight.upsize", "优化建议：{title}", `<p>{detail}</p>`, ""},
	{"insight.traffic", "优化建议：{title}", `<p>{detail}</p>`, ""},
	{"health.high_risk", "客户流失预警：{count} 个高风险客户待跟进",
		`<p>以下客户处于高流失风险，建议尽快跟进：</p><p>{detail}</p>`, ""},
	{EventPayDuplicate, "收款待核对：支付单 {payment_no}（{amount}）",
		`<p>支付单 <b>{payment_no}</b>（{pay_method}）的收款需要人工核对。</p>` +
			`<p>{detail}</p><p>请到后台「支付记录」里按支付单号查这笔，核对支付渠道后台的到账后按提醒处理（一般是给客户退款）。</p>`, ""},
	{EventUpstreamExpiresFirst, "{count} 台机器上游先到期会停机，请尽快续费",
		`<p>下面 <b>{count}</b> 台机器，上游 7 天内到期或已经到期，本地还没到期。上游一到期就会停机，客户的机器就用不了了。系统不会自动续费。</p>` +
			`<p>{detail}</p><p>请到上游续费，再到后台实例详情点「拉取信息」核对到期日（实例列表可以「只看上游先到期」）。同一台机器处理好之前不会重复提醒。</p>`, ""},
	{EventUpstreamTermFailed, "{count} 台机器上游期数没补够，会先到期停机，请尽快处理",
		`<p>下面 <b>{count}</b> 台机器，客户一次买了几期，机器已经开好，但上游没能续到同一天到期，系统不再自动重试。不处理的话，上游会先到期停机。</p>` +
			`<p>{detail}</p><p>请到后台「开通任务」看失败原因（多半是上游余额不足，先给上游充值），处理好后点「手动重试」；已经在上游手工续够的，点「关闭任务」。</p>`, ""},
	{EventUpstreamTransferFailed, "{count} 台机器过户后，上游归属没改成，请尽快处理",
		`<p>下面 <b>{count}</b> 台机器在本站已经过户，但上游的归属没改成，系统不再自动重试。处理好之前，新旧主人都打不开上游面板。</p>` +
			`<p>{detail}</p><p>请到上游核对机器的状态和归属，再到后台「开通任务」点「手动重试」；已经在上游手工改好的，点「关闭任务」，面板就能打开了。</p>`, ""},
}

// EnsureDefaults 启动时补齐系统内置模板：只补缺失的行，已有的（含运营改过的）一律不动。
// 失败只记日志——没有模板时 Dispatch 退回调用方文案，不影响发送。
func EnsureDefaults(ctx context.Context, pool *pgxpool.Pool) {
	if pool == nil {
		return
	}
	for _, s := range seeds {
		d := eventDef(s.Event)
		if d == nil {
			continue
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO notify_templates (channel, category, event, name, subject, content, template_code, enabled, is_system)
			VALUES ('email', $1, $2, $3, $4, $5, '', true, true)
			ON CONFLICT (channel, event) WHERE is_system DO NOTHING`,
			d.Category, s.Event, d.Label, s.Subject, wrapMail(s.Body)); err != nil {
			hlog.Warnf("notify: seed email template %s failed: %v", s.Event, err)
		}
		if s.SMS == "" || d.Ops {
			continue
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO notify_templates (channel, category, event, name, subject, content, template_code, enabled, is_system)
			VALUES ('sms', $1, $2, $3, '', $4, '', true, true)
			ON CONFLICT (channel, event) WHERE is_system DO NOTHING`,
			d.Category, s.Event, d.Label, s.SMS); err != nil {
			hlog.Warnf("notify: seed sms template %s failed: %v", s.Event, err)
		}
	}
}
