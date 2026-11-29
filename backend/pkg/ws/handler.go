package ws

import (
	"context"
	"net/url"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/hertz-contrib/websocket"
)

var upgrader = websocket.HertzUpgrader{
	CheckOrigin: checkOrigin,
}

// CheckOrigin 供其它 WebSocket 端点（控制台代理）复用同一套 Origin 判据。
func CheckOrigin(ctx *app.RequestContext) bool { return checkOrigin(ctx) }

// checkOrigin 校验 WebSocket 握手的 Origin。
//
// 原先是无条件 `return true`。WebSocket 握手**不受同源策略约束**，也不受 CORS
// 中间件保护（那是给 XHR/fetch 用的）：任何网站上的一段 JS 都能对本服务发起
// 握手，浏览器会自动带上用户的凭据，连上之后就能收发这个用户的实时消息 ——
// 即 CSWSH（跨站 WebSocket 劫持）。
//
// 判据：
//  1. 同源（Origin 的 scheme+host+port 就是这次请求自己的地址）一律放行。
//     跨域名单管的是"别的站点能不能连"，本站自己的页面不该受它影响 —— 原先配了名单就
//     只看名单，名单里没写本站地址时，控制台自己的实时推送被拒（冒烟 B-04：系统日志里
//     反复出现「Origin http://localhost:3250 不在名单内」）。
//  2. 跨源按 APP_SECURITY_CORS_ALLOW_ORIGINS（含 "*" 时放行全部，与 CORS 中间件语义一致）；
//     没配名单 = 只允许同源，对应 server.go 里"没配跨域来源 = 只允许同源"的那条约定。
//
// 不带 Origin 头的一律放行：那是非浏览器客户端（服务端 SDK、命令行工具），
// 它们本来就不受同源策略保护，Origin 对它们没有任何安全含义，
// 拦下来只会把正常的服务间调用打挂。
func checkOrigin(ctx *app.RequestContext) bool {
	origin := strings.TrimSpace(string(ctx.GetHeader("Origin")))
	if origin == "" {
		return true
	}
	if sameOrigin(ctx, origin) {
		return true
	}

	if globals.Cfg != nil {
		for _, allowed := range globals.Cfg.Security.CORS.AllowOrigins {
			allowed = strings.TrimSpace(allowed)
			if allowed == "" {
				continue
			}
			if allowed == "*" || strings.EqualFold(allowed, origin) {
				return true
			}
		}
		if hasConfiguredOrigins() {
			hlog.Warnf("[WS] 拒绝握手：Origin %s 不是本站（%s），也不在 APP_SECURITY_CORS_ALLOW_ORIGINS 名单内",
				origin, requestHostForLog(ctx))
			return false
		}
	}
	hlog.Warnf("[WS] 拒绝握手：Origin %s 与本站（%s）不同源", origin, requestHostForLog(ctx))
	return false
}

// sameOrigin Origin 的 scheme+host+port 是否就是这次请求自己的地址。
//
// 本站地址取请求的 Host，反代后还认 X-Forwarded-Host；协议取 X-Forwarded-Proto，
// 没有就看请求本身的协议。这几个头信得过：CSWSH 的攻击者是别的站点上的一段 JS，
// 浏览器发起 WebSocket 握手时脚本设不了任何请求头（Host 由浏览器按目标地址填），
// 而能随意造头的非浏览器客户端本来就能随意造 Origin，Origin 对它没有防护意义。
//
// 反代没传 X-Forwarded-Proto 且连接是明文时，协议无从判断（TLS 可能终结在反代上），
// 这时 http / https 都认，只比 host+port —— 与原先"没配名单只比 Host"的口径一致，
// 不会因为反代少配一个头把本站自己的推送拦掉（少配的头另有部署自检提示）。
func sameOrigin(ctx *app.RequestContext, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	oScheme := strings.ToLower(u.Scheme)
	if oScheme != "http" && oScheme != "https" {
		return false
	}
	oHost := normalizeHostPort(u.Host, oScheme)

	schemes := []string{"http", "https"}
	if p := firstHeaderValue(ctx, "X-Forwarded-Proto"); p == "http" || p == "https" {
		schemes = []string{p}
	} else if strings.EqualFold(string(ctx.URI().Scheme()), "https") {
		schemes = []string{"https"}
	}
	hosts := []string{string(ctx.Host())}
	if fh := firstHeaderValue(ctx, "X-Forwarded-Host"); fh != "" {
		hosts = append(hosts, fh)
	}
	for _, sch := range schemes {
		if sch != oScheme {
			continue
		}
		for _, h := range hosts {
			if h = strings.TrimSpace(h); h != "" && normalizeHostPort(h, sch) == oHost {
				return true
			}
		}
	}
	return false
}

