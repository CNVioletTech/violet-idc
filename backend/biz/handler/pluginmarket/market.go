// Package pluginmarket 管理端插件市场：把商城目录、本机二进制、授权权益
// 三边的信息合起来，回答「这个插件我能不能用、不能用是缺哪一步」。
package pluginmarket

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/market"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/selfupdate"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

var client *market.Client

// Init 由 app 装配时调用。
func Init(c *market.Client) {
	client = c
	// 让「这个插件要不要授权」以市场目录为准（plugin.NeedsLicense）。
	// 注入而不是让 pkg/plugin 直接依赖 market：插件包是最底层的，
	// 反过来引用会把市场客户端拖进每个插件的依赖里。
	plugin.PaidLookup = func(slug string) (bool, bool) {
		if client == nil {
			return false, false
		}
		return client.Paid(slug)
	}
}

// item 一个插件在本机的完整状态。
//
// 三个布尔量缺一不可，因为「用不了」有三种完全不同的原因，
// 对应三种完全不同的操作：
//   - InBinary=false → 该升级主程序
//   - Entitled=false → 该去买
//   - Enabled=false  → 去插件配置里打开
//
// 只回一个「可用/不可用」的话，客户只能来问客服。
type item struct {
	market.Plugin
	// InBinary 本机二进制里有没有这段代码
	InBinary bool `json:"in_binary"`
	// Entitled 授权是否包含它
	Entitled bool `json:"entitled"`
	// Enabled 是否已启用
	Enabled bool `json:"enabled"`
	// NeedUpgrade 二进制里没有，且商城标了起始版本
	NeedUpgrade bool `json:"need_upgrade"`
	// Status 汇总状态，前端直接按它显示标签
	Status string `json:"status"`
	// Hint 一句话说明下一步该做什么
	Hint string `json:"hint"`
	// LocalTitle 本机 Manifest 里的标题。与商城标题不一致时说明
	// 二进制里的版本较旧，值得让人看见。
	LocalTitle string `json:"local_title,omitempty"`
}

// List GET /v1/admin/plugin-market?refresh=1
func List(ctx context.Context, c *app.RequestContext) {
	if client == nil || !client.Enabled() {
		utils.Ok(ctx, c, code.Success, map[string]any{
			"enabled": false,
			"message": "未配置插件市场地址（APP_LICENSE_SERVER_URL）",
		})
		return
	}
	out, svc, cur, warn, licWarn := buildItems(ctx, c.Query("refresh") == "1")
	utils.Ok(ctx, c, code.Success, map[string]any{
		"enabled": true, "list": out, "count": len(out),
		"version": cur,
		// warning 而不是 error：目录拉不到时仍然回缓存内容，
		// 页面照常显示，只是顶上挂一条提示。只说目录的事（「插件市场暂时不可达」）。
		"warning": warn,
		// license_warning：点「刷新」时顺带回连授权服务器没成功——连不上，还是被授权服务器拒了（吊销、域名不符……），
		// 两种说法不一样（联调问题 #5）。和 warning 分开放：被拒时目录其实是新拉的，不能说成「市场不可达」。
		"license_warning": licWarn,
		// 本站授权归属账号的售后服务档位（接口约定 7.2），只用来显示；没授权、授权不可用、服务端没给时为 null。
		// 档位名按看的人的语言挑（tier_names，接口约定 11.2）
		"service": parseService(svc, utils.RequestLang(ctx, c)),
	})
}

// marketAuth 拉目录时带不带本站授权（接口约定 7.2）：授权有效（正常 / 宽限中）才带授权码和域名，
// 好让授权服务器回「我的档位 + 折后价」；没启用授权、没激活、授权不可用时一律按公开目录拉（原价），页面照常。
func marketAuth() market.Auth {
	m := license.Global()
	if m == nil {
		return market.Auth{}
	}
	if st := m.Status(); st.State != license.StateActive && st.State != license.StateGrace {
		return market.Auth{}
	}
	return market.Auth{LicenseID: m.UpdateLicenseID(), Domain: m.Domain()}
}

// parseService 目录响应里的 service：只认对象、链接只认 http(s)（license.ParseService），档位名按语言挑。
func parseService(raw json.RawMessage, lang string) *license.Service {
	return license.ParseService(raw).ForLang(lang)
}

// UpgradeCount 需要升级主程序才能用上的插件数量（商城里有、本机二进制里没有，
// 且商城标注的起始版本高于当前版本）。给菜单角标用；走目录缓存，不主动刷新。
// 市场未配置时返回 0。
func UpgradeCount(ctx context.Context) int {
	if client == nil || !client.Enabled() {
		return 0
	}
	items, _, _, _, _ := buildItems(ctx, false)
	n := 0
	for i := range items {
		if items[i].NeedUpgrade {
			n++
		}
	}
	return n
}

