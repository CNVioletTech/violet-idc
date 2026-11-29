package middleware

import (
	"context"

	"Printf/backend_template/pkg/i18n"

	"github.com/cloudwego/hertz/pkg/app"
)

// Locale 把本次请求的语言注入 context。
//
// hertz-i18n 的语言只存在于它自己的中间件里，非 HTTP 层（建租户、发通知）
// 拿不到。这里把同一套解析结果放进标准 context，下游用
// i18n.FromContext 读——两处解析规则必须一致，所以都走 pkg/i18n。
func Locale() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		lang := i18n.Normalize(c.Query("lang"))
		if lang == "" {
			lang = i18n.FromAcceptLanguage(string(c.GetHeader("Accept-Language")))
		}
		if lang != "" {
			ctx = i18n.WithLang(ctx, lang)
		}
		c.Next(ctx)
	}
}
