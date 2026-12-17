package app

import (
	"fmt"
	"strings"

	"Printf/backend_template/biz/handler/pluginmarket"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/market"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// setupLicense 装配授权管理器。
//
// 2.6.3.0 起授权只管在线更新和收费插件，所以这里任何一步装不上都**只警告、不拦启动**：
// 后果只是「不能在线更新、收费插件用不了」，不是「白送了什么」，没有理由让站点起不来。
// （2.6.2.0 及以前的商业版缺公钥 / 缺域名时在非 local 环境拒绝启动，那是因为当时授权还管着全站功能。）
func setupLicense(cfg *config.Config) error {
	if !cfg.License.Enabled {
		return nil
	}

	// 编译期注入的内置公钥优先，且不接受 env 覆盖：
	// APP_LICENSE_PUBLIC_KEY 是环境变量，能改 env 的人就能换掉信任根，
	// 自签一张永久授权——那这套授权等于没有。
	// 内置公钥为空（从源码自己编的）时才回落到 env。
	pub := license.BuiltinPublicKey
	if pub != "" {
		if cfg.License.PublicKey != "" && cfg.License.PublicKey != pub {
			hlog.Warnf("[LICENSE] 已内置编译期公钥，APP_LICENSE_PUBLIC_KEY 被忽略" +
				"（环境变量不得覆盖信任根）")
		}
	} else {
		pub = cfg.License.PublicKey
	}

	if pub == "" {
		return licenseSetupFailure(cfg, "已启用授权但未配置公钥（APP_LICENSE_PUBLIC_KEY "+
			"或编译期 -X ...BuiltinPublicKey），授权没有装上")
	}

	// 授权绑域名：没配本站域名时管理器照装，激活时会明确提示去填 APP_LICENSE_DOMAIN。
	if strings.TrimSpace(cfg.License.Domain) == "" {
		hlog.Warnf("[LICENSE] 未配置本站域名（APP_LICENSE_DOMAIN）：授权码激活不了，在线更新和收费插件不可用（其余功能照常）")
	}

	m, err := license.New(license.Options{
		Product:   cfg.License.Product,
		PublicKey: pub,
		ServerURL: cfg.License.ServerURL,
		Domain:    cfg.License.Domain,
		Version:   projectVersion(cfg),
		StatePath: cfg.License.StatePath,
	})
	if err != nil {
		return licenseSetupFailure(cfg, fmt.Sprintf("授权初始化失败（公钥非法？）: %v", err))
	}
	license.SetGlobal(m)
	license.LogStartup()
	m.Start()
	return nil
}

// licenseSetupFailure 授权装不上：只警告，站点照常起来。
func licenseSetupFailure(_ *config.Config, msg string) error {
	hlog.Warnf("[LICENSE] %s（在线更新与收费插件不可用，其余功能照常）", msg)
	return nil
}

// logSuspendedPlugins 启动时把「开着但因为授权不可用而停用」的收费插件打进日志。
// 这类站点的管理员最需要第一眼看到：微信支付这类停了，客户是付不了款的。
func logSuspendedPlugins() {
	if globals.PluginManager == nil {
		return
	}
	sus := globals.PluginManager.SuspendedPlugins()
	if len(sus) == 0 {
		return
	}
	names := make([]string, 0, len(sus))
	newOnly := false
	for _, p := range sus {
		names = append(names, p.Title+"("+p.Name+")")
		newOnly = newOnly || p.Type == plugin.TypeProvisioner || p.Type == plugin.TypeRegistrar || p.Type == plugin.TypeMailProvider
	}
	why := "授权不可用"
	if license.Global() == nil {
		why = "本部署没有启用授权"
	} else if st := license.CurrentStatus(); st.Message != "" {
		why = st.Message
	}
	note := ""
	if newOnly {
		note = "开通类、注册商、邮箱服务商插件只暂停新开通 / 新注册，已开通的实例、已有域名和邮箱照常续费和管理；"
	}
	hlog.Warnf("[LICENSE] 这些收费插件已停用（%s开关没动，授权恢复后自动恢复）：%s。原因：%s",
		note, strings.Join(names, "、"), why)
}

// setupMarket 装配插件市场客户端。
//
// 与授权同一台服务器（同一仓库的两组接口），所以复用 ServerURL。
// 授权没开也可以只配市场地址 —— 从源码自建的部署照样该能浏览插件目录。
func setupMarket(cfg *config.Config) {
	if cfg.License.ServerURL == "" {
		return
	}
	pluginmarket.Init(market.New(cfg.License.ServerURL, cfg.License.Product))
}

// projectVersion 当前版本。env 优先于编译期注入值，
// 便于在不重新编译的情况下测试升级流程。
func projectVersion(cfg *config.Config) string {
	if cfg.Project.Version != "" {
		return cfg.Project.Version
	}
	return buildinfo.Version
}
