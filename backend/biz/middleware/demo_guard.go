package middleware

import (
	"context"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DemoGuard 演示站保护：不允许修改管理端账号与密码。
//
// 演示站的后台账号是公开的，谁都能登进去。只要放开改密码/改账号，
// 第一个手快的访客就能把密码改掉，之后所有人（包括我们自己）都进不去，
// 演示站当场作废。这类事故不需要恶意，好奇点两下就会发生。
//
// 拦的是「动账号本身」的写操作，不是「后台只读」：演示站的价值在于
// 让人真的点得动——建商品、下单、开实例都该照常可用，那些数据由
// 每日重置负责清理（demo_service.ResetDemoData）。
//
// 只在证书带 FeatureDemo 时生效，客户站不受影响。
func DemoGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if !license.DemoMode() {
			c.Next(ctx)
			return
		}
		if !isAdminAccountMutation(string(c.Request.URI().Path()), string(c.Request.Method())) {
			c.Next(ctx)
			return
		}
		hlog.CtxWarnf(ctx, "[DEMO] 演示站拒绝管理员账号写操作: %s %s",
			c.Request.Method(), c.Request.URI().Path())
		utils.Error(ctx, c, code.DemoReadOnlyAdmin)
		c.Abort()
	}
}

// adminAccountPaths 「改管理员账号」的接口路径。
//
// 前两条是管理员改自己（common_routes.go 手工注册），后一条是管理端的
// 管理员增删改（biz/router/admin 生成路由，形如 /api/v1/admin/admins/:id）。
// 用前缀匹配是因为最后一条带路径参数。
var adminAccountPaths = []string{
	"/api/v1/admin/password",
	"/api/v1/admin/profile",
	"/api/v1/admin/admins",
	// 插件安装面：演示账号是公开的，放开这两组等于让访客往演示站主机上装任意 .wasm、
	// 登记一个指向内网的外部插件让服务端每 5 分钟去探活。与"账号"无关，但同样是
	// "一个访客就能把演示站变成别人的工具"的写操作。
	"/api/v1/admin/wasm-plugins",
	"/api/v1/admin/external-plugins",
}

// isAdminAccountMutation 是否为管理员账号的写操作。
// 读操作（看看管理员列表）没有理由拦。
func isAdminAccountMutation(path, method string) bool {
	switch method {
	case "GET", "HEAD", "OPTIONS":
		return false
	}
	for _, p := range adminAccountPaths {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}
