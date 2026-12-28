// Package notify_service 通知分发：把领域事件变成真正送达客户的消息。
//
// 背景：系统此前有通知表、通知插件接口与 5 类计费预警事件，但没有任何订阅者、
// 也没有渠道实现，事件全部落空（MQ 未启用时更是直接丢弃），而"已通知"标记却已写库。
// 本包补上这段：解析收件人 → 渲染内容 → 按已启用渠道发送 → 落 notification_push_records。
package notify_service

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"Printf/backend_template/biz/service/contact_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 推送记录状态（与 notification_logs.status 约定一致；前端 notify-log-table 按同一套值渲染）
const (
	pushPending = 0
	pushSuccess = 1
	pushFailed  = -1
	// pushSkipped 系统主动跳过、根本没尝试发送：没有已启用的通知插件，或运营渠道被
	// notify.ops_events 白名单挡住。与 pushFailed 分开是因为它不是渠道出错，
	// 而是配置使然——管理员该去改配置，不是去查渠道。
	pushSkipped = -2
)

// 跳过原因文案（写进 notification_logs.error，前端原样展示）
const (
	skipNoEnabledPlugin = "没有已启用的通知插件"
	skipOpsNotWanted    = "事件不在运营推送白名单 notify.ops_events"
	skipDemoMode        = "演示站禁止外发通知"
)

