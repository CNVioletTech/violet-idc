// Package productline_service 新控制台的产品线。
//
// 定案：产品线就是现有的资源类型（cloud_resource_types）。管理员能改名称、图标、
// 排序、是否显示；控制台的面板样式按种类自动选：云主机 / 物理机 / 证书 / 通用。
// 域名、企业邮箱是系统自带的固定产品线，不是资源类型，装了对应插件才可用——
// 「是否可用」与「本客户有几个」由各自的模块往 pkg/productline 登记（见 fixedList）。
package productline_service

import (
	"strings"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/productline"
)

// 面板种类。前端按种类选内置的页面结构。
const (
	KindVM        = "vm"        // 云主机
	KindDedicated = "dedicated" // 物理机
	KindSSL       = "ssl"       // 证书
	KindGeneric   = "generic"   // 通用
	KindDomain    = "domain"    // 域名（固定产品线）
	KindMail      = "mail"      // 企业邮箱（固定产品线）
)

// KindLabels 种类展示名。PanelKinds 是管理员可以给资源类型线手选的那几种。
var (
	KindLabels = map[string]string{
		KindVM: "云主机", KindDedicated: "物理机", KindSSL: "证书", KindGeneric: "通用",
		KindDomain: "域名", KindMail: "企业邮箱",
	}
	PanelKinds = []string{KindVM, KindDedicated, KindSSL, KindGeneric}
)

// BuiltinIcons 内置 3D 图标 key（与前端 src/assets/line/*.webp 的文件名一致）。
var BuiltinIcons = []string{
	"icons-product-1", "icons-product-2", "icons-product-3", "icons-product-4", "icons-product-5", "icons-product-6",
	"icons-product-mail",
	"icons-feature-1", "icons-feature-2", "icons-feature-3", "icons-feature-4", "icons-feature-5", "icons-feature-6",
	"icons-promo-1", "icons-promo-2", "icons-promo-3", "icons-promo-4", "icons-promo-5", "icons-promo-6",
}

// defaultIcons 没配图标时按种类给的默认内置图标（与旧版写死的 lines.ts 一致）。
var defaultIcons = map[string]string{
	KindVM: "icons-product-1", KindDedicated: "icons-product-2", KindSSL: "icons-product-6",
	KindGeneric: "icons-product-5", KindDomain: "icons-product-3", KindMail: "icons-product-mail",
}

func isBuiltinIcon(s string) bool {
	for _, k := range BuiltinIcons {
		if k == s {
			return true
		}
	}
	return false
}

// Icon 图标：内置图标 key，或管理员上传的图片地址。
type Icon struct {
	Type  string `json:"type"` // builtin / image
	Value string `json:"value"`
}

// parseIcon 把库里存的图标串解析成 Icon；认不出来就按种类给默认内置图标。
func parseIcon(raw, kind string) Icon {
	raw = strings.TrimSpace(raw)
	switch {
	case isBuiltinIcon(raw):
		return Icon{Type: "builtin", Value: raw}
	case isImageURL(raw):
		return Icon{Type: "image", Value: raw}
	}
	return Icon{Type: "builtin", Value: defaultIcons[kind]}
}

// isImageURL 只认本站上传目录或 https 地址（挡掉 javascript: 之类）。
func isImageURL(s string) bool {
	if len(s) > 512 || strings.ContainsAny(s, " \"'<>") {
		return false
	}
	return strings.HasPrefix(s, "/uploads/") || strings.HasPrefix(s, "https://")
}

// ValidIcon 管理端提交的图标是否合法（空串 = 用默认）。
func ValidIcon(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || isBuiltinIcon(s) || isImageURL(s)
}

// ==================== 自动识别种类 ====================

var (
	dedicatedHints = []string{"dedicated", "baremetal", "bare_metal", "bare-metal", "dcim", "物理"}
	sslHints       = []string{"ssl", "cert", "证书"}
	vmHints        = []string{"vps", "ecs", "cvm", "云主机", "云服务器", "虚拟机", "vm"}
)

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// AutoKind 没手选种类时自动识别：
//  1. 编码 / 名称带物理机字样（dedicated、dcim、物理…）→ 物理机：对接模块看不出是不是物理机；
//  2. 对接插件实现了证书接口 → 证书；实现了电源接口 → 云主机；
//  3. 编码 / 名称带证书、云主机字样 → 对应种类；
//  4. 其余 → 通用。
func AutoKind(code, name, provisioner string) string {
	low := strings.ToLower(code + " " + name)
	if containsAny(low, dedicatedHints) {
		return KindDedicated
	}
	if p, ok := plugin.Get(provisioner); ok && p != nil {
		if _, isSSL := p.(plugin.SSLCertOperator); isSSL {
			return KindSSL
		}
		if _, isVM := p.(plugin.PowerOperator); isVM {
			return KindVM
		}
	}
	if containsAny(low, sslHints) {
		return KindSSL
	}
	if containsAny(low, vmHints) {
		return KindVM
	}
	return KindGeneric
}

// ==================== 固定产品线 ====================
//
// 固定产品线（域名、企业邮箱…）不是资源类型，由各业务包往 pkg/productline 登记
// （Register：是否可用、默认名称 / 排序，可选 Count / AdminCount / Icon / Kind）。
// 这里只补两件事：已知固定线的默认图标与面板种类，和管理员在后台改过的名称 / 图标 / 排序 / 显示。
// 业务包没编进来（社区版剔除）就不会有那一行，这里不用知道。

// fixedKindOf 固定线的面板种类：登记时给了就用，否则与 key 相同（domain / mail）。
func fixedKindOf(l productline.Line) string {
	if l.Kind != "" {
		return l.Kind
	}
	return l.Key
}

// fixedIconOf 固定线的默认图标：登记时给了就用，否则按种类取（与旧版写死的 lines.ts 一致）。
func fixedIconOf(l productline.Line) string {
	if l.Icon != "" {
		return l.Icon
	}
	if ic, ok := defaultIcons[fixedKindOf(l)]; ok {
		return ic
	}
	return defaultIcons[KindGeneric]
}

func fixedList() []productline.Line { return productline.Lines() }

func fixedByKey(key string) (productline.Line, bool) { return productline.Get(key) }
