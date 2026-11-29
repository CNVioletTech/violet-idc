package middleware

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// DefaultPaging 给 GET 列表接口补默认分页：没传 page 按 1、没传 limit 按 20。
//
// 几十个 List*Req 的 page 字段带 vd:"$>0" 校验，裸调（第三方对接、curl 排障、
// 旧令牌退化成匿名后的兜底请求）不带分页会被 BindAndValidate 拒成
// 400 "invalid parameter: Page"——这不是调用方的错，列表没有分页就该有默认值。
// 只补缺失的键，调用方显式传的值原样保留；非 GET 请求不动。
func DefaultPaging() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if string(c.Method()) == consts.MethodGet {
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
