package app

import (
	"fmt"
	"strings"

	"Printf/backend_template/biz/handler/pluginmarket"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/market"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// setupLicense 装配授权管理器。
//
// 「授权服务器地址填错」这类运行期配置问题仍然只警告不中断：把它升级成
// 启动失败，管理员连后台都进不去，也就没法改回来。
//
// 但**公钥**不属于这一类——它是整个授权校验的信任根。公钥缺失或非法时
// 授权校验会被整体跳过，功能限制、到期停服、只读降级统统失效，
// 而进程照常起来、日志里只有一行 Warn，没人会注意到。所以非 local 环境
// 一律 fail-closed：起不来，比"以为在收费其实全免费"要好。
// local 保持警告，本地开发不该被授权卡住。
func setupLicense(cfg *config.Config) error {
	if !cfg.License.Enabled {
		return nil
	}

	// 编译期注入的内置公钥优先，且不接受 env 覆盖：
	// APP_LICENSE_PUBLIC_KEY 是环境变量，能改 env 的人就能换掉信任根，
	// 自签一张永久授权——那这套授权等于没有。
	// 内置公钥为空（开源/自建部署）时才回落到 env。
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
			"或编译期 -X ...BuiltinPublicKey），授权校验将被整体跳过")
	}

	// 域名绑定是必填项，与公钥同级 fail-closed。
	//
	// 留空时证书只绑机器码，同一份授权原样复制到另一台机器就能用
	// （换机器只需要机器码对得上，而机器码在虚拟化环境里并不难凑）。
	// 原先这里只在 preflight 里打一条警告，而 install.sh 生成的
	// backend.env 又恰好把它留空 —— 结果是"默认不绑域名"，
	// 一道拦截形同虚设。
	if strings.TrimSpace(cfg.License.Domain) == "" {
		if edition.IsCommunity() {
			// 社区授权本来就绑域名：管理器照装，激活时会明确提示去填 APP_LICENSE_DOMAIN
			hlog.Warnf("[LICENSE] 未配置本站域名（APP_LICENSE_DOMAIN）：社区授权码激活不了，在线更新不可用")
		} else {
			return licenseSetupFailure(cfg, "已启用授权但未配置本站域名（APP_LICENSE_DOMAIN），"+
				"授权将只绑机器码、可被复制到别的站点。填对外访问的域名后重启")
		}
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

// licenseSetupFailure 按环境决定「公钥装不上」是致命还是警告。
//
// 社区版构建一律只警告：授权在社区版里只管在线更新与已购插件，装不上的后果是
// 「不能在线更新、收费插件锁着」，不是「白送商业功能」，没有理由让站点起不来。
func licenseSetupFailure(cfg *config.Config, msg string) error {
	if edition.IsCommunity() {
		hlog.Warnf("[LICENSE] %s（社区版：在线更新与收费插件不可用，其余功能照常）", msg)
		return nil
	}
	if cfg.Project.Env == "local" {
		hlog.Warnf("[LICENSE] %s（local 环境，仅警告）", msg)
		return nil
	}
	return fmt.Errorf("license: %s", msg)
}

// setupMarket 装配插件市场客户端。
//
// 与授权同一台服务器（同一仓库的两组接口），所以复用 ServerURL。
// 授权没开也可以只配市场地址 —— 开源部署照样该能浏览插件目录。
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
