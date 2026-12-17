package payment_service

import (
	"context"
	"net/http"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// WechatPayNotify 微信支付异步回调 (APIv3)：
// 验签解密 → 交易成功则复用网关支付完成流程（订单完成/充值入账）。
// 应答约定：处理成功返回 200 {"code":"SUCCESS"}，失败返回 500 {"code":"FAIL"}
// （微信按非 2xx 应答重试推送）。
func WechatPayNotify(ctx context.Context, c *app.RequestContext) {
	header := http.Header{}
	c.Request.Header.VisitAll(func(k, v []byte) {
		header.Add(string(k), string(v))
	})

	pp, ok := globals.PaymentPluginForSettle("wechat")
	if !ok {
		hlog.CtxWarnf(ctx, "WechatPayNotify: wechat plugin disabled")
		c.JSON(consts.StatusInternalServerError, map[string]string{"code": "FAIL", "message": "disabled"})
		return
	}
	notify, err := pp.VerifyCallback(ctx, pluginCallback(nil, header, c.Request.Body()))
	if err != nil {
		hlog.CtxWarnf(ctx, "WechatPayNotify: verify failed: %v", err)
		c.JSON(consts.StatusInternalServerError, map[string]string{"code": "FAIL", "message": "verify failed"})
		return
	}
	if !notify.Paid {
		hlog.CtxInfof(ctx, "WechatPayNotify: out_trade_no=%s not paid, ignored", notify.OutTradeNo)
		c.JSON(consts.StatusOK, map[string]string{"code": "SUCCESS"})
		return
	}
	if notify.OutTradeNo == "" || notify.GatewayTradeNo == "" || notify.TotalAmount == "" {
		c.JSON(consts.StatusInternalServerError, map[string]string{"code": "FAIL", "message": "incomplete transaction"})
		return
	}
	if handleGatewayPaid(ctx, "wechat", notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount) {
		c.JSON(consts.StatusOK, map[string]string{"code": "SUCCESS"})
	} else {
		c.JSON(consts.StatusInternalServerError, map[string]string{"code": "FAIL", "message": "process failed"})
	}
}
