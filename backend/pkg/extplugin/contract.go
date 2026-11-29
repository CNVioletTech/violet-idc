// Package extplugin 进程外插件：插件是第三方自己部署的 HTTP 服务，主程序按契约签名调用。
//
// 与编进二进制的 Go 插件对比，第三方改一行不必等主程序发版；与「HTTP 开通驱动」
// 同一套签名与信封（v2：ts.method.path.nonce.body 的 HMAC-SHA256），对接过驱动的
// 开发者零学习成本。契约细节见 docs/external-plugin-contract.md。
//
// 一个类型一个适配器（payment / notification / captcha / realname），主程序侧不再为
// 每个第三方插件写 Go 代码；插件是无状态服务，后台填的配置随每次请求下发。
package extplugin

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

// ContractVersion 主程序实现的契约版本；请求头 X-Smart-Contract 带它，
// 插件清单里 contract 必须相等，否则登记阶段就拒绝。
const ContractVersion = 1

// 通用路径
const (
	PathManifest = "/manifest"
	PathHealth   = "/health"
)

// Manifest 插件服务 GET /manifest 的自述。与 plugin.Manifest 同形状，多出
// contract / capabilities / timeouts / host 四个字段。
type Manifest struct {
	Contract     int                  `json:"contract"`
	Name         string               `json:"name"`
	Type         plugin.Type          `json:"type"`
	Title        string               `json:"title"`
	Version      string               `json:"version"`
	Description  string               `json:"description,omitempty"`
	Author       string               `json:"author,omitempty"`
	Homepage     string               `json:"homepage,omitempty"`
	ConfigSchema []plugin.ConfigField `json:"config_schema,omitempty"`
	// Capabilities 可选动词：refund / query / verify_amount / challenge …；缺的主程序不调。
	Capabilities []string `json:"capabilities,omitempty"`
	// Timeouts 每个动词的超时秒数（键如 "payment/create"），上限 180。
	Timeouts map[string]int `json:"timeouts,omitempty"`
	// RequiresLicense 与内置插件同义：启用要授权证书里有本 slug。
	RequiresLicense bool `json:"requires_license,omitempty"`
	// HostAllow 仅 WASM 插件：宿主 http 允许访问的域名（精确，或 ".example.com" 匹配子域）。
	HostAllow []string `json:"host_allow,omitempty"`
}

// 各类型允许的动词（path），登记时校验清单类型是否受支持。
// provisioner 也支持：动词是「HTTP 开通驱动」契约（/provision … /status），由 plugins/provisioner 的驱动实现承接。
var supportedTypes = map[plugin.Type]bool{
	plugin.TypePayment: true, plugin.TypeNotification: true, plugin.TypeCaptcha: true, plugin.TypeRealName: true,
	plugin.TypeProvisioner: true,
}

var slugRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)

// Validate 登记前校验清单。
func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("清单为空")
	}
	if m.Contract != ContractVersion {
		return fmt.Errorf("契约版本不匹配：插件声明 %d，主程序实现 %d", m.Contract, ContractVersion)
	}
	if !slugRe.MatchString(m.Name) {
		return fmt.Errorf("插件标识 %q 非法：小写字母开头，只能含小写字母、数字、下划线，2–64 位", m.Name)
	}
	if !typeSupported(m.Type) {
		return fmt.Errorf("插件类型 %q 不支持进程外接入（支持 payment / notification / captcha / realname / provisioner / registrar / mail_provider）", m.Type)
	}
	if strings.TrimSpace(m.Title) == "" {
		return errors.New("清单缺少 title")
	}
	if strings.TrimSpace(m.Version) == "" {
		return errors.New("清单缺少 version")
	}
	for k, v := range m.Timeouts {
		if v <= 0 || v > 180 {
			return fmt.Errorf("动词 %s 的超时 %d 超出范围（1–180 秒）", k, v)
		}
	}
	for i, f := range m.ConfigSchema {
		if strings.TrimSpace(f.Key) == "" {
			return fmt.Errorf("config_schema[%d] 缺少 key", i)
		}
	}
	// WASM 出网白名单：只认具体域名或 ".example.com" 这种后缀；"*" 等于插件自己给自己
	// 全量出网权限，而这份清单是插件自己写的、管理员改不了。
	for _, h := range m.HostAllow {
		h = strings.TrimSpace(h)
		if h == "" || strings.Contains(h, "*") || strings.ContainsAny(h, "/ \t") {
			return fmt.Errorf("host_allow 里的 %q 非法：只能是具体域名/IP，或 .example.com 形式的后缀，不接受通配符", h)
		}
	}
	return nil
}

// Has 是否声明了某个可选动词。
func (m *Manifest) Has(cap string) bool {
	for _, c := range m.Capabilities {
		if c == cap {
			return true
		}
	}
	return false
}

// ToPlugin 转成主程序的清单：后台插件配置页按它渲染表单。
func (m *Manifest) ToPlugin() plugin.Manifest {
	return plugin.Manifest{
		Name: m.Name, Type: m.Type, Title: m.Title, Version: m.Version,
		Description: m.Description, Author: m.Author,
		ConfigSchema: m.ConfigSchema, RequiresLicense: m.RequiresLicense,
	}
}

// ValidateBaseURL 插件地址：必须是 http(s) 绝对地址；生产环境只放行 https，
// 因为后台填的配置（含密钥）会随每次请求下发。
func ValidateBaseURL(raw string, allowInsecure bool) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("插件地址必须是 http(s):// 开头的完整地址")
	}
	// 本机回环地址（同机 Docker 跑的插件）流量不出网卡，生产环境也放行 http
	if u.Scheme == "http" && !allowInsecure && !isLoopback(u.Hostname()) {
		return "", errors.New("生产环境的插件地址必须是 https://（配置与密钥会随请求下发）；只有本机地址 127.0.0.1 / localhost 例外")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("插件地址不能带 query 或 #")
	}
	return raw, nil
}

// IsLoopbackHost 主机名是不是本机：localhost，或字面的环回 IP（127.0.0.0/8、::1）。
//
// 只认字面 IP，不认"看起来像 127. 开头"的域名：127.evil.com、127.0.0.1.nip.io
// 都能解析到任意地址，按前缀放行等于把"本机例外"变成"任意主机例外"，
// 而这条例外放行的是明文 http——请求体里带着后台填的插件密钥。
func IsLoopbackHost(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopback(host string) bool { return IsLoopbackHost(host) }

// HostOf 取插件地址的主机名（不含端口）；地址非法返回空串。
func HostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// MinSecretLen 签名密钥的最短长度。HMAC 的强度取决于密钥熵，"1" 这种密钥一秒就能穷举。
const MinSecretLen = 16

// ValidateSecret 校验签名密钥长度。
func ValidateSecret(secret string) error {
	if n := len(strings.TrimSpace(secret)); n < MinSecretLen {
		return fmt.Errorf("签名密钥至少 %d 位（当前 %d 位）", MinSecretLen, n)
	}
	return nil
}

// ValidateHTTPURL 插件回给浏览器的地址（支付跳转、实名认证页）只接受 http(s) 绝对地址：
// javascript: / data: 一类交给浏览器就是在客户的控制台里执行插件给的脚本。空串放行（表示没有）。
func ValidateHTTPURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("插件返回的地址 %q 不是 http(s) 绝对地址", truncateRunes(raw, 80))
	}
	return nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
