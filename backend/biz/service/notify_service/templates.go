package notify_service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 有模板的渠道。其它渠道（钉钉/企微/webhook/公众号）继续用调用方文案。
const (
	ChannelEmail = "email"
	ChannelSMS   = "sms"
)

// HasTemplates 渠道是否受模板/发送设置管理。
func HasTemplates(channel string) bool { return channel == ChannelEmail || channel == ChannelSMS }

// tpl 一条模板（只取渲染需要的列）。
type tpl struct {
	ID           int64
	Channel      string
	Subject      string
	Content      string
	TemplateCode string
}

// eventSetting 一条发送设置。
type eventSetting struct {
	TemplateID int64
	Enabled    bool
}

// loadSettings 取某事件的全部渠道设置（一次查询，Dispatch 每次调一遍）。
func loadSettings(ctx context.Context, event string) map[string]eventSetting {
	out := map[string]eventSetting{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT channel, template_id, enabled FROM notify_event_settings WHERE event = $1`, event)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ch string
		var s eventSetting
		if rows.Scan(&ch, &s.TemplateID, &s.Enabled) == nil {
			out[ch] = s
		}
	}
	return out
}

// findTemplate 按 ID 取启用中的模板（渠道不匹配视为不存在——防止把邮件模板绑到短信上）。
func findTemplate(ctx context.Context, id int64, channel string) *tpl {
	if id <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	var t tpl
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, channel, subject, content, template_code FROM notify_templates
		 WHERE id = $1 AND channel = $2 AND enabled`, id, channel).
		Scan(&t.ID, &t.Channel, &t.Subject, &t.Content, &t.TemplateCode)
	if err != nil {
		return nil
	}
	return &t
}

// systemTemplate 取该渠道下该事件的启用中系统模板。
func systemTemplate(ctx context.Context, channel, event string) *tpl {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	var t tpl
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, channel, subject, content, template_code FROM notify_templates
		 WHERE channel = $1 AND event = $2 AND is_system AND enabled`, channel, event).
		Scan(&t.ID, &t.Channel, &t.Subject, &t.Content, &t.TemplateCode)
	if err != nil {
		if err != pgx.ErrNoRows {
			hlog.CtxWarnf(ctx, "notify: load system template %s/%s failed: %v", channel, event, err)
		}
		return nil
	}
	return &t
}

// outbound 某渠道最终要发出的内容。
type outbound struct {
	Subject      string
	Content      string
	HTML         bool
	TemplateCode string
	TemplateID   int64
}

// resolveOutbound 按发送设置与模板决定该渠道发什么；skip=true 表示管理员关闭了该事件的该渠道。
//
// 优先级：发送设置指定的模板 → 该渠道的系统模板 → 调用方自带文案。
// 指定的模板被停用/删除时**不**静默跳过而是退回系统模板：关掉发送应当用开关，
// 而不是靠删模板。
func resolveOutbound(ctx context.Context, channel string, n *Notice, settings map[string]eventSetting, vars map[string]string) (outbound, bool) {
	out := outbound{Subject: n.Subject, Content: n.Content}
	if !HasTemplates(channel) {
		return out, false
	}
	var t *tpl
	if s, ok := settings[channel]; ok {
		if !s.Enabled {
			return out, true
		}
		t = findTemplate(ctx, s.TemplateID, channel)
	} else if !DefaultEnabled(n.Event, channel) {
		return out, true // 没配过、缺省关（如自动续费扣款失败的短信）
	}
	if t == nil {
		t = systemTemplate(ctx, channel, n.Event)
	}
	if t == nil {
		return out, false
	}
	out.TemplateID = t.ID
	switch channel {
	case ChannelEmail:
		out.HTML = true
		if s := strings.TrimSpace(t.Subject); s != "" {
			out.Subject = Render(s, vars)
		}
		if c := strings.TrimSpace(t.Content); c != "" {
			out.Content = appendRenewNotice(c, Render(c, htmlVars(vars)), vars, true)
		}
	case ChannelSMS:
		// 阿里云按模板码在云端渲染，这里的 content 只是给日志/后台看的参考文案
		out.TemplateCode = strings.TrimSpace(t.TemplateCode)
		if c := strings.TrimSpace(t.Content); c != "" {
			out.Content = appendRenewNotice(c, Render(c, vars), vars, false)
		}
	}
	return out, false
}

// appendRenewNotice 到期提醒里「该线路已停止续费」那句话（第三步一期）：模板里写了 {renew_notice} 的按模板，
// 没写的接在正文末尾。只在这句话有内容时才补（线路确实关了续费），平时不多出空段落。
// 短信按云端模板码发，补在这里的只是给日志 / 后台看的参考文案，到不了客户手机上。
func appendRenewNotice(tpl, rendered string, vars map[string]string, isHTML bool) string {
	rn := strings.TrimSpace(vars["renew_notice"])
	if rn == "" || strings.Contains(tpl, "{renew_notice}") {
		return rendered
	}
	if isHTML {
		return appendLine(rendered, rn, true)
	}
	return rendered + rn
}

// appendLine 在正文末尾另起一段接上一句话。
func appendLine(content, line string, isHTML bool) string {
	if isHTML {
		return content + "<p>" + strings.ReplaceAll(html.EscapeString(line), "\n", "<br>") + "</p>"
	}
	return content + "\n\n" + line
}

// Render 用 {key} 占位符渲染文案（与 pkg/i18n/locales 的 notice.* 文案同一套语法）。
// 单次遍历替换：变量值里再出现 {xxx} 也不会被二次替换。
func Render(s string, vars map[string]string) string {
	if len(vars) == 0 || !strings.Contains(s, "{") {
		return s
	}
	pairs := make([]string, 0, len(vars)*2)
	for k, v := range vars {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// RenderNotice 旧名字，等价 Render。历史上用 {{key}} 双花括号，现统一为单花括号。
func RenderNotice(tpl string, vars map[string]string) string { return Render(tpl, vars) }

// htmlVars 邮件正文是 HTML：变量值转义后再把换行变成 <br>。
// 变量多为客户名/实例名这种用户可控文本，不转义等于让客户往自己收到的邮件里注入标签——
// 无害，但会把版式搞坏；转义是零成本的。
func htmlVars(vars map[string]string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		out[k] = strings.ReplaceAll(html.EscapeString(v), "\n", "<br>")
	}
	return out
}

// templateVars 合并调用方变量与自动变量。
func templateVars(ctx context.Context, n *Notice) map[string]string {
	vars := make(map[string]string, len(n.Vars)+3)
	for k, v := range n.Vars {
		vars[k] = v
	}
	if _, ok := vars["tenant_name"]; !ok {
		vars["tenant_name"] = tenantName(ctx, n.TenantID)
	}
	vars["subject"] = n.Subject
	vars["content"] = n.Content
	return vars
}

// channelVars 交给渠道插件的变量：去掉 subject/content 两个长文本。
// 它们只服务于本地模板渲染；短信渠道会把 Vars 原样当成阿里云模板参数上送，
// 参数值有长度上限，一段正文塞进去会让整条短信被拒。
func channelVars(vars map[string]string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		if k == "subject" || k == "content" {
			continue
		}
		out[k] = v
	}
	return out
}

// tenantName 租户名称（查不到给空串，模板里的 {tenant_name} 就消失而不是留着占位符）。
func tenantName(ctx context.Context, tenantID int64) string {
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var name string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(name, '') FROM tenants WHERE id = $1`, tenantID).Scan(&name); err != nil {
		return ""
	}
	return name
}

