package server

import (
	bizmw "Printf/backend_template/biz/middleware"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/observability"
	"Printf/backend_template/internal/webassets"
	"Printf/backend_template/pkg/errdetail"
	i18nutil "Printf/backend_template/pkg/i18n"
	pkgmw "Printf/backend_template/pkg/middleware"
	"Printf/backend_template/pkg/ratelimit"
	"Printf/backend_template/pkg/storage"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/adaptor"
	hertzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/cors"
	hertzI18n "github.com/hertz-contrib/i18n"
	"github.com/hertz-contrib/requestid"
	"github.com/hertz-contrib/secure"
	httpSwagger "github.com/swaggo/http-swagger"
	"golang.org/x/text/language"
)

// Server 封装 Hertz 服务器
type Server struct {
	hertz  *server.Hertz
	config *config.Config
}

// trustedProxyCIDRs 返回被视为"可信反向代理"的网段：本机回环 + RFC1918 私网。
// 用私网段而不是写死 docker 网桥子网（当前 172.18.0.0/16），是因为 compose 重建网络时
// 子网会变，写死会导致某次重建后所有请求的 IP 都退化成 nginx 容器地址（全站共用一个限流桶）。
func trustedProxyCIDRs(extra []*net.IPNet) []*net.IPNet {
	cidrs := []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}
	out := make([]*net.IPNet, 0, len(cidrs)+len(extra))
	for _, c := range cidrs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			out = append(out, n)
		}
	}
	return append(out, extra...)
}

