package utils

import (
	"context"

	"Printf/backend_template/pkg/i18n"

	"github.com/cloudwego/hertz/pkg/app"
)

// RequestLang 这次请求的界面语言（zh / en；认不出为空串）。
//
// 规则和全局的 Locale 中间件一样（?lang= 优先，其次 Accept-Language）：中间件放进 context 的先用，
// 没有（单测里直接挂 handler、或者中间件没挂上）再从请求本身解析，结果不会因为挂没挂中间件而不同。
func RequestLang(ctx context.Context, c *app.RequestContext) string {
	if l := i18n.FromContext(ctx); l != "" {
		return l
	}
	if c == nil {
		return ""
	}
	if l := i18n.Normalize(c.Query("lang")); l != "" {
		return l
	}
	return i18n.FromAcceptLanguage(string(c.GetHeader("Accept-Language")))
}
