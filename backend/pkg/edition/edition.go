// Package edition 构建信息：这份程序报给外面的版本值，以及带没带官方收费插件。
//
// 2.6.3.0 起只有一个版本，核心功能全部开源（AGPL-3.0），不再分社区版 / 商业版：
//
//	go build .                    开源核心：全部功能，不含收费插件（开源仓库就是这样编的）
//	go build -tags paidplugins .  官方安装包：开源核心 + 闭源收费插件（靠授权证书里的 features 解锁）
//
// 两种构建报给授权 / 更新服务器的值都是 oss；差别只有「带不带收费插件」，由 PaidPlugins() 表示。
// 这是编译期常量，改配置、改环境变量都变不出收费插件。
//
// 怎么加收费插件、怎么检查它没进开源核心，见 docs/editions.md。
package edition

// OSS 2.6.3.0 起统一上报的版本值（回连、查更新、/site/version 都用它）。
// 老版本上报的 pro / community 只有授权服务器还认，本程序里不再出现。
const OSS = "oss"

// Name 上报的版本值，固定 oss。
func Name() string { return OSS }

// Label 界面上的版名。只有一个版本，不再显示版名，固定空串（字段留着是给没刷新的老页面看的）。
func Label() string { return "" }

// VersionLabel 界面与 --version 显示的版本，就是版本号。
func VersionLabel(version string) string { return version }

// PackageName 官方包名：smart-<版本>。只用于显示与打包，不参与任何校验。
func PackageName(version string) string { return "smart-" + version }

// PaidPlugins 二进制里有没有编进闭源收费插件：官方包（paidplugins 标签）为 true，从开源源码自己编的为 false。
func PaidPlugins() bool { return paidPlugins }

// 下面几个键对应可以在运行期整块关掉的模块（APP_MODULE_*_ENABLED），/site/version 据此如实报 false。
const (
	FeatureDomain           = "domain"
	FeatureMail             = "mail"
	FeatureAccessKey        = "access_key"
	FeatureInstanceTransfer = "instance_transfer"
	FeatureMigration        = "migration"
	// FeatureClassicConsole 经典版控制台，2.6.3.0 起整个拿掉，固定 false。
	FeatureClassicConsole = "classic_console"
)

// legacyFeatureKeys GET /api/v1/site/version 的 features 里一直有的键。
//
// 2.6.2.0 及以前这些是「商业版才有」的功能键，前端据此藏页面。现在功能全部都在，键保留、全部报 true：
// 升级后浏览器里没刷新的老页面还在读它，少一个键或报 false 都会把功能藏起来。不要再往这里加键，
// 也不要拿它做任何判断。
var legacyFeatureKeys = []string{
	FeatureDomain, FeatureMail, FeatureAccessKey, FeatureInstanceTransfer,
	"upstream", FeatureMigration, "reseller", "channel", "membership", "referral",
	"realname", "fapiao", "contract", "risk", "analytics", "oem_webhook",
	"tenant_limit", "approval_flow",
}

// Features /site/version 的 features：老键全部 true，经典版固定 false。每次返回一份新的，调用方可以改。
func Features() map[string]bool {
	out := make(map[string]bool, len(legacyFeatureKeys)+1)
	for _, k := range legacyFeatureKeys {
		out[k] = true
	}
	out[FeatureClassicConsole] = false
	return out
}