// New 创建新的服务器实例
func New(cfg *config.Config) (*Server, error) {
	// 构建服务器选项
	opts := []hertzconfig.Option{
		server.WithHostPorts(fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)),
		server.WithMaxRequestBodySize(cfg.Server.MaxRequestBodySize),
		server.WithReadTimeout(cfg.Server.ReadTimeout),
		server.WithWriteTimeout(cfg.Server.WriteTimeout),
		server.WithIdleTimeout(cfg.Server.IdleTimeout),
		// 魔方财务 3.x 这类客户端会拼出 /zjmf//cart/all 的双斜杠路径：按去掉多余斜杠后的路径路由
		server.WithRemoveExtraSlash(true),
	}

	// 注册 Prometheus 指标 tracer
	metricsTracer, err := observability.SetupMetrics(cfg)
	if err != nil {
		return nil, fmt.Errorf("setup metrics: %w", err)
	}
	if metricsTracer != nil {
		opts = append(opts, server.WithTracer(metricsTracer))
	}

	// 使用配置创建 Hertz 服务器
	h := server.Default(opts...)
	// 被劫持连接（WebSocket）不走对象池：ReadPump 与 WritePump 各自 defer 一次 Close，
	// hertz 自己的注释写着"难以保证 hijackConn 不被重复关闭时应设为 true"。
	// 复用池里的对象被关两次会进池两次，下一条连接拿到的就是别人的 conn 包装（串线）。
	// 代价是每条 WS 连接多一次小对象分配。
	h.NoHijackConnPool = true

	// 收紧客户端 IP 解析。
	//
	// Hertz 默认 TrustedCIDRs 是 0.0.0.0/0，即无条件采信客户端自带的 X-Forwarded-For，
	// 而 nginx 用的是 $proxy_add_x_forwarded_for（追加而非覆写），所以攻击者自带一个 XFF 头
	// 就能伪造来源 IP —— 登录限流按 IP 分桶会被逐请求换头绕过，登录审计与操作日志的 IP 也会被投毒。
	//
	// 只信任私网对端并优先取 X-Real-IP（nginx 无条件覆写为 $remote_addr，伪造不了）。
	// 前提是"客户端 → nginx → backend"单跳：backend 容器只暴露 8848 不做宿主映射，
	// 外部只能经 nginx 进来，nginx 直接占用宿主 80 端口，前面没有第二层代理。
	// 若将来在前面加了 CDN/WAF，要把它们的回源网段补进 TrustedCIDRs，否则这里会取到回源节点 IP。
	// 额外可信网段：APP_SECURITY_TRUSTED_PROXY_CIDRS；部署提示里写的是 Docker 版 nginx 的
	// TRUSTED_PROXY_CIDRS，客户按提示把它填进 smart.conf 也认（同一个意思，别让人两边猜）。
	extraProxies := cfg.Security.TrustedProxyCIDRs
	if strings.TrimSpace(extraProxies) == "" {
		extraProxies = os.Getenv("TRUSTED_PROXY_CIDRS")
	}
	extra := bizmw.ParseCIDRList(extraProxies)
	trusted := trustedProxyCIDRs(extra)
	bizmw.SetExtraTrustedProxies(extra)
	// 不用 app.ClientIPWithOption：它对单 IP 的 X-Real-IP 不查可信网段，CDN 后面永远取到回源节点。
	// 规则见 bizmw.ClientIPFunc。
	h.SetClientIPFunc(bizmw.ClientIPFunc(trusted))

	if cfg.Security.RequestID.Enabled || cfg.Observability.DBLog.Enabled {
		h.Use(requestid.New())
	}

	// 深处校验记下的具体失败原因，由 utils.Ok / Error 接到错误文案后面（见 pkg/errdetail）
	h.Use(errdetail.Middleware())

	if cfg.Observability.DBLog.Enabled {
		h.Use(pkgmw.DBLog())
	}

	// 管理端操作审计。挂全局而不是只挂管理端路由组：中间件内部靠
	// "写方法 + 已认证管理员" 双重过滤，比按路径前缀匹配更不容易漏
	// （管理端路由分散在十几个 router 包里，新增时很容易忘记挂）。
	if cfg.Observability.OperationLog.Enabled {
		h.Use(pkgmw.OperationRecord())
	}

	// 注册限流中间件
	if cfg.Security.RateLimit.Enabled {
		limiter := ratelimit.NewTokenBucket(
			cfg.Security.RateLimit.Rate,
			cfg.Security.RateLimit.Burst,
			10*time.Minute,
		)
		limit := ratelimit.Middleware(limiter, ratelimit.ByIP())
		// 静态资源不限流：控制台首屏几十个 chunk 并发加载，按 API 的额度算
		// 登录页脚本一半是 429（见 webassets.IsStatic 的注释）。站点模板与上传
		// 文件（/templates/、/uploads/）的只读访问同理——它们本来就是静态文件。
		h.Use(func(ctx context.Context, c *app.RequestContext) {
			p := string(c.Path())
			m := string(c.Method())
			readOnly := m == consts.MethodGet || m == consts.MethodHead
			if webassets.IsStatic(p) ||
				(readOnly && (strings.HasPrefix(p, "/templates/") || strings.HasPrefix(p, "/uploads/"))) {
				c.Next(ctx)
				return
			}
			limit(ctx, c)
		})
	}

	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		return nil, fmt.Errorf("init admin JWT middleware: %w", err)
	}

	if err := middleware.InitJWTMiddleware(); err != nil {
		return nil, fmt.Errorf("init user JWT middleware: %w", err)
	}

	if cfg.Security.Secure.Enabled {
		// 显式列出每一项，不吃库的默认值：
		//   - SSLRedirect 默认 true，会把所有 http 请求 301 到 https。
		//     本进程永远跑在 nginx 后面收明文 http，TLS 跳转是 nginx 的事；
		//     留着默认值等于让容器内每个请求（含健康检查）都吃 301。
		//   - CSP 默认 "default-src 'self'"，会拦掉内置商店模板里的内联 <script>/<style>，
		//     页面直接白屏。这里放开 'unsafe-inline'（仅脚本与样式），
		//     图片额外允许 data: 与 https:（模板里有内联 base64 图标和外链图），
		//     connect-src 收紧到 'self'：即便真被注入脚本，也带不走数据。
		//   - 其余安全头维持库默认：X-Frame-Options: DENY、X-Content-Type-Options: nosniff、
		//     X-XSS-Protection、X-Download-Options，以及 10 年的 HSTS。
		h.Use(secure.New(
			secure.WithSSLRedirect(false),
			secure.WithSTSSecond(315360000),
			secure.WithFrameDeny(true),
			secure.WithContentTypeNosniff(true),
			secure.WithBrowserXssFilter(true),
			secure.WithIENoOpen(true),
			secure.WithContentSecurityPolicy(
				"default-src 'self'; script-src 'self' 'unsafe-inline'; "+
					"style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; "+
					"connect-src 'self'"),
		))
	}

	// 注册 CORS 中间件。
	// AllowOrigins 为空时 cors.New 会 panic（库里 Validate 判定 "all origins disabled"），
	// 而空恰恰是现在的默认值 —— 所以这里必须先过滤空串再判断：
	// 没配任何来源就干脆不注册中间件，等价于"只允许同源"，而不是让进程起不来。
	allowOrigins := make([]string, 0, len(cfg.Security.CORS.AllowOrigins))
	for _, o := range cfg.Security.CORS.AllowOrigins {
		if o = strings.TrimSpace(o); o != "" {
			allowOrigins = append(allowOrigins, o)
		}
	}
	if cfg.Security.CORS.Enabled && len(allowOrigins) == 0 {
		hlog.Warnf("[server] 未配置 APP_SECURITY_CORS_ALLOW_ORIGINS，已关闭跨域：" +
			"浏览器端若与 API 不同源需显式配置允许的前端域名")
	}
	if cfg.Security.CORS.Enabled && len(allowOrigins) > 0 {
		h.Use(cors.New(cors.Config{
			AllowOrigins:     allowOrigins,
			AllowMethods:     cfg.Security.CORS.AllowMethods,
			AllowHeaders:     corsAllowHeaders(cfg.Security.CORS.AllowHeaders),
			ExposeHeaders:    corsExposeHeaders(cfg.Security.CORS.ExposeHeaders),
			AllowCredentials: cfg.Security.CORS.AllowCredentials,
			MaxAge:           time.Duration(cfg.Security.CORS.MaxAge) * time.Second,
		}))
	}

	// 注册 I18n 中间件
	acceptLangs := make([]language.Tag, 0, len(cfg.I18n.AcceptLanguages))
	for _, lang := range cfg.I18n.AcceptLanguages {
		tag, err := language.Parse(lang)
		if err == nil {
			acceptLangs = append(acceptLangs, tag)
		}
	}

	defaultLang, err := language.Parse(cfg.I18n.DefaultLanguage)
	if err != nil {
		defaultLang = language.Chinese
	}

	// 语言注入 context：非 HTTP 层（建租户、发通知）读 i18n.FromContext，
	// 与下面 hertz-i18n 的解析规则同源。
	h.Use(middleware.Locale())
	// 列表接口默认分页（缺 page/limit 时补 1/20），见 biz/middleware/default_paging.go
	h.Use(middleware.DefaultPaging())
	// 前置 CDN 而未配可信网段的探针，结果进管理端健康汇总，见 biz/middleware/proxy_probe.go
	h.Use(middleware.ProxyTrustProbe())
	// 反代少配了协议头/WebSocket 升级头的探针，结果进管理端首页的部署引导条，
	// 见 biz/middleware/deploy_probe.go
	h.Use(middleware.DeployProbe())
	// 靠 Cookie 认证的写请求必须带 X-Requested-With（令牌走 HttpOnly Cookie 后的 CSRF 防线），见 biz/middleware/auth_cookie.go
	h.Use(middleware.CookieCSRFGuard())
	// 请求自报的身份（X-Smart-Actor）和 Cookie 里登录着的人对不上就拒绝：同一个浏览器换了账号以后，
	// 先开着的标签页不能再往新账号上写。没带这个头的照旧，见 biz/middleware/actor_guard.go
	h.Use(middleware.ActorGuard())

	// 文案来源与 pkg/i18n 完全一致（默认是编进二进制的那份，配了
	// APP_I18N_ROOT_PATH 且读得到才走磁盘）。两边必须同源，否则会出现
	// 「接口回英文、邮件发中文」。
	i18nRoot, i18nLoader := i18nutil.BundleSource()
	h.Use(hertzI18n.Localize(
		hertzI18n.WithBundle(&hertzI18n.BundleCfg{
			RootPath:         i18nRoot,
			AcceptLanguage:   acceptLangs,
			DefaultLanguage:  defaultLang,
			FormatBundleFile: cfg.I18n.FormatBundle,
			UnmarshalFunc:    sonic.Unmarshal,
			Loader:           hertzI18n.LoaderFunc(i18nLoader),
		}),
		hertzI18n.WithGetLangHandle(
			// 语言来源优先级：?lang= > Accept-Language > 默认。
			//
			// 此前只认 ?lang=，Accept-Language 完全没读——浏览器和 SDK 发的是标准头，
			// 结果前端把语言切成英文、后端照样回中文错误消息。
			// 显式的 ?lang= 仍然最优先：调试和分享链接时要能强制指定。
			func(ctx context.Context, c *app.RequestContext, defaultLang string) string {
				if lang := i18nutil.Normalize(c.Query("lang")); lang != "" {
					return lang
				}
				if lang := i18nutil.FromAcceptLanguage(string(c.GetHeader("Accept-Language"))); lang != "" {
					return lang
				}
				return defaultLang
			},
		),
	))

	// 这里原来挂着 LicenseGuard（没激活就拦、授权过期 / 吊销全站只读）。2.6.3.0 起授权只管
	// 在线更新和收费插件，不再拦任何接口：没授权也能用全部功能。收费插件的闸在 pkg/plugin（Effective）。

	// 演示站保护（#124 cont-10）：管理端写操作默认拒绝、按安全白名单放行，并拦截备份下载、
	// 系统日志、明文证件、实例凭据/控制台/SSL 私钥等敏感读取（与 c.FullPath() 双重校验）。
	// 「非演示站即空转」，且挂全局而不是逐条路由挂——
	// 管理员相关路由分散在手工注册与 hz 生成两处，逐条挂必然漏。
	h.Use(middleware.DemoGuard())

	// 在线状态追踪。必须全局挂：它在 c.Next 之后读 JWT 声明，把本次请求
	// 令牌的 jti/exp 记进会话，管理端「强制下线」靠这份记录才能把令牌拉黑。
	// JWTAuth 散落在十几个路由组里，逐组挂漏一个就是一条踢不下线的路由。
	// 无用户声明的请求（匿名、管理端令牌）在中间件内部直接返回。
	h.Use(middleware.TouchOnline())

	// 未命中任何 API 路由的请求交给内嵌前端：/console/* 是管理控制台 SPA，
	// 其余是官网静态站。API 前缀下的未知路径仍回 404（见 webassets.apiPrefixes）。
	// 放在这里而不是 app 层，是因为 NoRoute 只能设一次，放服务器封装里最不容易被覆盖。
	h.NoRoute(webassets.Handler())

	// Liveness probe - 简单存活检查
	h.GET("/health", func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]string{"status": "ok"})
	})

	// Readiness probe - 深度就绪检查 (检查 DB 连接)
	//
	// 这条路由**无鉴权**（k8s/负载均衡器的探针拿不到令牌），所以响应体里
	// 只能出现"够不够格接流量"这一个比特，不能出现任何环境细节。
	// 原实现直接回 err.Error()：pgx 的连接错误里带着数据库主机名、端口、
	// 库名与用户名（"failed to connect to host=10.0.3.12 user=billing
	// database=smart_prod: ..."），等于把内网拓扑和一半的凭据挂在公网上，
	// 而且探针是最不可能被 WAF 规则覆盖的路径之一。
	// 详细原因只写日志，运维在日志里照样看得到。
	h.GET("/health/ready", func(ctx context.Context, c *app.RequestContext) {
		db := globals.DB
		if db == nil || db.Pool == nil {
			hlog.CtxErrorf(ctx, "readiness 检查失败: 数据库未初始化")
			c.JSON(503, map[string]any{"status": "degraded"})
			return
		}
		if err := db.Pool.Ping(ctx); err != nil {
			hlog.CtxErrorf(ctx, "readiness 检查失败: 数据库 Ping 失败: %v", err)
			c.JSON(503, map[string]any{"status": "degraded"})
			return
		}
		c.JSON(200, map[string]any{"status": "ok"})
	})

	// 构建信息挂管理员鉴权：built_hash 是精确到 commit 的版本指纹，
	// 匿名暴露等于告诉扫描器"这台跑的正是哪个已知漏洞版本"。
	// authority 推不出来（不在 /api/v1/ 下），已在 middleware.adminAuthPathWhitelist 登记。
	h.GET("/build/info", middleware.AdminJWTAuth(), func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]any{
			"name":       cfg.Project.Name,
			"env":        cfg.Project.Env,
			"built_at":   cfg.BuiltAt,
			"built_hash": cfg.BuiltHash,
		})
	})

	// 本地存储静态文件服务。
	//
	// 必须给 PathRewrite，不能直接用 h.Static：Hertz 的 FS 默认把**完整**请求路径
	// 拼到 Root 后面，于是 /uploads/2026/x.png 会被找成 storage/uploads/uploads/2026/x.png，
	// 结果一律 404（"Cannot open requested path"）。
	// NewPathSlashesStripper(1) 去掉前缀那一段，路径才落到 Root 下面。
	// 之前没人发现是因为后台一直没有上传入口，/uploads 下压根没有文件。
	if cfg.Storage.Driver == "local" {
		uploads := h.Group("/uploads", uploadResponseHeaders())
		uploads.StaticFS("/", &app.FS{
			Root:               cfg.Storage.Local.RootPath,
			PathRewrite:        app.NewPathSlashesStripper(1),
			GenerateIndexPages: false, // 不生成目录索引，避免把别人的上传文件列出来
			// Compress 必须关。开启时 Hertz 的 FS 会把压缩结果**写成 Root 目录下的
			// .fasthttp.gz 兄弟文件**（不是内存缓存），也就是往用户上传目录里写新文件：
			//   - 上传目录是唯一可写目录，磁盘占用直接翻倍且没人清理；
			//   - 目录里凭空多出一批文件，与上传记录对不上，备份/迁移全乱。
			// 而 /uploads 的内容是图片和压缩包，本来就压不动；真要压交给前置 nginx。
			Compress: false,
		})
	}

	srv := &Server{
		hertz:  h,
		config: cfg,
	}

	// 注册 swagger
	if cfg.Server.SwaggerEnabled {
		srv.InstallSwagger()
	}
	return srv, nil
}