// ChannelResult 单个渠道的分发结果。后台「通知测试」把它原样回给前端，
// 管理员能直接看到插件报的错（"机器人 key 未配置"、"errcode=93000 invalid webhook url"）。
type ChannelResult struct {
	Channel string `json:"channel"`
	// OK 发送成功
	OK bool `json:"ok"`
	// Skipped 没有尝试发送（偏好/白名单/无收件人/插件未启用），Error 是原因
	Skipped bool   `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Notice 一条待发通知。
type Notice struct {
	TenantID  int64             // 目标租户（用于解析联系方式）
	Event     string            // 事件标识，如 service.expiring
	Subject   string            // 标题（邮件用）
	Content   string            // 正文（已渲染）
	Vars      map[string]string // 模板变量（短信等自带模板的渠道用）
	Extra     map[string]any    // 渠道扩展，如 sms_template_code
	ToEmail   string            // 指定收件邮箱；留空则取客户核过的邮箱（见 contacts）
	ToPhone   string            // 指定收信手机号；留空则取客户核过的手机号
	Channels  []string          // 指定渠道；留空则用全部已启用的通知渠道
	SkipNoRcp bool              // 无收件人时静默跳过（默认记一条失败便于排查）

	// 下面三个把一条通知拆开发：站内信、客户的外发渠道（邮件 / 短信 / 公众号）、运营渠道（钉钉 / 企微 / Webhook）
	SkipInbox    bool
	SkipCustomer bool
	SkipOps      bool
	// Tail 只接在客户外发渠道正文后面的一句话（站内信、运营渠道不带），如「后面的新订单不再逐条发」
	Tail string
}

// contacts 取收件方式（优先 Notice 指定值）：客户资料里填的、核过的联系方式，没有就用团队主账号绑定的
// （见 contact_service）。客户通知发给谁只在这里决定，别处不要自己按「联系邮箱不为空」筛客户。
func (n *Notice) contacts(ctx context.Context) (email, phone string) {
	email, phone = n.ToEmail, n.ToPhone
	if (email != "" && phone != "") || n.TenantID <= 0 {
		return
	}
	c, err := contact_service.Load(ctx, nil, n.TenantID)
	if err != nil {
		return
	}
	if email == "" {
		email = c.NotifyEmail()
	}
	if phone == "" {
		phone = c.NotifyPhone()
	}
	return
}

// enabledChannels 返回已启用的通知渠道插件（受 Notice.Channels 过滤）。
func enabledChannels(want []string) []plugin.NotificationPlugin {
	var out []plugin.NotificationPlugin
	for _, p := range plugin.ByType(plugin.TypeNotification) {
		name := p.Manifest().Name
		if globals.PluginManager == nil || !globals.PluginManager.IsEnabled(name) {
			continue
		}
		if len(want) > 0 {
			hit := false
			for _, w := range want {
				if w == name {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		if np, ok := p.(plugin.NotificationPlugin); ok {
			out = append(out, np)
		}
	}
	return out
}

// Dispatch 发送一条通知到全部已启用渠道。
// 返回是否至少有一个渠道发送成功——调用方据此决定是否保留"已通知"标记。
//
// 客户事件（TenantID > 0）同时落一条租户站内消息（消息中心/铃铛），
// 且客户侧渠道受租户通知偏好约束；运营侧渠道（钉钉/企微/Webhook）不受影响。
func Dispatch(ctx context.Context, n *Notice) bool {
	ok, _ := DispatchResults(ctx, n)
	return ok
}

// Reach 一条通知实际到了哪里。Dispatch 只回外发渠道成没成功，站内信写没写进去要看这里。
type Reach struct {
	// Inbox 站内信写进去了，客户登录就看得到
	Inbox bool
	// OptedOut 客户关了这类事件的提醒，站内信按他的设置没有写
	OptedOut bool
	// Sent 至少有一个外发渠道发送成功
	Sent bool
}

// Reminded 这条提醒算不算已经办过：站内信写进去了，或者外发成功，或者客户自己关了这类提醒。
// 只有「一样都没办成」（比如写库出错）才该下一轮再来；外发失败不算，不然站内信会一轮一条地堆。
func (r Reach) Reminded() bool { return r.Inbox || r.OptedOut || r.Sent }

// DispatchResults 同 Dispatch，另外返回每个渠道的结果明细（供通知测试接口回显）。
func DispatchResults(ctx context.Context, n *Notice) (bool, []ChannelResult) {
	reach, results := dispatch(ctx, n)
	return reach.Sent, results
}

func dispatch(ctx context.Context, n *Notice) (reach Reach, results []ChannelResult) {
	if n == nil {
		return reach, nil
	}
	// 站内消息不依赖渠道启用，但**事件级**偏好要尊重：客户把「余额不足提醒」关了，
	// 铃铛里每天还弹一条，他只会觉得开关是坏的（内测反馈）。渠道级偏好只管外发渠道。
	prefs := LoadPrefs(ctx, n.TenantID)
	if !n.SkipInbox {
		reach.Inbox, reach.OptedOut = writeInbox(ctx, n, prefs)
	}

	// 演示站保护（#124 cont-10）：公开演示环境禁止任何外部通道外发（邮件/短信/公众号/钉钉/企微/Webhook），
	// 防止被利用发送垃圾邮件、轰炸短信或刷屏运营群；站内信照常落库供体验，外发只留跳过日志。
	if license.DemoMode() {
		hlog.CtxDebugf(ctx, "notify: [DEMO] skip external send for event %s", n.Event)
		chName := "-"
		if len(n.Channels) > 0 {
			chName = strings.Join(n.Channels, ",")
		}
		record(ctx, n, chName, "", outbound{Subject: n.Subject, Content: n.Content}, pushSkipped, skipDemoMode)
		return reach, append(results, ChannelResult{Channel: chName, Skipped: true, Error: skipDemoMode})
	}

	channels := enabledChannels(n.Channels)
	if len(channels) == 0 {
		// 一个插件都没启用：留一条"跳过"日志。否则管理员在插件页配好了企微 key
		// 却忘了点启用，通知日志里什么都没有，只能对着空表猜。
		hlog.CtxDebugf(ctx, "notify: no enabled channel for event %s", n.Event)
		chName, reason := "-", skipNoEnabledPlugin
		if len(n.Channels) > 0 {
			chName = strings.Join(n.Channels, ",")
			reason = "通知插件未启用: " + chName
		}
		record(ctx, n, chName, "", outbound{Subject: n.Subject, Content: n.Content}, pushSkipped, reason)
		return reach, append(results, ChannelResult{Channel: chName, Skipped: true, Error: reason})
	}
	email, phone := n.contacts(ctx)
	// 管理员侧「发送设置」与模板：只管邮件/短信两个渠道
	settings := loadSettings(ctx, n.Event)
	vars := templateVars(ctx, n)
	// 管理员在租户资料里「关闭邮件/短信通知」（tenants.notify_muted）：
	// 客户侧外发渠道整体跳过，但要在 notification_logs 留一条失败记录说明原因——
	// 否则客服看通知日志会以为系统压根没发。运维渠道与站内信不受影响。
	muted := tenantNotifyMuted(ctx, n.TenantID)

	// 渠道扩展信息统一带上事件与租户（webhook 等渠道的载荷用）
	extra := map[string]any{}
	for k, v := range n.Extra {
		extra[k] = v
	}
	extra["event"] = n.Event
	extra["tenant_id"] = n.TenantID

	for _, ch := range channels {
		name := ch.Manifest().Name
		if (IsOpsChannel(name) && n.SkipOps) || (!IsOpsChannel(name) && n.SkipCustomer) {
			results = append(results, ChannelResult{Channel: name, Skipped: true, Error: "这条通知不走该渠道"})
			continue
		}
		// 客户侧渠道尊重租户偏好（渠道级 + 事件级，缺省开启）
		if !IsOpsChannel(name) && n.TenantID > 0 &&
			(!prefAllows(prefs, name) || !prefAllows(prefs, n.Event)) {
			hlog.CtxDebugf(ctx, "notify: tenant %d opted out %s/%s", n.TenantID, name, n.Event)
			results = append(results, ChannelResult{Channel: name, Skipped: true, Error: "客户已关闭该渠道/事件的通知"})
			continue
		}
		// 运营渠道只推运营关心的事件（见 opsWantsEvent）。
		// 被挡住要留"跳过"日志：这是"新订单企微没通知"最常见的原因，没日志根本查不到。
		if IsOpsChannel(name) && !opsWantsEvent(ctx, n.Event) {
			record(ctx, n, name, "-", outbound{Subject: n.Subject, Content: n.Content}, pushSkipped, skipOpsNotWanted)
			results = append(results, ChannelResult{Channel: name, Skipped: true, Error: skipOpsNotWanted})
			continue
		}
		out, off := resolveOutbound(ctx, name, n, settings, vars)
		if off {
			hlog.CtxDebugf(ctx, "notify: event %s disabled on %s by send settings", n.Event, name)
			results = append(results, ChannelResult{Channel: name, Skipped: true, Error: "发送设置里已关闭该事件的此渠道"})
			continue
		}
		if n.Tail != "" && !IsOpsChannel(name) {
			out.Content = appendLine(out.Content, n.Tail, out.HTML)
		}
		// 推到运营群里的是客户事件时，先说清是哪个客户——正文是写给客户看的"您的订单…"
		if IsOpsChannel(name) && n.TenantID > 0 {
			if tn := strings.TrimSpace(vars["tenant_name"]); tn != "" {
				out.Content = "客户：" + tn + "\n" + out.Content
			}
		}
		if muted && !IsOpsChannel(name) {
			const reason = "管理员已关闭该客户的邮件/短信通知"
			record(ctx, n, name, recipientFor(ctx, name, n.TenantID, email, phone), out, pushFailed, reason)
			results = append(results, ChannelResult{Channel: name, Skipped: true, Error: reason})
			continue
		}
		to := recipientFor(ctx, name, n.TenantID, email, phone)
		if to == "" {
			const reason = "缺少该渠道的收件方式"
			if !n.SkipNoRcp {
				record(ctx, n, name, "", out, pushFailed, reason)
			}
			results = append(results, ChannelResult{Channel: name, Skipped: true, Error: reason})
			continue
		}
		chExtra := extra
		if out.TemplateCode != "" {
			// 模板里配了渠道侧模板码（阿里云短信）就以它为准，覆盖调用方给的
			chExtra = make(map[string]any, len(extra)+1)
			for k, v := range extra {
				chExtra[k] = v
			}
			chExtra["sms_template_code"] = out.TemplateCode
		}
		err := ch.Send(ctx, plugin.NotifyMessage{
			To:      to,
			Subject: out.Subject,
			Content: out.Content,
			HTML:    out.HTML,
			Vars:    channelVars(vars),
			Extra:   chExtra,
		})
		if err != nil {
			hlog.CtxWarnf(ctx, "notify: %s send failed event=%s to=%s: %v", name, n.Event, to, err)
			record(ctx, n, name, to, out, pushFailed, err.Error())
			// 回给前端的错误同样剥掉 URL query：插件错误里可能带着凭据（见 truncErr）
			results = append(results, ChannelResult{Channel: name, Error: redactURLsIn(err.Error())})
			continue
		}
		reach.Sent = true
		record(ctx, n, name, to, out, pushSuccess, "")
		results = append(results, ChannelResult{Channel: name, OK: true})
	}
	return reach, results
}

// writeInbox 写站内信；客户关了这类事件的提醒时不写，optedOut 回 true。
func writeInbox(ctx context.Context, n *Notice, prefs map[string]bool) (written, optedOut bool) {
	if n.TenantID > 0 && !prefAllows(prefs, n.Event) {
		return false, true
	}
	return insertTenantMessage(ctx, n), false
}

// insertTenantMessage 客户事件落租户站内消息（失败不影响主流程），返回写没写进去。
// notify.test 等无租户上下文的通知不落。
func insertTenantMessage(ctx context.Context, n *Notice) bool {
	if n.TenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO tenant_messages (tenant_id, event, title, content, created_at)
		VALUES ($1, $2, $3, $4, NOW())`,
		n.TenantID, n.Event, n.Subject, n.Content); err != nil {
		hlog.CtxWarnf(ctx, "notify: write tenant message failed: %v", err)
		return false
	}
	return true
}

