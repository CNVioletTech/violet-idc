// Package pvecloudhook 是 PVE Cloud 事件回调的接收端：POST /pvecloud/webhook（无登录态，靠 HMAC 验签）。
//
// pve-cloud 后台「事件回调」里把地址填成 https://本站域名/pvecloud/webhook，创建订阅返回的 secret
// 填进 pvecloud 插件（或对应接入点）的 `webhook_secret`。签名/时间戳/去重/落库见 pvecloudhook_service。
package pvecloudhook

import (
	"context"
	"errors"
	"net/http"
	"time"

	"Printf/backend_template/biz/service/pvecloudhook_service"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/route"
)

// Register 挂路由。与 /zjmf/downstream 一样不走 JWT。
func Register(r route.IRouter) {
	r.POST("/pvecloud/webhook", Webhook)
}

// Webhook POST /pvecloud/webhook
func Webhook(ctx context.Context, c *app.RequestContext) {
	body := append([]byte(nil), c.Request.Body()...)
	event := string(c.GetHeader(pvecloudhook_service.HeaderEvent))
	ts := string(c.GetHeader(pvecloudhook_service.HeaderTimestamp))
	sign := string(c.GetHeader(pvecloudhook_service.HeaderSign))
	delivery := string(c.GetHeader(pvecloudhook_service.HeaderDelivery))
	now := time.Now()

	if err := pvecloudhook_service.Verify(ctx, ts, sign, body, now); err != nil {
		status := http.StatusUnauthorized
		if errors.Is(err, pvecloudhook_service.ErrNotEnabled) {
			status = http.StatusNotFound // 没配 secret = 没开这个口
		}
		hlog.CtxWarnf(ctx, "pvecloud webhook: reject event=%s delivery=%s: %v", event, delivery, err)
		c.JSON(status, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	res, err := pvecloudhook_service.Handle(ctx, event, delivery, body, now)
	if err != nil {
		// 5xx 让 pve-cloud 按退避重试（同一 delivery id，去重表已记下——处理失败时要放行重试）
		hlog.CtxErrorf(ctx, "pvecloud webhook: handle event=%s delivery=%s: %v", event, delivery, err)
		c.JSON(http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}
