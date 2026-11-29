package middleware

import (
	"context"

	"Printf/backend_template/biz/service/admin_entry"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// AdminEntryGuard 守管理员登录接口：请求必须带正确的入口码。
//
// 不带或不对时回 **404 空体**，而不是 401/403——后者等于告诉扫描器
// "这里有个需要凭据的接口"。404 和压根不存在的路径一模一样。
//
// 只守登录。登录之后的管理接口由 JWT 守，入口码的任务到此为止。
func AdminEntryGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// 头或查询参数都认：前端用头；人工 curl 排障时带参数方便
		got := string(c.GetHeader(admin_entry.HeaderName))
		if got == "" {
			got = c.Query("entry")
		}
		if !admin_entry.Match(ctx, got) {
			c.AbortWithStatus(consts.StatusNotFound)
			return
		}
		c.Next(ctx)
	}
}