// refreshLicenseTimeout 顺带回连授权服务器的超时。
//
// 比后台续签循环的 30 秒短：那边是无人值守的定时任务，慢一点无所谓；
// 这里后面站着一个正在等页面出来的人，宁可放弃刷新也不能让页面卡住。
const refreshLicenseTimeout = 10 * time.Second

// refreshEntitlements 回连一次授权服务器，把证书换成最新的。
//
// 为什么点「刷新」要连带做这件事：客户在商城买完插件、选好站点，回到这个
// 页面点「刷新」，他期待的是「我买的东西出现了」。但 Entitled 读的是**本地
// 缓存的证书**，而权益是在签发证书时才汇总进 features 的（auth 侧
// issuer.entitledFeatures）。只刷新商城目录的话，证书没变、entitled 还是
// false，页面照旧显示「尚未购买」—— 要等下一次例行回连，最长 14 天。
// 客户会以为是没买上，然后来找客服。
//
// 失败不影响出页面：拿缓存证书上的权益继续渲染，只是把原因写进 license_warning。
// 失败要分开说（联调问题 #5）：
//   - 没激活：没什么可刷新的，不提示（目录照常按原价显示）；
//   - 授权服务器明确拒绝（吊销、到期、域名 / 机器不符……）：授权服务器是连得上的，说成「连不上」会把人往网络上引，
//     要说清是授权出了问题、收费插件已按「授权不可用」处理、去哪儿看；
//   - 别的（网络不通、超时、对端异常）：才是「未能连上授权服务器」。
func refreshEntitlements(ctx context.Context) string {
	m := license.Global()
	if m == nil {
		return "" // 没启用授权，权益无从谈起
	}
	cctx, cancel := context.WithTimeout(ctx, refreshLicenseTimeout)
	defer cancel()
	return refreshWarning(m.Refresh(cctx), func(err error) {
		hlog.CtxWarnf(ctx, "[MARKET] 刷新授权失败，权益按本地证书显示: %v", err)
	})
}

// refreshWarning 回连授权服务器的结果 → 插件市场顶上那句话（空串 = 不提示）。单独拿出来好测。
func refreshWarning(err error, logf func(error)) string {
	switch {
	case err == nil, errors.Is(err, license.ErrNotActivated):
		return ""
	case license.IsRejected(err):
		logf(err)
		why := strings.TrimRight(strings.TrimSpace(err.Error()), "。.")
		if why == "" {
			why = "授权服务器没有说原因"
		}
		return "授权服务器拒绝了本站的授权（" + why + "）。授权不可用时收费插件已停用，" +
			"下面「是否已购买」按授权不可用显示；到「系统管理 → 系统授权」查看原因和怎么恢复，恢复后回到这里点「刷新」。"
	default:
		logf(err)
		return "未能连上授权服务器，「是否已购买」按本地证书显示，可能不是最新的。"
	}
}

// buildItems 拉目录并按本机状态标注每个插件；svc 是目录响应里本站的 service（原样）。
// licWarn 是点「刷新」时顺带回连授权服务器的结果（见 refreshEntitlements），warn 只管目录拉没拉到。
func buildItems(ctx context.Context, refresh bool) (out []item, svc json.RawMessage, cur string, warn string, licWarn string) {
	// 只在**显式刷新**时回连，不在每次打开页面时连：那是一次跨公网请求，
	// 挂在列表接口上会让页面平白慢一截，而权益并不会自己变。
	if refresh {
		licWarn = refreshEntitlements(ctx)
	}
	// 回连（上面）在前、取授权在后：刚激活 / 刚恢复的授权这次就能带上
	cat, listWarn := client.List(ctx, refresh, marketAuth())
	list, svc := cat.List, cat.Service
	warn = listWarn
	cur = currentVersion()

	out = make([]item, 0, len(list))
	for _, p := range list {
		it := item{Plugin: p}
		if lp, ok := plugin.Get(p.Slug); ok {
			it.InBinary = true
			it.LocalTitle = lp.Manifest().Title
		}
		// 免费插件不需要授权：市场把它标成免费，页面就不该显示「尚未购买」。
		// 二进制里有这个插件时，一律用与启用闸门同一个判定（plugin.NeedsLicense）——
		// 那边是单向加严的（清单标了付费，市场说免费也不放行）。两处各判各的话，
		// 会出现页面显示「已授权」、点「启用」却被拒的状态，客户只能来问客服。
		needsLicense := p.Paid
		if lp, ok := plugin.Get(p.Slug); ok {
			needsLicense = plugin.NeedsLicense(lp.Manifest())
		}
		it.Entitled = !needsLicense || license.Entitled(p.Slug)
		if globals.PluginManager != nil {
			it.Enabled = globals.PluginManager.IsEnabled(p.Slug)
		}
		// 只在能判定时才说「需要升级」。dev 版本与任何语义化版本比较
		// 都没有意义，二进制里没有也可能只是这个插件压根没进过发布。
		if !it.InBinary && p.Delivery != "wasm" && p.Delivery != "external" && p.SinceVersion != "" && cur != "" && cur != "dev" {
			it.NeedUpgrade = selfupdate.Compare(cur, p.SinceVersion) < 0
		}
		it.Status, it.Hint = describe(&it, cur)
		out = append(out, it)
	}
	return out, svc, cur, warn, licWarn
}

