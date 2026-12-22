// Package plugin 管理端插件管理接口（列表 / 启停 / 配置）。
// 手写路由，见 internal/app/common_routes.go 注册。
package plugin

import (
	"Printf/backend_template/biz/service/extplugin_service"
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/asset_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

var (
	errNoOptionSource = errors.New("该插件不支持动态选项/镜像同步")
	errNodeRequired   = errors.New("缺少 node 参数")
)

// pluginView 列表项：清单 + 运行时状态（密钥类配置不回显值，只标记是否已填）。
type pluginView struct {
	plugin.Manifest
	Enabled bool              `json:"enabled"`
	Config  map[string]string `json:"config"`
	// External 进程外插件（后台登记的第三方 HTTP 服务），版本随远端清单走
	External bool `json:"external"`
	// SwitchedOn 库里的启用开关（管理员点的那个）。Enabled 是「现在生效吗」：
	// 收费插件授权不可用时 SwitchedOn=true、Enabled=false——开关没动，授权恢复后自动恢复。
	SwitchedOn bool `json:"switched_on"`
	// LicenseBlocked 收费插件、现在没有可用的授权。列表里要标「授权不可用，已停用」，
	// 启用按钮点不了（关闭永远可以点）。开着的按运行时实际（Enabled 是 false 才算），
	// 关着的按能不能开。
	LicenseBlocked bool `json:"license_blocked"`
	// LicenseMessage LicenseBlocked 时给管理员看的一句话。
	LicenseMessage string `json:"license_message,omitempty"`
}

// ListPlugins GET /v1/admin/plugins?type=payment
func ListPlugins(ctx context.Context, c *app.RequestContext) {
	typeFilter := string(c.Query("type"))
	var plugins []plugin.Plugin
	if typeFilter != "" {
		plugins = plugin.ByType(plugin.Type(typeFilter))
	} else {
		plugins = plugin.All()
	}

	list := make([]pluginView, 0, len(plugins))
	for _, p := range plugins {
		mf := p.Manifest()
		// 收费插件、现在没有可用的授权：
		//   - 没买的（证书里没有，库里也没开过、没存过配置）不列：列了客户会以为是自己配不对，其实是没买；
		//   - 买过的要列出来并标授权不可用，不能让它从列表里凭空消失：用过的（库里有启用记录或配置），
		//     以及最后一份验过签的证书里有、但从没启用过的（第四批 5：吊销后授权页列着它，插件管理里却没有）。
		// 内置免费的一直在。
		// 「买没买」按插件市场的口径（plugin.NeedsLicense，和启用开关 allowToggle 一致）。
		unowned := plugin.NeedsLicense(mf) && !license.Entitled(mf.Name)
		if unowned && !inCert(mf.Name) && (globals.PluginManager == nil || !globals.PluginManager.HasRecord(mf.Name)) {
			continue
		}
		v := pluginView{Manifest: mf, Config: map[string]string{}, External: plugin.IsExternal(mf.Name)}
		if globals.PluginManager != nil {
			v.Enabled = globals.PluginManager.IsEnabled(mf.Name)
			v.SwitchedOn = globals.PluginManager.SwitchedOn(mf.Name)
			// 「已停用」按实际：开着的看运行时闸门（只信清单的 RequiresLicense，plugin.RuntimePaid）——
			// 市场标收费、清单没标的第三方插件授权不可用时照常在跑，不能标「授权不可用，已停用」（复查 smart-4）；
			// 关着的看能不能开（没买开不了，开关置灰）。
			blocked := !plugin.Licensed(mf)
			if !v.SwitchedOn {
				blocked = unowned
			}
			if blocked {
				v.LicenseBlocked = true
				reason := plugin.SuspendedReasonOf(mf)
				if !v.SwitchedOn {
					// 开关关着的（包括买了从没启用过的）谈不上「已停用」：只是授权恢复前开不了（第四批 5）
					reason = reasonEnableLocked
				}
				v.LicenseMessage = reason + "。" + licenseHint()
			}
			cfg := globals.PluginManager.Config(mf.Name)
			// 密钥类不回显明文，只用占位标记"已配置"
			secret := map[string]bool{}
			for _, f := range mf.ConfigSchema {
				if f.Secret {
					secret[f.Key] = true
				}
			}
			for k, val := range cfg {
				if secret[k] && val != "" {
					v.Config[k] = "******"
				} else {
					v.Config[k] = val
				}
			}
		}
		list = append(list, v)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// ListPaymentMethods GET /v1/payment-methods[?scene=pc|mobile|wechat|alipay]
// 用户端可用支付方式：已启用的 payment 插件 + 余额。不含任何配置项。
//
// 分产品的渠道（支付宝、微信，需求表 #4）按设备场景（scene 参数，没带按 User-Agent 推）
// 说清这台设备上会用哪种产品（product）；一个能用的都没有时 available=false、hint 说原因，
// 前端置灰并显示 hint，不要让客户点了才报错（例如微信只开了 JSAPI，电脑浏览器里付不了）。
func ListPaymentMethods(ctx context.Context, c *app.RequestContext) {
	type method struct {
		Name      string `json:"name"`
		Title     string `json:"title"`
		Manual    bool   `json:"manual"`            // 线下渠道：需人工/外部确认到账
		Product   string `json:"product,omitempty"` // 这台设备上会用的支付产品（分产品的渠道才有）
		Available bool   `json:"available"`         // 这台设备上能不能用
		Hint      string `json:"hint,omitempty"`    // 不能用时给客户看的原因
	}
	scene := plugin.ResolveScene(string(c.Query("scene")), string(c.UserAgent()))
	list := []method{{Name: "balance", Title: "余额支付", Available: true}}
	hasOffline := false
	for _, p := range plugin.ByType(plugin.TypePayment) {
		mf := p.Manifest()
		if globals.PluginManager != nil && !globals.PluginManager.IsEnabled(mf.Name) {
			continue
		}
		// 外部插件服务探活离线：结账页不列它，客户点「去支付」只会撞一个打不开的服务
		if plugin.IsExternal(mf.Name) && extplugin_service.IsOffline(mf.Name) {
			continue
		}
		hasOffline = hasOffline || mf.Name == "offline"
		m := method{
			Name:      mf.Name,
			Title:     mf.Title,
			Manual:    globals.ManualPaymentMethod(mf.Name),
			Available: true,
		}
		if pl, ok := p.(plugin.ProductLister); ok {
			if m.Product, m.Hint = pl.ProductFor(scene); m.Product == "" {
				m.Available = false
			}
		}
		list = append(list, m)
	}
	// 兜底：支付宝/微信等在线网关一个都没启用时，补上对公转账，保证总有一条收款路径
	if !hasOffline && globals.OfflineFallback() {
		if p, ok := plugin.Get("offline"); ok {
			list = append(list, method{Name: "offline", Title: p.Manifest().Title, Manual: true, Available: true})
		}
	}
	// 最低充值金额一并下发（充值页据此校验与提示；"0" = 不限制）
	utils.Ok(ctx, c, code.Success, map[string]any{
		"list":                list,
		"recharge_min_amount": money.Format(asset_service.RechargeMinAmount(ctx)),
	})
}

// licenseHint 收费插件为什么用不了、怎么恢复（接在「该插件的授权不可用，已停用」后面）。
// reasonEnableLocked 收费插件开关关着、现在没有可用的授权时的说法（后台插件列表用）：不说「已停用」，它本来就没开。
const reasonEnableLocked = "该插件的授权不可用，授权恢复后才能启用"

// inCert 最后一份验过签的证书 features 里有没有这个插件（买过）。授权不可用（吊销、域名不符、证书过期）时
// 证书还在、features 照样能说明买过什么；没激活、本地证书验签失败时没有 features。
// 只用来决定列不列、怎么说，能不能用一律问 license.Entitled。
func inCert(name string) bool {
	for _, f := range license.CurrentStatus().Features {
		if f == name {
			return true
		}
	}
	return false
}

func licenseHint() string {
	if license.Global() == nil {
		return "本部署没有启用授权：启用授权并激活后自动恢复"
	}
	st := license.CurrentStatus()
	switch st.State {
	case license.StateUnlicensed:
		return "还没有激活授权：到「系统管理 → 系统授权」激活后自动恢复"
	case license.StateUnavailable:
		return st.Message
	}
	return "当前授权里没有这个插件（没买，或者按月买的到期了）：续上后点「立即验证」即可恢复"
}

// SetEnabled POST /v1/admin/plugins/:name/enable | /disable
func setEnabled(ctx context.Context, c *app.RequestContext, enabled bool) {
	name := c.Param("name")
	p, ok := plugin.Get(name)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if !allowToggle(p.Manifest(), enabled, license.Entitled) {
		utils.Error(ctx, c, code.LicenseNoFeature)
		return
	}
	if globals.PluginManager == nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	// 业务闸门（如外部注册商插件须先确认证件外发），见 pkg/plugin/enable_guard.go
	if enabled {
		if err := plugin.CheckEnable(ctx, p); err != nil {
			var ge *plugin.GuardError
			if errors.As(err, &ge) {
				utils.ErrorWithData(ctx, c, ge.Code, ge.Data)
				return
			}
			utils.ErrorDetail(ctx, c, code.UpdateFailed, err.Error())
			return
		}
	}
	if err := globals.PluginManager.SetEnabled(ctx, name, enabled); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

func EnablePlugin(ctx context.Context, c *app.RequestContext)  { setEnabled(ctx, c, true) }
func DisablePlugin(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, false) }

// GetOptions GET /v1/admin/plugins/:name/options?field=os&region=1&node=5
// 供 provisioner 等实现了 plugin.OptionSource 的插件动态字段拉取下拉选项。
// 除 field 外的所有 query 参数作为上游依赖值传给插件（如 os 依赖 region+node）。
func GetOptions(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	p, ok := plugin.Get(name)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	// endpoint_id：按接入点绑定配置取选项（不同集群的节点/镜像各不相同）
	if eidStr := c.Query("endpoint_id"); eidStr != "" {
		if eid, err := strconv.ParseInt(string(eidStr), 10, 64); err == nil && eid > 0 {
			if bound, ok2 := globals.ProvisionerPluginForEndpoint(ctx, name, eid); ok2 {
				p = bound
			}
		}
	}
	src, ok := p.(plugin.OptionSource)
	field := string(c.Query("field"))
	if !ok || field == "" {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []plugin.Option{}})
		return
	}
	params := map[string]string{}
	c.QueryArgs().VisitAll(func(k, v []byte) {
		if key := string(k); key != "field" && key != "endpoint_id" {
			params[key] = string(v)
		}
	})
	opts, err := src.Options(ctx, field, params)
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if opts == nil {
		opts = []plugin.Option{}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": opts})
}

// GetProductSpecs GET /v1/admin/plugins/:name/product-specs?upstream_pid=12&endpoint_id=3
//
// 建商品时预览上游商品的可配置项（CPU / 内存 / 系统…及各自的可选值），
// 给「固定配置项」做成下拉，不用运营手写 JSON。除 endpoint_id 外的 query
// 参数原样作为商品参数交给插件（插件按自己的键取上游商品 id）。
func GetProductSpecs(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	p, ok := plugin.Get(name)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	eid := int64(0)
	if eidStr := c.Query("endpoint_id"); eidStr != "" {
		eid, _ = strconv.ParseInt(string(eidStr), 10, 64)
	}
	if bound, ok2 := globals.ProvisionerPluginForEndpoint(ctx, name, eid); ok2 {
		p = bound
	}
	src, ok := p.(plugin.ProductSpecSource)
	if !ok {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []plugin.ProductSpec{}, "supported": false})
		return
	}
	params := map[string]any{}
	c.QueryArgs().VisitAll(func(k, v []byte) {
		if key := string(k); key != "endpoint_id" {
			params[key] = string(v)
		}
	})
	specs, err := src.ListProductSpecs(ctx, params)
	if err != nil {
		c.JSON(200, utils.ApiResult{Code: code.InvalidRequest, Message: err.Error()})
		return
	}
	if specs == nil {
		specs = []plugin.ProductSpec{}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": specs, "supported": true})
}

// SyncImages POST /v1/admin/plugins/:name/sync-images  body: {"region":"1","node":"10"}
// 拉取该 provisioner 在指定区域/节点的全部镜像并整体入库（按节点归类），
// 供客户下单时选择系统。复用插件的 OptionSource.Options("os", ...)。
func SyncImages(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	p, ok := plugin.Get(name)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var body struct {
		Region     string `json:"region"`
		Node       string `json:"node"`
		EndpointId int64  `json:"endpoint_id"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 按接入点绑定配置同步（不同集群镜像各不相同）
	if body.EndpointId > 0 {
		if bound, ok2 := globals.ProvisionerPluginForEndpoint(ctx, name, body.EndpointId); ok2 {
			p = bound
		}
	}
	src, ok := p.(plugin.OptionSource)
	if !ok {
		utils.BadRequest(ctx, c, errNoOptionSource)
		return
	}
	if body.Node == "" {
		utils.BadRequest(ctx, c, errNodeRequired)
		return
	}
	opts, err := src.Options(ctx, "os", map[string]string{"region": body.Region, "node": body.Node})
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	imgs := make([]globals.CloudImage, 0, len(opts))
	for _, o := range opts {
		imgs = append(imgs, globals.CloudImage{OsId: o.Value, OsName: o.Label})
	}
	n, err := globals.ReplaceCloudImages(ctx, name, body.Region, body.Node, imgs)
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"count": n})
}

// SaveConfig PUT /v1/admin/plugins/:name/config  body: {"config": {...}}
// 密钥类字段传占位 ****** 表示"不修改"，保留原值。
func SaveConfig(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	p, ok := plugin.Get(name)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if globals.PluginManager == nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	var body struct {
		Config map[string]string `json:"config"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 合并：密钥字段收到占位符则保留原值
	old := globals.PluginManager.Config(name)
	secret := map[string]bool{}
	secretLabel := map[string]string{}
	for _, f := range p.Manifest().ConfigSchema {
		if f.Secret {
			secret[f.Key] = true
			secretLabel[f.Key] = f.Label
		}
	}
	// 出站地址（base_url / api_url）改了，库里的密钥就不能沿用：密钥回传掩码、或者干脆没传而库里存着的，
	// 要求重新填写，什么都不改（cr-1210 sec-05，与接入点安全检查第 4 条同一条规则）。否则把易支付 base_url
	// 换成别人的服务器、密钥留掩码，之后一次查单就会带着库里的商户 key 去连新地址。只按地址类的键判断：
	// 改开关、商户号之类不逼着重填密钥。地址类的键见 netguard.PluginAddressKeys：出站地址 base_url / api_url，
	// 邮件插件的 SMTP 主机 host，西部数码的接口地址 api_base、实名资料上传地址 upload_url。
	// 比的是「实际生效的地址」：库里没存（一直用默认值）时按插件声明的默认值比，前端把默认值原样回填不算改了地址。
	defaults := map[string]string{}
	for _, f := range p.Manifest().ConfigSchema {
		defaults[f.Key] = f.Default
	}
	effective := func(k, v string) string {
		if v = strings.TrimSpace(v); v == "" {
			return strings.TrimSpace(defaults[k])
		}
		return v
	}
	for _, uk := range netguard.PluginAddressKeys() {
		v, sent := body.Config[uk]
		if !sent || effective(uk, v) == effective(uk, old[uk]) {
			continue
		}
		var reenter []string
		for k := range secret {
			sv, sentSecret := body.Config[k]
			if (sentSecret && sv == "******") || (!sentSecret && old[k] != "") {
				reenter = append(reenter, secretLabel[k])
			}
		}
		if len(reenter) > 0 {
			sort.Strings(reenter)
			utils.ErrorDetail(ctx, c, code.EndpointSecretReentry,
				fmt.Sprintf("插件 %s 的 %s 改了，请重新填写：%s", name, uk, strings.Join(reenter, "、")))
			return
		}
	}
	// 以旧配置为基底做合并，而不是拿请求里的 config 整份覆盖。
	//
	// 覆盖语义下，前端漏传任何一个键（表单没渲染该字段、新增字段前端还没跟上、
	// 只想改一项就只提交了一项）都会把它静默删掉。插件配置里放的是 API Key、
	// 网关地址这类东西，丢一个键就是渠道整个不可用，而且没有任何痕迹指向这次保存。
	// 合并让"漏传 = 不改"；要清空某个键，显式传空串。
	merged := make(map[string]string, len(old)+len(body.Config))
	for k, v := range old {
		merged[k] = v
	}
	for k, v := range body.Config {
		// 密钥字段收到占位符 = "这个我没改"，保留旧值
		if secret[k] && v == "******" {
			continue
		}
		merged[k] = v
	}
	// 出站地址过 SSRF 校验（base_url / api_url）。
	//
	// 这些值会被 provisioner / 支付插件直接拿去发请求，填
	// http://100.100.100.200/latest/meta-data/ 就能让本服务去读云元数据里的
	// 临时凭据。校验放在写入侧：插件多、请求点更多，逐个补必然漏一个，
	// 而配置入口只有这里和开通接入点两处。
	// 自建内网的开通/支付网关请设 APP_PLUGIN_ALLOW_PRIVATE_URL=true。
	if err := netguard.ValidatePluginConfigURLs(ctx, merged); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if err := globals.PluginManager.SetConfig(ctx, name, merged); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// allowToggle 判断是否允许改变插件的启用状态。
//
// 抽成纯函数是为了能测 —— 这是「没买也能用」与「买了用不了」之间的
// 那条线，两边错了都很糟，而 handler 本身很难单测。
//
// entitled 由调用方注入（生产是 license.Entitled），测试里可替换。
func allowToggle(mf plugin.Manifest, enabling bool, entitled func(string) bool) bool {
	// 免费/内置插件不受授权约束。是否付费以插件市场为准（plugin.NeedsLicense），
	// 市场没配或拉不到时才用清单里的默认值。
	if !plugin.NeedsLicense(mf) {
		return true
	}
	// 只在**启用**时拦。授权没了以后还得让人能把插件关掉，
	// 否则会卡在一个改不了的状态里 —— 想关关不掉，想开也开不了。
	if !enabling {
		return true
	}
	return entitled(mf.Name)
}
