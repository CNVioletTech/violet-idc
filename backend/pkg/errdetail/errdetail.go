// Package errdetail 让调用链深处的校验把「具体哪里不对」带回响应。
//
// 业务错误一路以 int 错误码往上返回，响应文案取自 i18n，只能说「规格配置非法」这种笼统话。
// 有的校验很深（下单 → 建单内核 → 规格校验），手里没有 RequestContext，也不值得为了一句话
// 把整条链的签名都改成多返回一个 detail。这里在请求开始时往 ctx 里挂一个容器（Middleware），
// 深处 Set 一句话，utils.Ok / utils.Error 返回失败码时把它接在文案后面：
// 「所选配置组合不可用：CPU 为 4核 时，内存 只能选 4GB、8GB（当前选的是 2GB）」。
//
// 没挂容器的 ctx（单测、后台任务）里 Set 是空操作。
package errdetail

import (
	"context"
	"sync"

	"github.com/cloudwego/hertz/pkg/app"
)

type ctxKey struct{}

type holder struct {
	mu  sync.Mutex
	msg string
}

// With 返回挂了容器的 ctx。
func With(ctx context.Context) context.Context {
	if _, ok := ctx.Value(ctxKey{}).(*holder); ok {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, &holder{})
}

// Set 记下这次请求失败的具体原因；已经记过的不覆盖（最先发现的问题最贴近根因）。
func Set(ctx context.Context, msg string) {
	if h, ok := ctx.Value(ctxKey{}).(*holder); ok && msg != "" {
		h.mu.Lock()
		if h.msg == "" {
			h.msg = msg
		}
		h.mu.Unlock()
	}
}

// Get 取出记下的原因，没有返回空串。
func Get(ctx context.Context) string {
	if h, ok := ctx.Value(ctxKey{}).(*holder); ok {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.msg
	}
	return ""
}

// Middleware 每个请求挂一个容器。
func Middleware() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Next(With(ctx))
	}
}
