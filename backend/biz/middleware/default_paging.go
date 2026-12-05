package middleware

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// DefaultPaging 给 GET 列表接口补默认分页：没传 page 按 1、没传 limit 按 20。
//
// 几十个 List*Req 的 page 字段带 vd:"$>0" 校验，裸调（第三方对接、curl 排障、
// 旧令牌退化成匿名后的兜底请求）不带分页会被 BindAndValidate 拒成
// 400 "invalid parameter: Page"——这不是调用方的错，列表没有分页就该有默认值。
// 只补缺失的键，调用方显式传的值原样保留；非 GET 请求不动。
//
// 支付网关回调（/api/v1/payments/<渠道>/notify）一律不补：这类请求的查询参数是
// 网关签过名的原文，处理方要把**全部**参数拿去验签（易支付就是 GET + 全参数 MD5）。
// 这里多塞一个 page=1&limit=20，签名就永远对不上——易支付回调被一律回 fail，
// 用户付了钱余额却不到账，就是这么来的（2026-12 需求表 #5）。
func DefaultPaging() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if string(c.Method()) == consts.MethodGet && !isGatewayCallback(string(c.Path())) {
			q := c.QueryArgs()
			if !q.Has("page") {
				q.Add("page", "1")
			}
			if !q.Has("limit") {
				q.Add("limit", "20")
			}
		}
		c.Next(ctx)
	}
}

// isGatewayCallback 是否是支付网关的异步回调地址（内置渠道与外部插件共用这一种形状，
// 见 internal/app/common_routes.go 的 payments/*/notify 一组）。
func isGatewayCallback(path string) bool {
	const prefix = "/api/v1/payments/"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, "/notify") {
		return false
	}
	method := strings.TrimSuffix(strings.TrimPrefix(path, prefix), "/notify")
	return method != "" && !strings.Contains(method, "/")
}
