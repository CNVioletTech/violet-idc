// Package plugin 提供平台的插件框架：编译期注册表 + 运行时开关/配置。
//
// 设计要点（见 docs/platform-architecture-v4.md 第 5 节）：
//   - 核心框架稳定，垂直/易变能力（支付、开通、通知、增值功能）以插件实现。
//   - 插件在包 init() 里 Register 自注册（编译期，类型安全，与 HTTPModule 同款）。
//   - "已注册的插件目录" 与 "运行时是否启用/配置" 分离：前者在本包 registry，
//     后者落 plugins 表由 Manager 管理，后台可启停与配置，无需改代码。
package plugin

import (
	"fmt"
	"sort"
	"sync"
)

// Type 插件类型。
type Type string

const (
	TypePayment      Type = "payment"      // 支付渠道
	TypeProvisioner  Type = "provisioner"  // 资源开通器
	TypeNotification Type = "notification" // 通知渠道
	TypeRealName     Type = "realname"     // 实名认证渠道
	TypeAddon        Type = "addon"        // 功能模块
	TypeTemplate     Type = "template"     // 页面模板（首页/用户页/后台/购物车）
)

// FieldType 配置项控件类型（后台按此动态渲染表单）。
type FieldType string

const (
	FieldText     FieldType = "text"
	FieldPassword FieldType = "password" // 密钥类，接口不回显明文
	FieldTextarea FieldType = "textarea"
	FieldNumber   FieldType = "number"
	FieldSwitch   FieldType = "switch"
	FieldSelect   FieldType = "select"
)

// Option select 选项。
type Option struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ConfigField 插件的一个配置项声明。
type ConfigField struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Type     FieldType `json:"type"`
	Required bool      `json:"required"`
	Default  string    `json:"default,omitempty"`
	Options  []Option  `json:"options,omitempty"`
	Help     string    `json:"help,omitempty"`
	Secret   bool      `json:"secret,omitempty"` // 为真则读接口不回显值
	// Remote 为真表示该 select 的选项由插件 OptionSource 动态拉取（配合 Type=select）。
	Remote bool `json:"remote,omitempty"`
	// DependsOn 声明本字段选项依赖的上游字段 key；上游值变化时前端需重拉本字段选项。
	// 例如魔方云：node 依赖 region，os(镜像) 依赖 region+node。
	DependsOn []string `json:"depends_on,omitempty"`
	// Placement 位置类参数的层级标记（只用于商品开通参数 ProductParamSchema）：
	//   PlacementZone  可用区级（区域、节点、存储…），可用区的「上游位置」就存这些键；
	//   PlacementRoute 线路级（IP 池、网桥…），留给线路（第三步）。
	// 空 = 不是位置参数。目前只是标记：开通仍按商品参数走，标记不改变任何参数的行为。
	Placement string `json:"placement,omitempty"`
}

// 位置类参数的层级（ConfigField.Placement）。
const (
	PlacementZone  = "zone"
	PlacementRoute = "route"
)

// PlacementFields 商品开通参数里标了某一层级位置标记的字段（保持声明顺序）。
func PlacementFields(m Manifest, level string) []ConfigField {
	var out []ConfigField
	for _, f := range m.ProductParamSchema {
		if f.Placement == level {
			out = append(out, f)
		}
	}
	return out
}

// Manifest 插件清单（编译期声明的元信息）。
type Manifest struct {
	Name        string `json:"name"`  // 全局唯一标识，如 "alipay"
	Type        Type   `json:"type"`  // 插件类型
	Title       string `json:"title"` // 显示名
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	// ConfigSchema 渠道级配置（全平台一份，如支付凭据、魔方云连接凭据）。
	ConfigSchema []ConfigField `json:"config_schema,omitempty"`
	// ProductParamSchema 商品级参数（每个商品一份，provisioner 用，
	// 如魔方云的镜像/区域/节点）。商品编辑时按此动态渲染表单。
	ProductParamSchema []ConfigField `json:"product_param_schema,omitempty"`
	// CustomerParamSchema 客户级参数（客户下单时填写，随规格快照 specs 带入
	// ProvisionRequest.Specs；如 SSL 证书的域名）。购买页按此动态渲染表单。
	// 与 ProductParamSchema 的区别：前者运营配，后者客户填。
	CustomerParamSchema []ConfigField `json:"customer_param_schema,omitempty"`

	// RequiresLicense 启用该插件是否需要授权（在插件市场购买）。
	//
	// 默认 false —— 内置的免费插件不该被授权挡住。付费插件必须显式置为
	// true，否则客户不买也能启用，商城就白做了。
	//
	// 判定用 license.Entitled(Name)，即证书 features 里必须**显式**列出
	// 这个插件名，所以 Name 必须与商城里的 slug 完全一致。
	RequiresLicense bool `json:"requires_license,omitempty"`
}

// Plugin 所有插件的基接口；各类型在自己的子接口里扩展能力。
type Plugin interface {
	Manifest() Manifest
}

var (
	mu       sync.RWMutex
	registry = map[string]Plugin{}
)

