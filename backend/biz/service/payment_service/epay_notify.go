package payment_service

import (
	"context"
	"net/http"
	"net/url"
	"sort"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// EpayNotify 易支付异步回调。彩虹易支付及多数兼容实现是 GET、参数在 query 里；
// 也有站点用 POST 表单推，两种都收（路由见 internal/app/common_routes.go）。
//
// 验签与 pid 归属校验在插件 VerifyCallback；这里复用 handleGatewayPaid
// 统一做金额核对、幂等与订单/充值分发。应答体协议：成功返回 "success"。
//
// 注意：验签用的是收到的**全部**参数，任何中间件往 query 里塞东西都会让签名对不上
// （DefaultPaging 曾经给它补 page/limit，易支付回调因此全部验签失败，见那边的注释）。
func EpayNotify(ctx context.Context, c *app.RequestContext) {
	values := url.Values{}
	c.QueryArgs().VisitAll(func(k, v []byte) {
		values.Add(string(k), string(v))
	})
	c.PostArgs().VisitAll(func(k, v []byte) {
		values.Add(string(k), string(v))
	})

	pp, ok := globals.PaymentPluginForSettle("epay")
	if !ok {
		hlog.CtxWarnf(ctx, "EpayNotify: epay plugin disabled")
		c.String(http.StatusOK, "fail")
		return
	}
	notify, err := pp.VerifyCallback(ctx, pluginCallback(values, nil, nil))
	if err != nil {
		// 带上收到的参数名（不带值）：验签失败时一眼看出是不是多了/少了参数
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		hlog.CtxWarnf(ctx, "EpayNotify: verify sign failed: %v method=%s out_trade_no=%s keys=%v",
			err, c.Method(), values.Get("out_trade_no"), keys)
		c.String(http.StatusOK, "fail")
		return
	}
	if !notify.Paid {
		hlog.CtxInfof(ctx, "EpayNotify: out_trade_no=%s not paid, ignored", notify.OutTradeNo)
		c.String(http.StatusOK, "success")
		return
	}
	if handleGatewayPaid(ctx, "epay", notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount) {
		hlog.CtxInfof(ctx, "EpayNotify: out_trade_no=%s trade_no=%s money=%s settled",
			notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount)
		c.String(http.StatusOK, "success")
	} else {
		c.String(http.StatusOK, "fail")
	}
}
