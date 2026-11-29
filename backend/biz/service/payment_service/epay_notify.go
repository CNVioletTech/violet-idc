package payment_service

import (
	"context"
	"net/http"
	"net/url"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// EpayNotify 易支付异步回调（GET，参数在 query 里）。
//
// 验签与 pid 归属校验在插件 VerifyCallback；这里复用 handleGatewayPaid
// 统一做金额核对、幂等与订单/充值分发。应答体协议：成功返回 "success"。
func EpayNotify(ctx context.Context, c *app.RequestContext) {
	values := url.Values{}
	c.QueryArgs().VisitAll(func(k, v []byte) {
		values.Add(string(k), string(v))
	})

	pp, ok := globals.PaymentPluginFor("epay")
	if !ok {
		hlog.CtxWarnf(ctx, "EpayNotify: epay plugin disabled")
		c.String(http.StatusOK, "fail")
		return
	}
	notify, err := pp.VerifyCallback(ctx, pluginCallback(values, nil, nil))
	if err != nil {
		hlog.CtxWarnf(ctx, "EpayNotify: verify sign failed: %v", err)
		c.String(http.StatusOK, "fail")
		return
	}
	if !notify.Paid {
		hlog.CtxInfof(ctx, "EpayNotify: out_trade_no=%s not paid, ignored", notify.OutTradeNo)
		c.String(http.StatusOK, "success")
		return
	}
	if handleGatewayPaid(ctx, "epay", notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount) {
		c.String(http.StatusOK, "success")
	} else {
		c.String(http.StatusOK, "fail")
	}
}