// Register 注册一个插件（在插件包 init() 中调用）。重复名 panic，尽早暴露冲突。
func Register(p Plugin) {
	mu.Lock()
	defer mu.Unlock()
	name := p.Manifest().Name
	if name == "" {
		panic("plugin: empty name")
	}
	if _, dup := registry[name]; dup {
		panic(fmt.Sprintf("plugin: duplicate name %q", name))
	}
	registry[name] = p
}

// Replace 运行时注册或替换一个插件（外部插件：后台登记、刷新清单、更新版本时调用）。
// 与 Register 不同，重名不 panic 而是覆盖——外部插件的 Manifest 会随远端版本变化。
// 内置插件的名字不允许被外部插件顶掉：返回 false。
func Replace(p Plugin) bool {
	name := p.Manifest().Name
	if name == "" {
		return false
	}
	mu.Lock()
	defer mu.Unlock()
	if old, ok := registry[name]; ok && !isExternal(old) {
		return false
	}
	registry[name] = p
	return true
}

// Unregister 注销一个运行时注册的插件（后台删除外部插件时调用）。内置插件不可注销。
func Unregister(name string) bool {
	mu.Lock()
	defer mu.Unlock()
	old, ok := registry[name]
	if !ok || !isExternal(old) {
		return false
	}
	delete(registry, name)
	return true
}

// External 标记"不是编进二进制的插件"：运行时可替换、可注销。外部插件适配器实现它。
type External interface {
	ExternalPlugin() bool
}

func isExternal(p Plugin) bool {
	e, ok := p.(External)
	return ok && e.ExternalPlugin()
}

// IsExternal 该名字的插件是否为运行时注册的外部插件。
func IsExternal(name string) bool {
	mu.RLock()
	defer mu.RUnlock()
	p, ok := registry[name]
	return ok && isExternal(p)
}

// Get 按名取插件。
func Get(name string) (Plugin, bool) {
	mu.RLock()
	defer mu.RUnlock()
	p, ok := registry[name]
	return p, ok
}

// ByType 取某类型全部插件（按 name 排序，稳定）。
func ByType(t Type) []Plugin {
	mu.RLock()
	defer mu.RUnlock()
	var out []Plugin
	for _, p := range registry {
		if p.Manifest().Type == t {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest().Name < out[j].Manifest().Name })
	return out
}

// All 全部已注册插件（按 name 排序）。
func All() []Plugin {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Plugin, 0, len(registry))
	for _, p := range registry {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Manifest().Name < out[j].Manifest().Name })
	return out
}

// PaidLookup 由外部注入：查市场（授权服务器）里这个插件是不是付费的。
// 返回 known=false 表示市场没配、没缓存或查不到，调用方用二进制里的默认值。
//
// 免费/付费是运营决定，改一次目录就该生效，不该为此重新发一版主程序，
// 所以市场可以把清单里没标价的插件**升级成**付费的。
// 反方向不行，原因见 NeedsLicense。
var PaidLookup func(slug string) (paid, known bool)

// NeedsLicense 启用该插件是否需要授权。
//
// 判定是**单向**的：清单里标了 RequiresLicense 的插件一律需要授权，市场的
// 答案不能把它降回免费；市场只能把清单里没标价的插件升级成付费。
//
// 单向是必须的，因为市场目录是一段**没有签名**的 HTTP 响应，而它的地址来自
// APP_LICENSE_SERVER_URL —— 那是客户自己 backend.env 里的一行。双向采信时，
// 客户只要把 /v1/market/* 代理到自建服务并回一份 paid:false 的目录
// （/v1/license/* 仍转发给真授权服务器，证书照常有效、不进宽限期），
// 就能白拿全部付费插件：微信支付、易支付、USDT、极验、Turnstile、
// 全部 AI 渠道、企业微信/钉钉/公众号机器人。
// 授权的信任根是签名证书，不该由一段客户能替换的明文 JSON 说了算。
//
// 代价是「把某个付费插件改回免费」不能只改目录。那种情况本来也有办法：
// 在签发的证书 features 里带上该 slug，对客户的效果完全一样。
// FreePlugins 内置必备、**不需要在市场购买**的插件。
//
// 这份名单是产品决定（2026-09-08 用户定的），凌驾于 manifest 的 RequiresLicense
// 与市场目录的 paid 标记之上：市场目录是运营在门户后台随手改的，
// 一旦把 alipay 标成付费，所有客户的支付宝当场消失 —— 这种事故不该由一个后台
// 开关决定。名单在代码里，改它要过评审。
var FreePlugins = map[string]bool{
	"zjmf": true, "smart_captcha": true, "offline": true, "mofang_finance": true,
	"mofang": true, "httpdriver": true, "email": true, "epay": true,
	"alipay_realname": true, "alipay": true, "pvecloud": true,
}

// IsFree 是否内置免费插件。
func IsFree(name string) bool { return FreePlugins[name] }

func NeedsLicense(m Manifest) bool {
	if FreePlugins[m.Name] {
		return false
	}
	if m.RequiresLicense {
		return true
	}
	if PaidLookup != nil {
		if paid, known := PaidLookup(m.Name); known {
			return paid
		}
	}
	return false
}