// recipientFor 按渠道取对应的收件方式。
func recipientFor(ctx context.Context, channel string, tenantID int64, email, phone string) string {
	switch channel {
	case "email":
		return email
	case "sms":
		return phone
	case "wechat_mp":
		// 公众号模板消息发给租户所有者绑定的微信 openid
		return openidFor(ctx, tenantID)
	default:
		// 运营侧渠道（钉钉/企微/Webhook）由插件自身配置寻址；
		// 给个非空占位让发送继续（推送记录里也可读）
		if IsOpsChannel(channel) {
			return "-"
		}
		if email != "" {
			return email
		}
		return phone
	}
}

// openidFor 取租户所有者的微信 openid（未绑定返回空）。
func openidFor(ctx context.Context, tenantID int64) string {
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var openid *string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT u.wechat_openid FROM tenants t
		JOIN users u ON u.id = t.user_id
		WHERE t.id = $1`, tenantID).Scan(&openid); err != nil || openid == nil {
		return ""
	}
	return strings.TrimSpace(*openid)
}

// record 落一条推送记录（失败不影响主流程）。
func record(ctx context.Context, n *Notice, channel, to string, out outbound, status int, logMsg string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if n.Event == EventVerifyCode {
		out, logMsg = hideVerifyCode(n.Vars["code"], out, logMsg)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO notification_logs
			(tenant_id, event, channel, recipient, subject, content, status, error, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())`,
		n.TenantID, n.Event, channel, to, truncRunes(out.Subject, 255), out.Content, status, truncErr(logMsg)); err != nil {
		hlog.CtxWarnf(ctx, "notify: write log failed: %v", err)
	}
}

