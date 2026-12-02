// Package productline_service 新控制台的业务线（客户侧栏上的一条：云服务器、物理服务器……）。
//
// 定案（2026-12-01，推翻 11-26 的「产品线 = 资源类型」）：
//   - 资源类型（cloud_resource_types）退回成「开通渠道」：决定走哪个对接插件，只在后台出现，
//     名称、编码、插件名一律不出客户端接口（上游站点的域名、「魔方云·海外主控」这类接入点名都是渠道名）；
//   - 业务线按面板种类合并：内置线 vm / dedicated / baremetal / ssl / generic（key 就是种类），
//     管理员还能自建业务线（cl-<n>，选一种页面样式）；域名、企业邮箱是固定线（pkg/productline 登记）；
//   - 每个开通渠道归到且只归到一条业务线：管理员指定了用指定的，否则按 AutoKind 自动归。
//
// 存储全在 product_line_settings（不加表）：rt-<id> 那一行的 kind 记渠道归到哪条线（空 = 自动），
// 内置线 / 自建线 / 固定线各一行记名称、图标、排序、显示；自建线的页面样式记在它那一行的 kind。
package productline_service

import (
	"strings"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/productline"
)

// 面板种类。前端按种类选内置的页面结构；内置业务线的 key 就是种类。
const (
	KindVM        = "vm"        // 云主机
	KindDedicated = "dedicated" // 物理机
	KindBaremetal = "baremetal" // 裸金属（页面沿用物理机）
	KindSSL       = "ssl"       // 证书
	KindGeneric   = "generic"   // 通用
	KindDomain    = "domain"    // 域名（固定线）
	KindMail      = "mail"      // 企业邮箱（固定线）
)

// builtinLine 内置业务线：key = 面板种类。
type builtinLine struct {
	Key, Name string
	Sort      int
}

// BuiltinLines 内置业务线，按默认排序。
var BuiltinLines = []builtinLine{
	{KindVM, "云服务器", 10},
	{KindDedicated, "物理服务器", 20},
	{KindBaremetal, "裸金属", 30},
	{KindSSL, "SSL 证书", 40},
	{KindGeneric, "其他", 90},
}

func builtinByKey(key string) (builtinLine, bool) {
	for _, b := range BuiltinLines {
		if b.Key == key {
			return b, true
		}
	}
	return builtinLine{}, false
}

// CustomKinds 自建业务线能选的页面样式。
var CustomKinds = []string{KindVM, KindDedicated, KindGeneric}

// KindLabels 页面样式的展示名（后台自建业务线的下拉）。
var KindLabels = map[string]string{
	KindVM: "云主机页面", KindDedicated: "物理机页面", KindBaremetal: "物理机页面", KindSSL: "证书页面",
	KindGeneric: "通用页面", KindDomain: "域名", KindMail: "企业邮箱",
}

func validCustomKind(k string) bool {
	for _, x := range CustomKinds {
		if x == k {
			return true
		}
	}
	return false
}

// BuiltinIcons 内置 3D 图标 key（与前端 src/assets/line/*.webp 的文件名一致）。
var BuiltinIcons = []string{
	"icons-product-1", "icons-product-2", "icons-product-3", "icons-product-4", "icons-product-5", "icons-product-6",
	"icons-product-mail",
	"icons-feature-1", "icons-feature-2", "icons-feature-3", "icons-feature-4", "icons-feature-5", "icons-feature-6",
	"icons-promo-1", "icons-promo-2", "icons-promo-3", "icons-promo-4", "icons-promo-5", "icons-promo-6",
}

// defaultIcons 没配图标时按种类给的默认内置图标（与旧版写死的 lines.ts 一致）。
var defaultIcons = map[string]string{
	KindVM: "icons-product-1", KindDedicated: "icons-product-2", KindBaremetal: "icons-product-2", KindSSL: "icons-product-6",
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
	baremetalHints = []string{"baremetal", "bare_metal", "bare-metal", "裸金属"}
	dedicatedHints = []string{"dedicated", "dcim", "物理"}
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

// AutoKind 渠道没被管理员指定业务线时，自动归到哪条内置线：
//  1. 编码 / 名称带裸金属字样（baremetal、bare_metal、bare-metal、裸金属）→ 裸金属；
//  2. 编码 / 名称带物理机字样（dedicated、dcim、物理…）→ 物理机：对接模块看不出是不是物理机；
//  3. 对接插件实现了证书接口 → 证书；实现了电源接口 → 云主机；
//  4. 编码 / 名称带证书、云主机字样 → 对应种类；
//  5. 其余 → 通用（「其他」）。
func AutoKind(code, name, provisioner string) string {
	low := strings.ToLower(code + " " + name)
	if containsAny(low, baremetalHints) {
		return KindBaremetal
	}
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

// ==================== 固定业务线 ====================
//
// 固定业务线（域名、企业邮箱…）不是开通渠道，由各业务包往 pkg/productline 登记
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
