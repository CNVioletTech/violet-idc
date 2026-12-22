package plugin

import (
	"strconv"
	"strings"
)

// 接入信息（ProvisionResult.AccessInfo / InstanceInfo.Access）的规范键。
//
// 背景：各渠道插件回的接入信息键名各随渠道——魔方云回 mainip/osuser/rootpassword，
// PVE 回 node/vmid/ci_password 连 IP 都没有。平台侧要把这些信息统一展示在
// 实例详情（IP / 用户名 / 密码 / 主机名）并落进 service_instance_hosts 表，
// 就必须有一份所有插件都遵守的键约定。
//
// 插件**应当**直接使用这些常量填 AccessInfo；历史插件/第三方 HTTP 驱动回的
// 别名由 NormalizeAccess 归一，归一不掉的键原样保留在 raw 里供排障查看。
const (
	AccessMainIP   = "main_ip"   // string，主 IPv4
	AccessIPs      = "ips"       // []string，其他 IPv4
	AccessIPv6     = "ipv6"      // []string
	AccessHostname = "hostname"  // string
	AccessUsername = "username"  // string，系统登录账号（root / Administrator）
	AccessPassword = "password"  // string，落库前由平台加密，明文只在开通响应里出现一次
	AccessPort     = "port"      // int，远程端口（22 / 3389）
	AccessOSName   = "os_name"   // string，如 "Debian 12"
	AccessOSIcon   = "os_icon"   // string，debian / ubuntu / centos / windows / linux …
	AccessPanelURL = "panel_url" // string，可选：原厂面板直达地址
)

// accessAliases 历史/渠道别名 → 规范键。键按 normalizeAccessAliasKey 归一后比较。
var accessAliases = map[string]string{
	"mainip": AccessMainIP, "ip": AccessMainIP, "ipaddress": AccessMainIP, "ipv4": AccessMainIP, "publicip": AccessMainIP,
	"extraips": AccessIPs, "otherips": AccessIPs, "additionalips": AccessIPs,
	"ipv6address": AccessIPv6, "ip6": AccessIPv6,
	"host": AccessHostname, "hostname": AccessHostname, "name": AccessHostname,
	"user": AccessUsername, "osuser": AccessUsername, "loginuser": AccessUsername, "sshuser": AccessUsername, "ciuser": AccessUsername,
	"rootpass": AccessPassword, "rootpassword": AccessPassword, "cipassword": AccessPassword, "ospassword": AccessPassword, "loginpassword": AccessPassword, "sshpassword": AccessPassword, "pwd": AccessPassword,
	"sshport": AccessPort, "remoteport": AccessPort,
	"os": AccessOSName, "osname": AccessOSName, "image": AccessOSName, "imagename": AccessOSName,
	"osicon": AccessOSIcon, "imageicon": AccessOSIcon,
	"panel": AccessPanelURL, "panelurl": AccessPanelURL, "consoleurl": AccessPanelURL,
}

var accessAliasReplacer = strings.NewReplacer("_", "", "-", "", " ", "")

func normalizeAccessAliasKey(k string) string {
	return accessAliasReplacer.Replace(strings.ToLower(strings.TrimSpace(k)))
}

// NormalizeAccess 返回一份把别名归一到规范键的副本。
//
//   - 规范键已存在时不被别名覆盖（插件明确给的值优先）；
//   - 非规范、非别名的键原样保留（渠道专属信息，如 PVE 的 node/vmid、魔方云的 taskid）；
//   - 密码类键**不做**任何加解密，那是平台侧 access_secret 的职责；
//   - 入参为 nil 返回空 map，方便调用方直接取键。
//
// 值类型不强转，只做两处兜底：port 的字符串数字转 int；ips/ipv6 的单个字符串包成切片。
func NormalizeAccess(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+4)
	if len(in) == 0 {
		return out
	}
	// 先放规范键，保证它们不被别名覆盖
	for k, v := range in {
		if isCanonicalAccessKey(k) {
			out[k] = v
		}
	}
	for k, v := range in {
		if isCanonicalAccessKey(k) {
			continue
		}
		canon, isAlias := accessAliases[normalizeAccessAliasKey(k)]
		if !isAlias {
			out[k] = v
			continue
		}
		if _, exists := out[canon]; exists {
			// 规范键已有值，别名原样保留在副本里（不丢信息）
			out[k] = v
			continue
		}
		out[canon] = v
	}
	if v, ok := out[AccessPort]; ok {
		out[AccessPort] = coercePort(v)
	}
	for _, key := range []string{AccessIPs, AccessIPv6} {
		if s, ok := out[key].(string); ok {
			if s = strings.TrimSpace(s); s == "" {
				delete(out, key)
			} else {
				out[key] = splitIPList(s)
			}
		}
	}
	return out
}

// IsCustomerAccessKey 接入信息里这个键能不能给客户看（2.6.3.1 B3）：规范键、规范键的别名（含 PVE 的 ci_password），
// 以及它们落库加密后的 <键>_enc。其余是渠道专属信息（PVE 的 node / vmid、魔方云的安全组、转售渠道的
// upstream_order_id / upstream_name / upstream_invoice_id、下游主机号……），只给管理端。
func IsCustomerAccessKey(k string) bool {
	k = strings.TrimSuffix(k, "_enc")
	if isCanonicalAccessKey(k) {
		return true
	}
	_, isAlias := accessAliases[normalizeAccessAliasKey(k)]
	return isAlias
}

func isCanonicalAccessKey(k string) bool {
	switch k {
	case AccessMainIP, AccessIPs, AccessIPv6, AccessHostname, AccessUsername,
		AccessPassword, AccessPort, AccessOSName, AccessOSIcon, AccessPanelURL:
		return true
	}
	return false
}

func coercePort(v any) any {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i
		}
	}
	return v
}

// splitIPList 逗号/空白分隔的 IP 列表 → 切片。
func splitIPList(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// AccessString 按规范键取字符串值（缺失/非字符串返回空串）。
func AccessString(access map[string]any, key string) string {
	if access == nil {
		return ""
	}
	switch v := access[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	}
	return ""
}

// AccessStrings 按规范键取字符串切片（兼容 []any / []string / 逗号串）。
func AccessStrings(access map[string]any, key string) []string {
	if access == nil {
		return nil
	}
	switch v := access[key].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, it := range v {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		return splitIPList(v)
	}
	return nil
}

// AccessInt 按规范键取整数（缺失/非法返回 0）。
func AccessInt(access map[string]any, key string) int {
	if access == nil {
		return 0
	}
	switch v := access[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(v))
		return i
	}
	return 0
}
