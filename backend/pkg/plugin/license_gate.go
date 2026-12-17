package plugin

// 收费插件的运行时闸门（接口约定 4.2）。
//
// 一句话：**收费插件现在生效 = 库里开着 并且 授权有效且证书里有它。**
//
//   - 判断只看 license.Entitled（本地证书有效 + features 里有这个插件名），每次用的时候现查；
//   - 这只是一道闸，**不改库里的启用开关和插件配置**：证书恢复有效后（重新连上、续上、撤销吊销）
//     插件自动恢复，不用管理员再点一遍；
//   - 所有「用插件干活」的地方问 Manager.IsEnabled（已经带着这道闸）；只有「收尾」的地方
//     （支付回调、主动查单、退款——钱已经付了，不能丢单）和后台的开关显示问 Manager.SwitchedOn；
//   - 开通类插件只挡新开通（主人 12-14 定 Q71）：已经开出来的实例的开关机、重装、续费同步、到期处理
//     照常，走 globals.ProvisionerForExisting（只看开关）；新开通走 globals.ProvisionerForEndpoint（带闸）；
//   - 注册商、邮箱服务商同理（复查 smart-2）：只挡新注册 / 转入 / 新开通，已有域名、邮箱的续费、改解析、
//     加用户这些照常（domain_service.registrarForExisting、mail_service.providerForExisting）；
//   - 不是收费插件的（RuntimePaid 为 false）永远不受影响。
//
// 2.6.2.0 及以前授权只卡了「插件列表不列」和「启用按钮」两处，运行时不查：证书失效后已经开着的
// 收费插件照样跑。这里补上的就是运行时那一半。

import "Printf/backend_template/pkg/license"

// RuntimePaid 运行时这道闸认不认它是收费插件：只看**清单自己**标的 RequiresLicense（内置免费名单除外）。
//
// 和 NeedsLicense 的差别：NeedsLicense 还会采信插件市场目录（目录可以把清单没标价的插件升级成收费），
// 那是给「列不列、让不让点启用」用的。运行时不采信目录：目录是一段没签名、带缓存、要联网才拿得到的
// 响应，拿它决定「正在跑的插件停不停」的话，目录抖一下（拉不到 / 被改 / 运营误标）就会让站点上
// 正在收款、正在开通的插件忽停忽起。清单是编进程序（或随插件包签名）的，稳定、改不了。
func RuntimePaid(m Manifest) bool {
	return !FreePlugins[m.Name] && m.RequiresLicense
}

// Licensed 这个插件现在有没有使用权：不是收费插件恒为 true；收费插件看授权。
func Licensed(m Manifest) bool {
	return !RuntimePaid(m) || license.Entitled(m.Name)
}

// licensedByName 按名字查。没注册的名字（二进制里没有这段代码）谈不上授权，按有处理——
// 它本来也干不了活，交给各处「插件不存在」的判断。
func licensedByName(name string) bool {
	p, ok := Get(name)
	if !ok {
		return true
	}
	return Licensed(p.Manifest())
}

// SuspendedReason 收费插件因为授权停用时，给管理员 / 接口调用方看的固定说法。
const SuspendedReason = "该插件的授权不可用，已停用"

// SuspendedReasonNewOnly 开通类收费插件授权不可用时的说法：只停新开通，已经开出来的实例照常管理
// （主人 12-14 定 Q71，照支付插件「只挡新发起、回调退款照常」的做法，见 globals.ProvisionerForExisting）。
const SuspendedReasonNewOnly = "该插件的授权不可用，已暂停新开通（已开通的实例照常开关机、重装、续费和到期处理）"

// SuspendedReasonNewRegistration 注册商收费插件（西部数码）授权不可用时的说法：只停新注册、转入，
// 已有域名照常管理（复查 smart-2，和 Q71 一个道理：钱收了、域名在客户手里，不能因为授权停了让它到期）。
const SuspendedReasonNewRegistration = "该插件的授权不可用，已暂停新注册和转入（已有域名照常续费、赎回、改解析、过户和同步）"

// SuspendedReasonNewMailbox 邮箱服务商收费插件（西部数码企业邮局）授权不可用时的说法：只停新开通（复查 smart-2）。
const SuspendedReasonNewMailbox = "该插件的授权不可用，已暂停新开通（已开通的邮箱照常续费、加用户、升级、换绑和管理）"

// NewOnlyGate 这个插件授权不可用时是不是「只挡新单」：开通类（provisioner，Q71）、注册商、邮箱服务商
// （复查 smart-2）是——已经卖出去的实例 / 域名 / 邮箱照常管理、续费；别的类型（支付、验证码、通知、AI）整个停。
// 「已有的」走各业务自己的取法（globals.ProvisionerForExisting、domain_service.registrarForExisting、
// mail_service.providerForExisting），只看库里的开关。
func NewOnlyGate(m Manifest) bool {
	switch m.Type {
	case TypeProvisioner, TypeRegistrar, TypeMailProvider:
		return true
	}
	return false
}

// SuspendedReasonOf 按插件类型给授权停用的说法（后台插件列表用）。
func SuspendedReasonOf(m Manifest) string {
	switch m.Type {
	case TypeProvisioner:
		return SuspendedReasonNewOnly
	case TypeRegistrar:
		return SuspendedReasonNewRegistration
	case TypeMailProvider:
		return SuspendedReasonNewMailbox
	}
	return SuspendedReason
}

// SuspendedShort 授权停用的短说法（任务的「稍后重试」原因、提示里用）。
func SuspendedShort(m Manifest) string {
	switch m.Type {
	case TypeProvisioner, TypeMailProvider:
		return "授权不可用，已暂停新开通"
	case TypeRegistrar:
		return "授权不可用，已暂停新注册和转入"
	}
	return "授权不可用，已停用"
}

// Suspended 一个因为授权停用的收费插件。
type Suspended struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Type  Type   `json:"type"`
}
