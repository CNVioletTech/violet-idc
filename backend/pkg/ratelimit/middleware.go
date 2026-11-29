package ratelimit

import (
	"context"
	"net/http"
	"strconv"

	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	hertzI18n "github.com/hertz-contrib/i18n"
)

// KeyFunc 从请求中提取限流 key
type KeyFunc func(ctx context.Context, c *app.RequestContext) string

// ByIP 按客户端 IP 限流
func ByIP() KeyFunc {
	return func(_ context.Context, c *app.RequestContext) string {
		return c.ClientIP()
	}
}

// ByRoute 按路由路径限流
func ByRoute() KeyFunc {
	return func(_ context.Context, c *app.RequestContext) string {
		return c.ClientIP() + ":" + string(c.Path())
	}
}

// Middleware 返回 Hertz 限流中间件
func Middleware(limiter *TokenBucket, keyFn KeyFunc) app.HandlerFunc {
	if keyFn == nil {
		keyFn = ByIP()
	}
	return func(ctx context.Context, c *app.RequestContext) {
		key := keyFn(ctx, c)
		if !limiter.Allow(key) {
			c.JSON(http.StatusTooManyRequests, map[string]any{
				"code":    code.RateLimitExceeded,
				"message": hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.RateLimitExceeded)),
			})
			c.Abort()
			return
		}
		c.Next(ctx)
	}
}