// normalizeHostPort 小写 host，去掉该协议的默认端口（https://a.com:443 与 https://a.com 是同一个源）。
func normalizeHostPort(hostport, scheme string) string {
	hostport = strings.ToLower(strings.TrimSpace(hostport))
	switch {
	case scheme == "https" && strings.HasSuffix(hostport, ":443"):
		return strings.TrimSuffix(hostport, ":443")
	case scheme == "http" && strings.HasSuffix(hostport, ":80"):
		return strings.TrimSuffix(hostport, ":80")
	}
	return hostport
}

// firstHeaderValue 多级反代会把头拼成 "a, b"，第一个是离客户端最近的那一层写的。
func firstHeaderValue(ctx *app.RequestContext, key string) string {
	v := string(ctx.GetHeader(key))
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.ToLower(strings.TrimSpace(v))
}

func requestHostForLog(ctx *app.RequestContext) string {
	if fh := firstHeaderValue(ctx, "X-Forwarded-Host"); fh != "" {
		return fh
	}
	return string(ctx.Host())
}

// hasConfiguredOrigins 是否配置了至少一个非空的允许来源。
func hasConfiguredOrigins() bool {
	if globals.Cfg == nil {
		return false
	}
	for _, o := range globals.Cfg.Security.CORS.AllowOrigins {
		if strings.TrimSpace(o) != "" {
			return true
		}
	}
	return false
}

// ServeWS 处理 WebSocket 升级请求
// 需要在请求上下文中设置 user_id（通过 JWT 中间件）
func ServeWS(hub *Hub, handler EventHandler) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// 取 user_id 一律走中间件提供的公共函数。
		//
		// 这里原来是自己 c.Get("user_id") 再断言 int64 / float64 —— 而 JWT 中间件
		// 往这个键里存的是 *middleware.UserIdentity（结构体），两个断言都不成立，
		// 于是 /api/v1/ws 的 JWT 路径**恒定返回 400**：带着合法令牌也连不上 WebSocket。
		// 公共函数同时兼容 claims 与 identity 两种形态，中间件那边再改也不会脱节。
		uid, ok := middleware.GetUserIDFromContext(ctx, c)
		if !ok {
			c.JSON(401, map[string]string{"error": "unauthorized"})
			return
		}

		// 租户分组：前面挂了 TenantResolver 的话 tenant_id 已在上下文里，
		// 用它做分组，live 事件才能只发给本租户。
		var group int64
		if v, ok := c.Get("tenant_id"); ok {
			switch t := v.(type) {
			case int64:
				group = t
			case int:
				group = int64(t)
			case float64:
				group = int64(t)
			}
		}

		err := upgrader.Upgrade(c, func(conn *websocket.Conn) {
			client := NewClient(hub, conn, uid)
			client.Group = group
			hub.Register(client)
			client.Run(handler)
		})
		if err != nil {
			return
		}
	}
}

// ServeAdminWS 管理端 WebSocket：身份来自管理员 JWT（与用户 JWT 是两套密钥），
// 连接按管理员 ID 索引，不分组——管理端的 live 事件一律广播。
func ServeAdminWS(hub *Hub, handler EventHandler) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		aid, ok := middleware.GetAdminIDFromContext(ctx, c)
		if !ok {
			c.JSON(401, map[string]string{"error": "unauthorized"})
			return
		}
		err := upgrader.Upgrade(c, func(conn *websocket.Conn) {
			client := NewClient(hub, conn, aid)
			hub.Register(client)
			client.Run(handler)
		})
		if err != nil {
			return
		}
	}
}