// truncRunes 按字符截断（subject 列是 varchar(255)，模板渲染后可能超）。
func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// truncErr 失败原因入库前的清洗：先剥掉 URL 的 query，再按**字符**截断到列宽内。
//
// 剥 query：渠道插件的错误里常带着请求地址，而钉钉/企微/微信公众号的凭据
// （access_token / key / secret）按各家协议只能放在 query 里。这条 error
// 会显示在管理端的推送记录页，权限比插件配置页宽得多——等于把凭据摊开给更多人看。
//
// 按字符截断：错误文案基本都是中文，按字节切会把一个 UTF-8 字符劈成两半，
// 尾巴上留个乱码字节（列是 text/varchar，写得进去，但页面上显示成 ）。
func truncErr(s string) string {
	s = redactURLsIn(s)
	r := []rune(s)
	if len(r) > 500 {
		return string(r[:500])
	}
	return s
}

// urlWithQueryRe 匹配错误文本里带 query 的 http(s) 地址。
// 结束边界取空白与常见的引号/括号：错误文本里 URL 往往被 "..." 包着。
var urlWithQueryRe = regexp.MustCompile(`(https?://[^\s"'` + "`" + `<>]*)\?[^\s"'` + "`" + `<>]*`)

// redactURLsIn 把文本里所有 URL 的 query 换成 ?<redacted>。
func redactURLsIn(s string) string {
	if !strings.Contains(s, "?") {
		return s
	}
	return urlWithQueryRe.ReplaceAllString(s, "$1?<redacted>")
}

// fmtAmount 金额展示（保留两位）。
func fmtAmount(s string) string {
	if s == "" {
		return "0.00"
	}
	return s
}

var _ = fmt.Sprintf