// inlineUploadExts 允许在浏览器里直接渲染的上传文件类型。
//
// 只有这几类图片给 inline —— 它们是后台配图、头像、工单附件的主要用途，
// 强制下载会把官网配图全变成下载框。其余一律 attachment。
//
// 必须与 storage.AllowedImageTypes 逐项对齐，这里直接引用它而不是抄一份：
// 两份名单曾经对不上——这里多出 .ico/.bmp/.avif，而上传侧根本不收这几种。
// 名单只要比上传白名单宽，就等于给"绕过上传接口落进 uploads 目录的文件"
// （旧数据、迁移进来的文件、其它写入路径）开了同源内联渲染的口子；
// .ico 尤其危险，浏览器会对它做 XML/HTML 嗅探。抄一份还必然随时间漂移。
var inlineUploadExts = storage.AllowedImageTypes

// clearPollutedContentType 清掉被 secure 中间件提前写进去的默认 Content-Type。
//
// 这是静态文件服务的一个隐蔽坑，症状是"商店整站显示成纯文本"：
//
//	secure 中间件在 c.Next() 之前就调 writeSecureHeaders 写安全头，它内部对
//	响应头做了一次 VisitAll；而 Hertz 的 ResponseHeader.ContentType() 在
//	noDefaultContentType=false 且类型为空时**会返回默认值 text/plain**，
//	于是这次遍历把 "text/plain; charset=utf-8" 实打实地写进了响应头。
//
//	随后 Hertz 的静态文件处理器（fs.go）是这么设类型的：
//	    hdr.SetNoDefaultContentType(true)
//	    if len(hdr.ContentType()) == 0 { ctx.SetContentType(ff.contentType) }
//	条件已经不成立 —— mime.TypeByExtension 算出来的正确类型被整个丢弃。
//
// 后果不只是"类型不好看"：配合同时下发的 nosniff，浏览器会**硬拦**
// text/plain 的 .css 与 .js（样式表和脚本正是 nosniff 强制生效的两个场景），
// 商店模板的 HTML 也会被当纯文本源码显示出来。
//
// API 路由不受影响，因为 c.JSON/c.Data 走 render.writeContentType，是无条件覆盖。
//
// 修法是在进静态处理器之前把这个假类型清掉，并关掉默认值，让 fs.go 的
// 判空分支重新成立、用它自己按扩展名算出的类型。
func clearPollutedContentType(c *app.RequestContext) {
	c.Response.Header.SetNoDefaultContentType(true)
	c.Response.Header.SetContentType("")
}