// TemplateTestResult 后台「测试发送」的附加结果。
type TemplateTestResult struct {
	// DefaultTemplateCode 非空：这条短信模板没填「渠道模板ID」，本次实际用的是短信插件里配的
	// 「默认模板码」。不告诉管理员的话，"测试发送成功"测的其实是另一个阿里云模板，
	// 他会以为自己这条模板没问题。真实发送同样会走这个回落，这里只是说出来。
	DefaultTemplateCode string
}

// SendTemplateTest 后台「测试发送」：用示例变量渲染指定模板，直接投递到给定收件人。
// 绕过租户偏好/发送设置/站内信——测的是模板本身和渠道通不通。
// 失败时 TemplateTestResult 照样填好，调用方可以把"用的是默认模板码"一起告诉管理员。
func SendTemplateTest(ctx context.Context, id int64, channel, event, email, phone string) (TemplateTestResult, error) {
	var res TemplateTestResult
	if license.DemoMode() {
		return res, errors.New(skipDemoMode)
	}
	t := findTemplateAny(ctx, id)
	if t == nil {
		return res, errors.New("模板不存在")
	}
	chs := enabledChannels([]string{channel})
	if len(chs) == 0 {
		return res, fmt.Errorf("%s 渠道插件未启用，请先在插件管理中启用并配置", channel)
	}
	vars := SampleVars(event)
	msg := plugin.NotifyMessage{Vars: channelVars(vars), Extra: map[string]any{"event": event, "test": true}}
	switch channel {
	case ChannelEmail:
		msg.To, msg.HTML = email, true
		msg.Subject = "[测试] " + Render(t.Subject, vars)
		msg.Content = Render(t.Content, htmlVars(vars))
	case ChannelSMS:
		msg.To = phone
		msg.Content = Render(t.Content, vars)
		if code := strings.TrimSpace(t.TemplateCode); code != "" {
			msg.Extra["sms_template_code"] = code
		} else {
			res.DefaultTemplateCode = smsDefaultTemplateCode()
		}
	default:
		return res, errors.New("该渠道不支持模板")
	}
	if err := chs[0].Send(ctx, msg); err != nil {
		return res, err
	}
	return res, nil
}

// smsDefaultTemplateCode 短信插件配置里的「默认模板码」（模板没填渠道模板 ID 时插件用它）。
func smsDefaultTemplateCode() string {
	if globals.PluginManager == nil {
		return ""
	}
	return strings.TrimSpace(globals.PluginManager.Config(ChannelSMS)["default_template_code"])
}

// findTemplateAny 按 ID 取模板（不看启用状态：测试发送停用的模板也应当能测）。
func findTemplateAny(ctx context.Context, id int64) *tpl {
	if id <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	var t tpl
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, channel, subject, content, template_code FROM notify_templates WHERE id = $1`, id).
		Scan(&t.ID, &t.Channel, &t.Subject, &t.Content, &t.TemplateCode); err != nil {
		return nil
	}
	return &t
}
