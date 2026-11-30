// Package notification 收敛所有通知渠道插件。
// 各插件在 init() 里 plugin.Register 自注册；被 blank import 触发即可。
package notification

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/mailer"
	"Printf/backend_template/pkg/plugin"
)

// emailPlugin 邮件渠道（SMTP）。配置在后台「插件管理」维护。
type emailPlugin struct{}

func (emailPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "email",
		Type:        plugin.TypeNotification,
		Title:       "邮件",
		Version:     "1.0.0",
		Description: "SMTP 邮件通知：到期提醒、余额预警、账单与故障通知等",
		ConfigSchema: []plugin.ConfigField{
			{Key: "host", Label: "SMTP 主机", Type: plugin.FieldText, Required: true, Help: "如 smtp.qiye.aliyun.com"},
			{Key: "port", Label: "端口", Type: plugin.FieldText, Required: true, Default: "465", Help: "465=SSL，587/25=STARTTLS"},
			{Key: "ssl", Label: "使用 SSL", Type: plugin.FieldSwitch, Default: "true", Help: "465 端口填是；587/25 填否"},
			{Key: "username", Label: "账号", Type: plugin.FieldText, Required: true},
			{Key: "password", Label: "密码/授权码", Type: plugin.FieldPassword, Required: true, Secret: true},
			{Key: "from", Label: "发件邮箱", Type: plugin.FieldText, Help: "留空则用账号。多数邮箱服务商要求与账号一致，填了别的地址会被拒收时系统会自动改用账号发送"},
			{Key: "from_name", Label: "发件人名称", Type: plugin.FieldText, Default: "紫薇 IDC 业务管理系统"},
			{Key: "encoding", Label: "邮件编码", Type: plugin.FieldSelect, Default: "8bit",
				Options: []plugin.Option{
					{Value: "8bit", Label: "utf-8（8bit，默认）"}, {Value: "base64", Label: "base64"},
					{Value: "quoted-printable", Label: "quoted-printable"}, {Value: "7bit", Label: "7bit"}, {Value: "binary", Label: "binary"},
				},
				Help: "正文的传输编码。收件方显示乱码或被退信时试试 base64"},
		},
	}
}

func (emailPlugin) cfg() map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("email")
}

func (p emailPlugin) Send(ctx context.Context, msg plugin.NotifyMessage) error {
	c := p.cfg()
	host := strings.TrimSpace(c["host"])
	if host == "" {
		return errors.New("email: SMTP 主机未配置")
	}
	to := strings.TrimSpace(msg.To)
	if to == "" {
		return errors.New("email: 收件邮箱为空")
	}
	port, _ := strconv.Atoi(strings.TrimSpace(c["port"]))
	if port == 0 {
		port = 465
	}
	subject := msg.Subject
	if subject == "" {
		subject = "系统通知"
	}
	return mailer.Send(mailer.Config{
		Host:     host,
		Port:     port,
		Username: strings.TrimSpace(c["username"]),
		Password: c["password"],
		From:     strings.TrimSpace(c["from"]),
		FromName: strings.TrimSpace(c["from_name"]),
		SSL:      sslEnabled(c["ssl"], port),
		Encoding: strings.TrimSpace(c["encoding"]),
	}, []string{to}, subject, msg.Content, msg.HTML)
}

// sslEnabled 解析「使用 SSL」开关。
//
// 开关值来自后台表单，历史上被不同版本的前端写成过 "true"/"false"、"1"/"0"，
// 老配置里还可能压根没这个键。原来的判定是 `!= "false"`：只有恰好等于
// "false" 才关，于是 "0" 被当成开——587 端口配 "0" 的站点会去做隐式 TLS 握手，
// 表现是发信全部超时，而后台看上去"我明明关了"。
//
// 465 无条件返回 true：这个端口按 RFC 8314 就是隐式 TLS，没有明文形态。
// 把开关关掉只会让握手对不上（服务端等 TLS ClientHello，客户端在发 EHLO），
// 与其相信一个填错的开关，不如按端口的事实语义来。
func sslEnabled(v string, port int) bool {
	if port == 465 {
		return true
	}
	v = strings.TrimSpace(v)
	return v == "" || v == "1" || strings.EqualFold(v, "true")
}

func init() { plugin.Register(emailPlugin{}) }
