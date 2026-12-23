package app

import (
	"Printf/backend_template/biz/handler/statuspage"
	"Printf/backend_template/biz/service/extplugin_service"
	"Printf/backend_template/biz/service/wasmplugin_service"
	"Printf/backend_template/internal/configrows"

	"context"
	"fmt"
	"sync/atomic"

	"Printf/backend_template/biz/handler/currencycfg"
	"Printf/backend_template/biz/handler/sitecms"
	"Printf/backend_template/biz/service/admin_entry"
	"Printf/backend_template/biz/service/admin_role_service"
	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/internal/builtintpl"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/observability"
	httppkg "Printf/backend_template/internal/server/hertz"
	kitexpkg "Printf/backend_template/internal/server/kitex"
	"Printf/backend_template/internal/webassets"
	"Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Options 控制应用装配行为。
type Options struct {
	HTTPModules         []HTTPModule
	ConfigMutator       func(*config.Config)
	DisableNotification bool
	DisableIdentity     bool
	DisableOAuthServer  bool
	DisableBilling      bool
	MigrationEntities   []migrate.Entity
}

// Application 封装应用级生命周期。
type Application struct {
	Runtime      *Runtime
	HTTPServer   *httppkg.Server
	KitexServer  *kitexpkg.Server
	HTTPModules  []HTTPModule
	Notification *NotificationDomain
	Identity     *IdentityDomain
	OAuthServer  *OAuthServerDomain
	Billing      *BillingEvents

	// shuttingDown 标记已进入主动关闭流程。HTTP 服务器停下来时据此区分
	// "被 Shutdown 停的"（正常）和"自己挂了/根本没起来"（必须让进程非零退出）。
	shuttingDown atomic.Bool

	// stopBackground 取消所有随进程存活的后台探测/巡检 goroutine
	// （目前是状态页探测）。没有它们就只能靠进程退出来"停"，
	// 而它们会在连接池已经关掉之后继续访问数据库。
	stopBackground context.CancelFunc
}

// New 初始化应用运行时、服务器和模块。
func New(opts Options) (*Application, error) {
	// 连库之前先把"库能不能用"这件事解决掉。
	//
	// 新装机器最常见的两类失败：库 / 用户还不存在（换了 PostgreSQL、面板里没建），
	// 以及 permission denied for schema public（PostgreSQL 15 起 public 模式不再允许
	// 普通用户建表，而面板建库只给库级 GRANT ALL ON DATABASE）。应用账号自己建不了
	// 自己、也给不了自己权限，所以用手上能有的特权身份去修（root 时用本机 postgres，
	// 或配置里给的 APP_DATABASE_SUPERUSER_URL），修好了就继续启动。
	// 必须在连库之前：以前排在连库之后，库或用户不存在时连库重试十次就退出了，
	// 「库不存在就建、用户不存在就建」从来没机会执行（2026-10-26 客户换装 PG14 后撞上）。
	runtime, err := NewRuntimeWithOptions(RuntimeOptions{
		ConfigMutator: opts.ConfigMutator,
		BeforeConnect: prepareDatabase,
	})
	if err != nil {
		return nil, err
	}

	// 文案默认编在二进制里（pkg/i18n/locales），这里只处理"现场指定了磁盘目录"
	// 的情况，且必须赶在**第一次 T() 之前**（bundleOnce 只加载一次）。
	// T() 找不到 key 时按设计回落成 key 本身，所以整份文案没加载上时，
	// 站内信/邮件正文会直接变成 "notice.xxx.subject" 这种裸 key 发给客户——
	// 开发库里已经积累了 679 条这样的消息，必须在启动时就让它显形。
	i18n.SetRootPath(runtime.Config.I18n.RootPath)
	if missing := i18n.Preload(); len(missing) > 0 {
		// 内嵌那份是编译期就在的，走到这里说明二进制本身有问题。
		hlog.Errorf("[I18N] 文案加载失败: %v —— 通知/站内信正文将退化为文案 key", missing)
	}

	if err := globals.RunMigrationsWithEntities(runtime.Config, runtime.DB, opts.MigrationEntities); err != nil {
		runtime.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	// 迁移清单里的表是不是都在（主人 Q72）：关了自动迁移、升级时又没跑 smart migrate 的站会缺新版本的表。
	// 只提醒不拦：日志里一段醒目的提示，后台首页（部署自检）一条红色提示。
	checkSchemaAtStartup(runtime.DB, opts.MigrationEntities)

	// 插件管理器：建 plugins 表并加载运行时启停/配置（须在迁移后、模块注册前）
	if err := globals.InitPluginManager(context.Background()); err != nil {
		runtime.Close()
		return nil, fmt.Errorf("init plugin manager: %w", err)
	}
	// 进程外插件：按库里的登记用缓存清单注册（不访问远端，第三方挂了不拖慢启动），
	// 之后每 5 分钟探一次活
	extplugin_service.LoadAll(context.Background())
	// WASM 插件：按库里启用的行编译注册（文件 sha256 不对的拒绝加载）
	wasmplugin_service.LoadAll(context.Background())
	// 两个后台循环（探活 / kv 清理）挂在下面的 backgroundCtx 上，Shutdown 时一起停

	// 内置模板释放到模板根目录并登记（须在迁移后：依赖 site_templates 表）。
	// 失败不阻断启动——没有内置模板顶多是站点用不了默认皮肤，不该让服务起不来。
	if err := builtintpl.Install(context.Background(), runtime.DB.Pool, templateAssetRoot()); err != nil {
		hlog.Warnf("内置模板安装失败（不影响启动）: %v", err)
	}

	// 出厂站点配置项：KV 表空着的话后台「站点信息」页只有一个保存按钮，
	// 运营看不出该填哪些键。只补键不覆盖值。
	sitecms.EnsureConfigDefaults(context.Background(), runtime.DB.Pool)
	sitecms.CleanupLegacyDemoContent(context.Background(), runtime.DB.Pool)
	// 「系统配置」页的可调参数（订单超时、日志保留期…）：老库升级上来也要能看到这些键
	configrows.Ensure(context.Background(), runtime.DB.Pool)
	// 推广返佣出厂默认关（主人 Q78）：从没用过返佣的库写 referral.enabled=false，只做一次。
	// 不看自动迁移开没开：返佣表在原社区版库里本来就有，关了自动迁移的站换上程序一启动返佣就生效（见函数注释）
	if did, err := referral_service.EnsureDefaultOff(context.Background(), runtime.DB.Pool); err != nil {
		hlog.Warnf("[REFERRAL] 推广返佣默认关这一步没做成（不影响启动，下次启动再试）: %v", err)
	} else if did != "" {
		hlog.Infof("[REFERRAL] %s", did)
	}

	// 官网 HTML 的品牌/SEO 注入读的是同一张 site_configs；webassets 不能反向
	// 依赖 handler 层，所以在这里把读取函数塞过去。
	webassets.SetNotFound(sitecms.PageNotFound)
	// 微信公众号网页授权域名的校验文件（JSAPI 支付）：后台填文件名，根目录直接能访问
	webassets.SetRootFile(wechatMPVerifyFile)
	webassets.LogStartup()

	// RBAC 启动三步（顺序在函数里写死）：数据卫生（清掉 menus 的历史垃圾、把 roles.menu 快照收敛成「已授权集合」）
	// → 新版本新增的接口权限点补进库（在线更新不跑 seed）→ 超管权限快照和存活权限点对齐。
	admin_role_service.EnsureRBACAtStartup(context.Background(), runtime.DB.Pool)

	// 出厂币种：表空着的话后台汇率页一个币种都选不了。只有 CNY 默认启用。
	currencycfg.EnsureCurrencyDefaults(context.Background(), runtime.DB.Pool)
	currencycfg.LoadBaseFromConfig(context.Background(), runtime.DB.Pool)

	// 系统内置邮件/短信模板：只补缺失行，运营改过的不动。
	notify_service.EnsureDefaults(context.Background(), runtime.DB.Pool)

	// 启动自检：把「配置得不对但不会报错」的项目大声念出来。
	// 密钥类问题已在 config 层 fail-closed，这里管的是不至于停服、
	// 但会让功能静默失效的那些（定时任务关着、限流关着、CORS 还是 localhost）。
	preflight(runtime.Config)

	// 授权：加载本地证书并启动后台续签。配置不对只警告不中断——
	// 否则"授权服务器地址填错"会升级成"整个系统起不来、后台也进不去"，
	// 管理员连改回来的机会都没有。
	// 管理后台入口码：没有就生成一个。新生成的只在这里打印一次，
	// 和初始密码一样 —— 不看日志就只能登录后去后台重新生成。
	entryCode, freshEntry := admin_entry.EnsureInitialized(context.Background())
	if freshEntry {
		hlog.Warnf("[ADMIN-ENTRY] 已生成管理后台入口码: %s  →  后台地址 /console/e/%s（只显示这一次）", entryCode, entryCode)
	}

	// 空系统首次启动：建超管账号并把登录信息打出来。放在入口码之后，
	// 好把「账号 + 密码 + 入口码」凑成一段完整的、能照着做的提示。
	firstRun(context.Background(), runtime.DB.Pool, runtime.Config, entryCode)

	// 旧版本按角色编号认超管，编号落在普通角色上的站要提醒站长；一个真超管都没有的也提醒。只提醒，不改权限。
	// 放在 firstRun 之后：全新安装的超管账号是那一步才建的
	admin_role_service.WarnNumberedSuperAdmin(context.Background(), runtime.DB.Pool, runtime.Config.Security.LegacySuperAdminRoleID)
	// 最低充值金额进「系统配置」，老站在线更新上来也能看到这一项
	asset_service.EnsureRechargeConfig(context.Background())

	// 状态页：新装系统种一组默认组件，并定时探测数据库/缓存/消息队列。
	// 探测挂在可取消的 ctx 上，Shutdown 时先停它再关连接池。
	statuspage.EnsureDefaults(context.Background())
	backgroundCtx, stopBackground := context.WithCancel(context.Background())
	statuspage.StartProbe(backgroundCtx)
	extplugin_service.StartHealthLoop(backgroundCtx)
	wasmplugin_service.StartMaintenance(backgroundCtx)

	if err := setupLicense(runtime.Config); err != nil {
		stopBackground()
		runtime.Close()
		return nil, err
	}
	logSuspendedPlugins()
	setupMarket(runtime.Config)

	if err := observability.Setup(runtime.Config); err != nil {
		stopBackground()
		runtime.Close()
		return nil, fmt.Errorf("setup observability: %w", err)
	}

	// 需在开始处理请求前设置，之后不再变更（reporter 只在类型对首次构建时触发）
	setupCopyDropWarn()

	var kitexServer *kitexpkg.Server
	if runtime.Config.Kitex.Enabled {
		kitexServer, err = kitexpkg.New(runtime.Config)
		if err != nil {
			stopBackground()
			_ = observability.Shutdown(context.Background())
			runtime.Close()
			return nil, fmt.Errorf("create kitex server: %w", err)
		}
	}

	httpServer, err := httppkg.New(runtime.Config)
	if err != nil {
		stopBackground()
		_ = observability.Shutdown(context.Background())
		runtime.Close()
		return nil, fmt.Errorf("create hertz server: %w", err)
	}

	var notificationDomain *NotificationDomain
	if !opts.DisableNotification {
		notificationDomain = ConfigureNotificationDomain(runtime)
	}

	var identityDomain *IdentityDomain
	if !opts.DisableIdentity {
		identityDomain, err = ConfigureIdentityDomain(runtime)
		if err != nil {
			stopBackground()
			_ = observability.Shutdown(context.Background())
			runtime.Close()
			return nil, fmt.Errorf("configure identity domain: %w", err)
		}
	}

	var oauthServerDomain *OAuthServerDomain
	if !opts.DisableOAuthServer {
		oauthServerDomain = ConfigureOAuthServerDomain(runtime)
	}

	var billingEvents *BillingEvents
	if !opts.DisableBilling {
		billingEvents = ConfigureBillingEvents(runtime)
		startOptionalJobs(runtime) // 可选模块（域名…）的定时任务，见 optional_modules.go
	}

	modules := opts.HTTPModules
	if len(modules) == 0 {
		modules = BuiltinHTTPModules()
	}

	for _, module := range modules {
		if module == nil {
			continue
		}
		if !module.Enabled(runtime.Config) {
			hlog.Infof("HTTP 模块已禁用: %s", module.Name())
			continue
		}
		hlog.Infof("注册 HTTP 模块: %s", module.Name())
		module.RegisterHTTP(httpServer.Hertz())
	}

	return &Application{
		Runtime:        runtime,
		HTTPServer:     httpServer,
		KitexServer:    kitexServer,
		HTTPModules:    modules,
		Notification:   notificationDomain,
		Identity:       identityDomain,
		OAuthServer:    oauthServerDomain,
		Billing:        billingEvents,
		stopBackground: stopBackground,
	}, nil
}

// Run 启动所有服务器。
//
// HTTP 服务器是阻塞运行的，这里放进 goroutine 后立即返回，
// 由调用方（各 main）继续等待 ctx 信号再调 Shutdown —— 与改造前 Spin() 的调用契约一致。
//
// 关键区别在于错误：Spin() 会把监听错误吞掉，端口被占用时进程仍以退出码 0 空转。
// 现在 HTTPServer.Run() 会把 bind 失败原样返回，非关闭流程中的失败一律 Fatal，
// 保证进程以非零码退出（与 kitex 服务器的处理方式一致）。
func (a *Application) Run() error {
	if a.KitexServer != nil {
		a.KitexServer.Run()
		// kitex 的监听错误由它的后台 goroutine 经 channel 送回来（那边不再 hlog.Fatal，
		// 否则 os.Exit 会跳过 HTTP 优雅关闭与连接池回收）。在这里统一决定怎么死，
		// 与 HTTP 服务器的处理保持一致。
		go func() {
			if err, ok := <-a.KitexServer.RunErr(); ok && err != nil && !a.shuttingDown.Load() {
				hlog.Fatalf("Kitex 服务器启动失败（端口被占用？）: %v", err)
			}
		}()
	}
	if a.HTTPServer == nil {
		return nil
	}
	go func() {
		if err := a.HTTPServer.Run(); err != nil && !a.shuttingDown.Load() {
			hlog.Fatalf("HTTP 服务器启动失败（端口被占用？）: %v", err)
		}
	}()
	return nil
}

// Shutdown 按顺序释放服务器和基础设施资源。
//
// 顺序不是随意的：**所有会碰数据库/缓存的后台任务必须先停干净，
// 最后才能调 Runtime.Close()（它关连接池）**。反过来的话，出账、扣费、
// 状态页探测会在连接池关掉之后继续跑，拿到的是"连接已关闭"错误，
// 事务不完整地中断，而日志上只是一次普通关机。
//
//	置位 → 停定时任务（等任务跑完）→ 停后台探测 → 停授权续签
//	→ 停 HTTP（不再收新请求）→ 停 WebSocket 事件循环 → 停 Kitex
//	→ 可观测性 → 连接池
func (a *Application) Shutdown(ctx context.Context) error {
	var firstErr error

	// 先置位：否则 HTTPServer.Run() 因关闭而返回时会被误判成启动失败并 Fatal。
	a.shuttingDown.Store(true)

	// 定时任务排在最前：Scheduler.Stop() 会等正在执行的任务跑完（最多 30s），
	// 这是唯一一个会长时间占着数据库连接的后台角色。
	if a.Runtime != nil && a.Runtime.CronScheduler != nil {
		a.Runtime.CronScheduler.Stop()
	}

	a.Billing.Shutdown()

	// 状态页探测等随进程存活的巡检 goroutine
	if a.stopBackground != nil {
		a.stopBackground()
	}

	// 授权管理器的后台续签循环（它会定时打授权服务器并写本地状态文件）
	if m := license.Global(); m != nil {
		m.Stop()
	}

	if a.HTTPServer != nil {
		if err := a.HTTPServer.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("shutdown hertz: %w", err)
		}
	}

	// WebSocket 事件循环必须停在 HTTP 服务器**之后**。
	//
	// 反过来的话，Hub 停了但连接还在：在途请求继续调 SendToUser/Broadcast，
	// 而 ReadPump/WritePump 收尾时的 Unregister 也没人接了。
	// （Register/Unregister/Broadcast 现在都会在 Hub 停止后直接返回而不是死等，
	// 但那是兜底；正确的顺序是先让 HTTP 层把连接和请求都收干净。）
	if commonWSHub != nil {
		commonWSHub.Stop()
	}

	if a.KitexServer != nil {
		if err := a.KitexServer.Stop(); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("shutdown kitex: %w", err)
		}
	}

	if err := observability.Shutdown(ctx); err != nil && firstErr == nil {
		firstErr = fmt.Errorf("shutdown observability: %w", err)
	}

	// 最后关连接池/缓存/MQ。Runtime.Close() 内部也会再调一次 CronScheduler.Stop()，
	// 那时任务早已停妥，是个空操作。
	if a.Runtime != nil {
		a.Runtime.Close()
	}

	return firstErr
}