// uploadResponseHeaders 给 /uploads 下的静态文件加两个响应头。
//
// /uploads 提供的是**用户上传的**任意文件，域和后台/官网同源。没有这两个头时：
//   - 浏览器会对 Content-Type 做嗅探，一个被命名成 .png 的 HTML 文件会被当页面渲染，
//     其中的 <script> 拿到的就是本站 Cookie —— 上传接口直接变成存储型 XSS 入口；
//   - 即便类型正确，text/html、.svg（内含脚本）这类也会被直接渲染。
//
// nosniff 关掉嗅探；Content-Disposition 对非图片一律 attachment（下载而非渲染）。
// SVG 刻意不在 inline 白名单里：它是可执行的 XML，同源渲染就是 XSS。
func uploadResponseHeaders() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if uploadPathDenied(string(c.Path())) {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		clearPollutedContentType(c)
		c.Header("X-Content-Type-Options", "nosniff")
		ext := strings.ToLower(filepath.Ext(string(c.Path())))
		if inlineUploadExts[ext] {
			c.Header("Content-Disposition", "inline")
		} else {
			c.Header("Content-Disposition", "attachment")
		}
		c.Next(ctx)
	}
}

// uploadPrivateDirs 存储根目录下**不是**用户上传物、绝不能经 /uploads 匿名读到的子目录。
//
// 迁移向导（biz/handler/migration）把管理员上传的整库备份（.sql/.tar.gz，含全部客户
// 资料与密码哈希）落在 <RootPath>/migrations/ 下，分片临时件在其 .parts/ 里。
// 它们与头像、配图共用同一个根目录，而本静态服务把根目录整个对外——文件名
// 多半是"站名_日期.sql.gz"这类可猜的，猜中即拖库。这里按路径首段拦掉，
// 顺带把任何以 "." 开头的段（.parts、.fasthttp.gz 之类的内部文件）一起挡住。
var uploadPrivateDirs = map[string]bool{
	"migrations": true,
	// 工单附件等"先鉴权再下发"的私有文件（storage.PrivatePrefix），只能走业务下载接口
	"private": true,
}

