package plugin

import "context"

// NotificationPlugin 通知渠道插件接口（邮件/短信/微信/webhook 等）。
type NotificationPlugin interface {
	Plugin

	// Send 发送一条通知。to 的含义由渠道决定（邮箱/手机号/openid/URL）。
	Send(ctx context.Context, msg NotifyMessage) error
}

// NotifyMessage 通知内容。
type NotifyMessage struct {
	To      string            // 收件目标（邮箱/手机号/openid…）
	Subject string            // 标题（邮件用）
	Content string            // 正文（已渲染）
	HTML    bool              // 正文是否为 HTML（邮件渠道用；其它渠道忽略）
	Vars    map[string]string // 模板变量（渠道自带模板时用）
	Extra   map[string]any
}
