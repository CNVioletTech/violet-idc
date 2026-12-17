package payment_service

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ExternalPaymentNotify 进程外 / WASM 支付插件的异步回调：
//
//	POST|GET /api/v1/payments/:method/notify
//
// 契约（docs/external-plugin-contract.md）承诺网关回调打到 /api/v1/payments/<插件名>/notify，
// 而内置渠道各自有一条硬编码路由（alipay / wechat / usdt / epay）。这条通用路由只认
// 注册表里的**外部**插件；内置渠道名不会走到这里（静态路由优先）。
//
// 原始表单、查询串、请求头、请求体全部原样交给插件的 /payment/verify-callback 验签，
// 主程序只信插件回过来的 paid / out_trade_no / total_amount，再走 handleGatewayPaid
// 的常规入账（渠道归属校验、金额核对、幂等、告警都在那里）。
func ExternalPaymentNotify(ctx context.Context, c *app.RequestContext) {
	method := strings.ToLower(strings.TrimSpace(c.Param("method")))
	if method == "" || !plugin.IsExternal(method) {
		c.String(http.StatusNotFound, "unknown gateway")
		return
	}
	pp, ok := globals.PaymentPluginForSettle(method)
	if !ok {
		hlog.CtxWarnf(ctx, "ExternalPaymentNotify: 支付插件 %s 未启用", method)
		c.String(http.StatusOK, "fail")
		return
	}
	values := url.Values{}
	c.PostArgs().VisitAll(func(k, v []byte) { values.Add(string(k), string(v)) })
	c.QueryArgs().VisitAll(func(k, v []byte) { values.Add(string(k), string(v)) })
	header := http.Header{}
	c.Request.Header.VisitAll(func(k, v []byte) { header.Add(string(k), string(v)) })

	notify, err := pp.VerifyCallback(ctx, pluginCallback(values, header, c.Request.Body()))
	if err != nil {
		hlog.CtxWarnf(ctx, "ExternalPaymentNotify[%s]: verify failed: %v", method, err)
		c.String(http.StatusOK, "fail")
		return
	}
	if !notify.Paid {
		hlog.CtxInfof(ctx, "ExternalPaymentNotify[%s]: out_trade_no=%s not paid, ignored", method, notify.OutTradeNo)
		c.String(http.StatusOK, "success")
		return
	}
	if handleGatewayPaid(ctx, method, notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount) {
		c.String(http.StatusOK, "success")
	} else {
		c.String(http.StatusOK, "fail")
	}
}
