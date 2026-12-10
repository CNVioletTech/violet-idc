// Package edition 当前二进制是哪个构建：社区版（community）还是商业版（pro）。
//
// 由 build tag 决定，不是 ldflags 注入、也不是配置项：
//
//	go build .                            商业版（默认，不带标签）
//	go build -tags community .            社区版（开源仓库就是这样编的）
//	go build -tags community,paidplugins  官方编译的社区版：社区版 + 预置的闭源收费插件
//
// 写成编译期常量有两个目的：一是改配置、改环境变量都换不了构建（社区版二进制不能
// 靠改 env 变成商业版）；二是编译器能把另一个构建的分支整段剪掉。
//
// 怎么登记商业版功能、怎么下放到社区版，见 docs/editions.md。
package edition

const (
	// Community 社区版（AGPL-3.0）。授权只用于在线更新与已购插件解锁。
	Community = "community"
	// Pro 商业版。与授权服务器的 edition 取值一致（不带 edition 的老客户端也按 pro 处理）。
	Pro = "pro"
)

// Name 当前构建：community / pro。更新检查、激活上报的就是这个值。
func Name() string { return current }

// IsCommunity 是否社区版构建。
func IsCommunity() bool { return current == Community }

// Label 界面上的版本名：「社区版」/「商业版」。
func Label() string {
	if IsCommunity() {
		return "社区版"
	}
	return "商业版"
}

// VersionLabel 界面与 --version 显示的版本：社区版是「2.5.0.0 社区版」，商业版照旧只有版本号。
func VersionLabel(version string) string {
	if IsCommunity() {
		return version + " 社区版"
	}
	return version
}

// PackageName 发布包名：smart-community-<版本> / smart-pro-<版本>。只用于显示与打包，不参与任何校验。
func PackageName(version string) string { return "smart-" + current + "-" + version }

// PaidPlugins 二进制里有没有预置闭源收费插件。商业版恒为 true；社区版只有官方编译（paidplugins 标签）才有。
func PaidPlugins() bool { return paidPlugins }

// 功能键：哪些商业版功能编进了这个二进制。前端据此隐藏社区版没有的页面
// （GET /api/v1/site/version 的 features 字段，见 docs/editions.md「前端约定」）。
//
// 下放到社区版时：把对应的键从 commercialOnly 里删掉（同时去掉相关文件的 //go:build !community）。
const (
	FeatureDomain           = "domain"            // 域名（商业版先行，滞后 2 个功能版下放）
	FeatureMail             = "mail"              // 企业邮箱（同上）
	FeatureAccessKey        = "access_key"        // 客户访问密钥放开（同上）
	FeatureInstanceTransfer = "instance_transfer" // 客户自助实例过户（同上）
	FeatureUpstream         = "upstream"          // 上游对接：魔方云 / 魔方财务 / V10 / 通用上游 / xinssl、转售与跟随定价
	FeatureMigration        = "migration"         // 数据迁移
	FeatureReseller         = "reseller"          // 代理分销、开放供货 API、代理商对账单
	FeatureChannel          = "channel"           // 渠道码、平台只读 API
	FeatureMembership       = "membership"        // 会员等级
	FeatureReferral         = "referral"          // 推广返佣
	FeatureRealName         = "realname"          // 实名认证
	FeatureFapiao           = "fapiao"            // 电子发票
	FeatureContract         = "contract"          // 电子合同
	FeatureRisk             = "risk"              // 风控
	FeatureAnalytics        = "analytics"         // 数据分析：经营报表、资源洞察、客户健康分
	FeatureOEMWebhook       = "oem_webhook"       // OEM 回调
	FeatureTenantLimit      = "tenant_limit"      // 多租户上限
	FeatureClassicConsole   = "classic_console"   // 经典版控制台（全站切换）
	FeatureApprovalFlow     = "approval_flow"     // 审批中心的多步审核配置（每类 1 到 3 步、每步指定角色）
)

// commercialOnly 只有商业版带的功能。
var commercialOnly = map[string]bool{
	FeatureDomain: true, FeatureMail: true, FeatureAccessKey: true, FeatureInstanceTransfer: true,
	FeatureUpstream: true, FeatureMigration: true, FeatureReseller: true, FeatureChannel: true,
	FeatureMembership: true, FeatureReferral: true, FeatureRealName: true, FeatureFapiao: true,
	FeatureContract: true, FeatureRisk: true, FeatureAnalytics: true, FeatureOEMWebhook: true,
	FeatureTenantLimit: true, FeatureClassicConsole: true, FeatureApprovalFlow: true,
}

// Has 这个功能有没有编进本二进制（运行期开关另说，比如 APP_MODULE_DOMAIN_ENABLED）。
func Has(feature string) bool { return !IsCommunity() || !commercialOnly[feature] }

// Features 全部功能键 → 是否编进了本二进制。
func Features() map[string]bool {
	out := make(map[string]bool, len(commercialOnly))
	for k := range commercialOnly {
		out[k] = Has(k)
	}
	return out
}
