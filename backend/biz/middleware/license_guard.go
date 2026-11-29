package middleware

import (
	"context"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/app"
)

// LicenseGuard 授权拦截。两种状态、两套尺度：
//
//	未激活（从未填过激活码）→ 除了"能登进后台把码填上"所需的接口，全部停用。
//	                          新装的系统在激活之前不该能对外营业。
//	只读降级（宽限期耗尽）  → 只拦"扩大使用范围"的写操作，读和日常运维照常。
//	                          客户的业务已经跑在上面了，不能因为授权问题让它停摆。
//
// 这两条尺度的差别是有意的：未激活是"还没开始用"，停掉没有代价；
// 只读是"用着用着授权出了问题"，停掉的是客户的生意。
//
// **拦什么、不拦什么是这个中间件的全部**，写错任何一边都很糟糕：
// 拦多了会把客户的生产系统搞停摆（授权问题是我们和客户之间的事，
// 不该由客户的终端用户承担）；拦少了授权就形同虚设。
//
// 只读降级的界线：只拦「扩大使用范围」的写操作。
//
//	拦：下单、支付、开通、变配、创建资源、开放 API 的写接口
//	放：登录、查看、账单查询、工单、已开通实例的启停重启、
//	    以及**授权页自己**（否则管理员没法激活，死锁）
//
// 已开通实例的日常运维为什么放行：客户的业务跑在上面，
// 因为我们的授权服务器连不上就让人家没法重启机器，是不可接受的。
//
// 社区版构建什么都不拦：不激活也能用全部开源功能，授权只管在线更新与已购插件
// （见 pkg/license/edition.go）。
func LicenseGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if edition.IsCommunity() {
			c.Next(ctx)
			return
		}
		path := string(c.Request.URI().Path())
		switch license.CurrentStatus().State {
		case license.StateUnlicensed:
			if isUnlicensedExempt(path) {
				c.Next(ctx)
				return
			}
			utils.Error(ctx, c, code.LicenseUnlicensed)
			c.Abort()
		case license.StateReadOnly:
			if isLicenseExempt(path, string(c.Request.Method())) {
				c.Next(ctx)
				return
			}
			utils.Error(ctx, c, code.LicenseReadOnly)
			c.Abort()
		default:
			c.Next(ctx)
		}
	}
}

// unlicensedAllowPrefixes 未激活时仍然放行的接口。
//
// 这份名单的唯一标准是：**管理员能不能登进后台、走到授权页、把激活码填进去**。
// 少一条就是死锁（客户永远激活不了，只能找我们远程处理）；多一条就是白送功能。
// 所以它是 deny-by-default 的白名单，新增接口默认被拦，不用回来改这里。
//
// 几条容易被忽略但必须在的：
//   - /admin/info：登录之后前端拿身份与权限集合，没有它进不了后台框架
//   - /site/version：前端每 5 分钟问一次后端版本，拦了控制台会一直弹错
//   - /admin/update：未激活往往正是"装的版本有问题"，升级这条路不能堵死
//   - /admin/backups：备份任何时候都该允许
var unlicensedAllowPrefixes = []string{
	"/api/v1/admin/login",
	"/api/v1/admin/logout",
	"/api/v1/admin/info",
	"/api/v1/admin/license",
	"/api/v1/admin/setup",
	"/api/v1/admin/update",
	"/api/v1/admin/backups",
	"/api/v1/admin/password",
	"/api/v1/admin/profile",
	"/api/v1/captcha",
	// 登录页一打开就问它"该显示什么"（验证码/注册开关/协议）。拦了的话
	// 登录页拿到 71007，前端会当成"要去授权页"——而此时还没登录、
	// 后台路由还没注册，落进 404。客户在 1.9.8 上撞的就是这个。
	"/api/v1/auth/options",
	"/api/v1/site/version",
	"/api/v1/setup",
	"/health",
	"/healthz",
	"/metrics",
}

// isUnlicensedExempt 未激活状态下是否放行。
//
// 页面与静态资源一律放行：拦了连登录页都打不开，管理员没有任何入口去激活。
// 拦的是**接口**——页面能开，但除授权相关之外的数据一个都拿不到，
// 这正是"未激活的系统不能对外营业"该有的样子。
func isUnlicensedExempt(path string) bool {
	// /api、/zjmf（供货兼容层）之外的都是页面或静态资源
	if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/zjmf") {
		// 例外：/shop 与 /templates 是对外营业的门面，未激活不该开门
		if strings.HasPrefix(path, "/shop") || strings.HasPrefix(path, "/templates/") {
			return false
		}
		return true
	}
	for _, p := range unlicensedAllowPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// 只读模式下仍然放行的路径前缀。
//
// 授权管理接口必须在最前面：只读模式的唯一出路就是管理员去改授权，
// 把它一起拦掉会形成死锁——想恢复得先恢复。
var licenseExemptPrefixes = []string{
	"/api/v1/admin/license", // 授权管理自身
	// 授权过期往往正是"该升级了"的信号，拦住升级会让人卡在旧版本上
	"/api/v1/admin/update",
	"/api/v1/admin/backups", // 只读模式下更应该允许备份
	"/api/v1/setup",         // 安装引导
	// 新版 / 经典版控制台切换：只换界面、不扩大使用范围，授权页在哪套控制台里都得进得去
	"/api/v1/admin/console-ui",
	"/healthz",
	"/metrics",
}

// 认证类端点。**登录必须放行，否则连后台都进不去，也就没法修授权。**
//
// 按路径片段匹配而不是写死前缀：登录端点散落在三处
// （/api/v1/auth/login 租户端、/api/v1/admin/login 管理端、/api/v1/captcha），
// 前缀白名单漏一个的后果就是死锁——而漏没漏只有真跑一遍才知道。
// 之前正是漏了 /api/v1/admin/login：单测里断言的是脑补出来的路径，
// 于是测试全绿而实际登不进后台。
var authPathSegments = []string{
	"/login", "/logout", "/captcha", "/refresh-token", "/refresh_token",
}

// 已开通实例的日常运维操作。这些是 POST，但作用于**已存在**的资源，
// 不扩大使用范围——客户的业务跑在上面，因为我们的授权服务器连不上
// 就让人家没法重启机器、没法回滚快照，是不可接受的。
//
// 注意同一前缀下的 renew/upgrade/downgrade 不在此列：那些是新的采购行为。
var instanceOpsSuffixes = []string{
	"/power", "/remote-status", "/snapshots", "/backups",
	"/suspend", "/terminate", // 减少使用范围的动作，没有理由拦
}

func isLicenseExempt(path, method string) bool {
	// 读操作一律放行。只读模式的字面含义就是"能读不能写"。
	if method == "GET" || method == "HEAD" || method == "OPTIONS" {
		return true
	}
	for _, p := range licenseExemptPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	for _, seg := range authPathSegments {
		if strings.HasSuffix(path, seg) || strings.Contains(path, seg+"/") {
			return true
		}
	}
	if strings.Contains(path, "/service-instances/") {
		for _, suf := range instanceOpsSuffixes {
			// 用 Contains 而不是 HasSuffix：快照回滚这类路径末尾带名字
			// （/snapshots/:name/rollback），只看结尾会漏掉。
			if strings.Contains(path, suf) {
				return true
			}
		}
	}
	return false
}