// uploadPathDenied 判断 /uploads 请求路径是否落在私有子目录或点文件上。
//
// 按 path.Clean 之后的分段判断而非裸前缀：`/uploads/migrations`、`/uploads/migrations/`、
// `/uploads/./migrations/x` 都要拦，而 `/uploads/migrations-banner.png` 不该被误伤。
func uploadPathDenied(reqPath string) bool {
	clean := path.Clean("/" + reqPath)
	segs := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	// segs[0] 是 "uploads" 前缀本身
	for i, seg := range segs {
		if i > 0 && strings.HasPrefix(seg, ".") {
			return true
		}
		if i == 1 && uploadPrivateDirs[strings.ToLower(seg)] {
			return true
		}
	}
	return false
}

// RegisterRoutes 注册自定义路由
func (s *Server) RegisterRoutes(registerFunc func(*server.Hertz)) {
	registerFunc(s.hertz)
}

// Hertz 返回底层的 Hertz 服务器
func (s *Server) Hertz() *server.Hertz {
	return s.hertz
}

// Run 启动服务器，阻塞直到服务器停止；启动失败时返回错误。
//
// 原先用的是 hertz 的 Spin()：它把 h.Run() 丢进内部 goroutine，
// 监听错误交给 waitSignal 处理后就 return，本函数一律返回 nil。
// 于是最常见的部署事故——端口已被占用——会表现为"启动成功"：
// 进程活着、退出码 0，systemd/compose 判定健康，只有访问时才发现没服务。
//
// 改为直接调 h.Run()：bind 失败同步返回 error，由调用方（Application.Run）决定怎么死。
// 信号处理不再由 Spin 负责，改在 main 的 signal.NotifyContext 里等 ctx，
// 再走 Application.Shutdown → 本类型的 Shutdown → h.Shutdown，优雅关闭语义不变。
func (s *Server) Run() error {
	return s.hertz.Run()
}