// describe 把三个布尔量翻译成「现在是什么状态、下一步做什么」。
func describe(it *item, cur string) (string, string) {
	switch {
	case !it.Entitled:
		if it.PriceCents > 0 {
			// 把完整流程说完。只说"购买后即可启用"的话，客户买完回到这里
			// 看到的还是「尚未购买」——权益是随证书下发的，不点刷新就要等
			// 下一次例行回连（最长 14 天）。少说这一句，客服就要多接一个电话。
			return "not_owned", "尚未购买。在商城购买时选择本站点的授权码，" +
				"回到这里点「刷新」即可生效。"
		}
		return "not_owned", "当前授权不包含该插件，请联系服务商开通。"
	case !it.InBinary && it.Delivery == "wasm":
		return "installable", "该插件是 WASM 插件，点「安装」即可从市场下载、验签并安装，不用升级主程序。"
	case !it.InBinary && it.Delivery == "external":
		hint := "该插件是开发者自己部署的外部服务：在「插件管理 › 添加外部插件」填服务地址与签名密钥接入。"
		if it.InstallHint != "" {
			hint += " 安装说明：" + it.InstallHint
		}
		return "external", hint
	case !it.InBinary && it.NeedUpgrade:
		return "need_upgrade",
			"已获取，但当前程序版本（" + cur + "）尚不包含该插件，" +
				"请先升级到 " + it.SinceVersion + " 或更高版本。"
	case !it.InBinary:
		// 版本比不出来（dev 版，或商城没标起始版本）。但只要知道起始版本
		// 就该说出来 —— 信息就在手上，不说等于让人去猜。
		if it.SinceVersion != "" {
			return "need_upgrade",
				"已获取，但当前程序里没有这个插件。该插件需要 " +
					it.SinceVersion + " 或更高版本的主程序（当前 " + cur + "）。"
		}
		return "need_upgrade",
			"已获取，但当前程序里没有这个插件。请检查是否需要升级主程序。"
	case !it.Enabled:
		return "owned", "已获取且程序已包含，去「插件配置」启用并填写参数。"
	default:
		return "enabled", "已启用。"
	}
}

// Detail GET /v1/admin/plugin-market/:slug
func Detail(ctx context.Context, c *app.RequestContext) {
	if client == nil || !client.Enabled() {
		utils.Ok(ctx, c, code.Success, map[string]any{"enabled": false})
		return
	}
	slug := c.Param("slug")
	p, docs, svc, err := client.Detail(ctx, slug, marketAuth())
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	it := item{Plugin: *p}
	needsLicense := p.Paid
	if lp, ok := plugin.Get(p.Slug); ok {
		it.InBinary = true
		it.LocalTitle = lp.Manifest().Title
		needsLicense = plugin.NeedsLicense(lp.Manifest())
	}
	// 与列表页同一判定。此前这里少了「免费插件直接算已授权」那一半，
	// 于是同一个免费插件在列表里是「可用」、点进详情变成「尚未购买」。
	it.Entitled = !needsLicense || license.Entitled(p.Slug)
	if globals.PluginManager != nil {
		it.Enabled = globals.PluginManager.IsEnabled(p.Slug)
	}
	cur := currentVersion()
	if !it.InBinary && p.SinceVersion != "" && cur != "" && cur != "dev" {
		it.NeedUpgrade = selfupdate.Compare(cur, p.SinceVersion) < 0
	}
	it.Status, it.Hint = describe(&it, cur)

	utils.Ok(ctx, c, code.Success, map[string]any{
		"enabled": true, "data": it, "docs": docs, "version": cur,
		"service": parseService(svc, utils.RequestLang(ctx, c)),
	})
}

// Doc GET /v1/admin/plugin-market/:slug/docs/:doc
func Doc(ctx context.Context, c *app.RequestContext) {
	if client == nil || !client.Enabled() {
		utils.Ok(ctx, c, code.Success, map[string]any{"enabled": false})
		return
	}
	d, err := client.DocContent(ctx, c.Param("slug"), c.Param("doc"))
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, d)
}

func currentVersion() string {
	if globals.Cfg != nil && strings.TrimSpace(globals.Cfg.Project.Version) != "" {
		return globals.Cfg.Project.Version
	}
	return buildinfo.Version
}
