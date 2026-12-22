package notify_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// NotifyOps 发一条运营提醒（发给管理员，不发给客户、不进客户的站内信）：邮件发到「站点信息 › 客服邮箱」，
// 钉钉 / 企微 / Webhook 照已启用的发（Ops 事件不受 notify.ops_events 白名单限制）。每个渠道的结果都落
// 通知记录，一个通知渠道都没启用时也留一条「跳过」——后台「通知记录」里总能看到。
//
// 在后台发、不等结果：调用方多在支付回调里，等不起外发渠道（照官网新留言的做法）。
func NotifyOps(ctx context.Context, event, subject, content string, vars map[string]string) {
	v := make(map[string]string, len(vars)+1)
	for k, val := range vars {
		v[k] = val
	}
	if _, ok := v["tenant_name"]; !ok {
		v["tenant_name"] = "管理员" // 邮件模板的称呼；运营提醒没有客户
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("notify: 运营提醒 %s 发送异常: %v", event, r)
			}
		}()
		bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		Dispatch(bg, &Notice{
			Event:     event,
			Subject:   subject,
			Content:   content,
			Vars:      v,
			ToEmail:   opsEmail(bg),
			SkipNoRcp: true,
		})
	}()
}

// opsEmail 运营提醒的收件邮箱：站点信息里的客服邮箱（和官网新留言同一个）。没配返回空串，邮件渠道就跳过。
func opsEmail(ctx context.Context) string {
	if globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(config_value, '') FROM site_configs WHERE config_key = 'contact.email'`).Scan(&v); err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}