// Shutdown 优雅地关闭服务器
//
// Hertz 已默认提供了优雅关闭，故此处无需处理信号
func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil || s.hertz == nil {
		return nil
	}
	return s.hertz.Shutdown(ctx)
}

// InstallSwagger 安装 swagger 文档端点
func (s *Server) InstallSwagger() {
	// 提供 swagger.json 静态文件
	s.hertz.GET("/swagger/doc.json", func(ctx context.Context, c *app.RequestContext) {
		c.Header("Content-Type", "application/json")
		c.Status(http.StatusOK)
		c.File("./docs/swagger.json")
	})

	// 注册 swagger UI
	s.hertz.GET("/swagger/*any", adaptor.HertzHandler(httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"), // 指定 swagger.json 的 URL
	)))
}

// corsAllowHeaders 跨域允许的请求头：站点自己列了清单（不是 *）时，把控制台每个请求都带的 X-Smart-Actor 补进去。
// 不补的话，升级后跨域部署的控制台每个请求都过不了预检。
func corsAllowHeaders(configured []string) []string {
	return corsAppendHeader(configured, middleware.ActorHeader)
}

// corsExposeHeaders 跨域暴露给前端读取的响应头：补上 X-Smart-Actor-Mismatch，
// 让跨域下载（responseType=blob 读不到 JSON 业务码）收到 409 时浏览器也能读到该头并整页重进。
func corsExposeHeaders(configured []string) []string {
	return corsAppendHeader(configured, middleware.ActorMismatchHeader)
}

func corsAppendHeader(configured []string, header string) []string {
	for _, h := range configured {
		h = strings.TrimSpace(h)
		if h == "*" || strings.EqualFold(h, header) {
			return configured
		}
	}
	return append(append([]string{}, configured...), header)
}
