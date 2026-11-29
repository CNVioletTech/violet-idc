package notify_service

import (
	"context"
	"sync"
)

// 业务包（域名等商业版功能）在 init() 里登记自己的通知事件，后台「邮件模板 / 发送设置」
// 页面就能看到并配置模板；核心事件目录（catalog.go）不用为它们改动。

var regMu sync.Mutex

// RegisterCategory 登记一个事件分类（已存在则忽略）。
func RegisterCategory(c CategoryDef) {
	regMu.Lock()
	defer regMu.Unlock()
	for _, x := range categories {
		if x.Key == c.Key {
			return
		}
	}
	categories = append(categories, c)
}

// RegisterEvent 登记一个通知事件（已存在则忽略）。
func RegisterEvent(e EventDef) {
	regMu.Lock()
	defer regMu.Unlock()
	if eventDef(e.Key) != nil {
		return
	}
	events = append(events, e)
}

// BuildNotice 按租户语言渲染 i18n 文案 notice.<key>.subject / notice.<key>.content，
// 得到一条待发通知（无收件人时静默跳过）。与内置业务通知同一口径。
func BuildNotice(ctx context.Context, tenantID int64, event, key string, vars map[string]string) *Notice {
	return build(ctx, tenantID, event, key, vars)
}

// RegisterSeedTemplate 给已登记的事件补一份出厂邮件（及可选短信）模板，启动时由 EnsureDefaults
// 种进 notify_templates（已存在不覆盖，运营改过的照旧）。只能在包 init 阶段调用。
//
// 不种模板时也能发：站内信与默认邮件正文走 i18n 的 notice.<key>.*；种了模板，后台
// 「邮件模板」页就有一份可改的底稿。body 是 HTML 片段，外层由 wrapMail 套上称呼与落款。
func RegisterSeedTemplate(event, mailSubject, mailBody, sms string) {
	regMu.Lock()
	defer regMu.Unlock()
	for _, s := range seeds {
		if s.Event == event {
			return
		}
	}
	seeds = append(seeds, seedTpl{Event: event, Subject: mailSubject, Body: mailBody, SMS: sms})
}
