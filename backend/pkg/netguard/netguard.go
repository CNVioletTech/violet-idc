// Package netguard 出站地址的 SSRF 校验：协议 / 主机名 / DNS 解析 / 内网网段。
//
// 原先长在 biz/service/oem_webhook 里（OEM 回调是第一个要校验出站地址的地方），后来插件配置、
// AI 接口地址、机器人通知都借用了它。OEM 回调是商业版功能，社区版构建里没有那个包，
// 所以把校验本身挪到这里；oem_webhook 里同名的函数只是转调本包，规则、文案、放行开关一字未改。
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"
)

// AllowPrivateOEMEnv 允许 OEM 回调（以及沿用这条规则的机器人通知）打到内网地址。
//
// 默认关闭。开启的正当场景是自建部署——上下游在同一个机房/内网，
// 回调地址本来就是内网 IP。但开启就等于放弃 SSRF 防护，
// 只有在下游地址可控（自己人）时才该打开。
const AllowPrivateOEMEnv = "APP_OEM_WEBHOOK_ALLOW_PRIVATE"

// AllowPrivatePluginURLEnv 允许插件配置里的接口地址指向内网。
//
// 独立于 APP_OEM_WEBHOOK_ALLOW_PRIVATE，理由与 AI 那个开关一样：
// 「PVE 装在内网 192.168.x」和「下游代理商在我内网」是两个不相干的部署事实，
// 为了让内网 Proxmox 能用而把所有 OEM 回调的 SSRF 防护一起关掉，
// 是把两个决定绑死在一个开关上。自建内网的开通/支付网关请设本开关。
const AllowPrivatePluginURLEnv = "APP_PLUGIN_ALLOW_PRIVATE_URL"

// LookupFunc DNS 解析函数。
type LookupFunc func(ctx context.Context, host string) ([]net.IPAddr, error)

// dnsTimeout DNS 解析的硬上限。
//
// net.LookupIP 用的是进程默认解析器：没有 ctx，超时取决于 /etc/resolv.conf
// 的 timeout×attempts（很多镜像里是 5s×2 再乘上 ndots 造成的多次查询，
// 实测能拖到 20 秒以上）。这个调用挂在**同步的写入口**上——管理员在后台
// 保存一个回调地址、或者一次 AI 请求要构造客户端——DNS 卡住就是页面卡住。
// 3 秒足够任何正常的解析，超时按"解析不了"处理（fail-closed）。
const dnsTimeout = 3 * time.Second

// DefaultLookup 生产路径的 DNS 解析。
func DefaultLookup(ctx context.Context, host string) ([]net.IPAddr, error) {
	return (&net.Resolver{}).LookupIPAddr(ctx, host)
}

// lookupIPAddr 本包自己用的解析入口，抽成变量只为可测。
var lookupIPAddr LookupFunc = DefaultLookup

// EnvTrue 读一个布尔环境变量。名字为空一律 false。
func EnvTrue(name string) bool {
	if name == "" {
		return false
	}
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes"
}

// ValidateURL 写入口预校验（OEM 回调口径：按 APP_OEM_WEBHOOK_ALLOW_PRIVATE 放行内网）。
func ValidateURL(raw string) error {
	_, err := ValidateURLIPs(context.Background(), raw)
	return err
}

// ValidateURLCtx 带上下文的版本：DNS 解析会跟随 ctx 取消。
func ValidateURLCtx(ctx context.Context, raw string) error {
	_, err := ValidateURLIPs(ctx, raw)
	return err
}

// ValidateURLIPs 校验并返回本次解析出的 IP，供调用方钉死连接目标（httpx.GuardedClient）。
// 要真的发请求就用这个，别用只判对错的版本——校验和发请求是两次独立解析，
// 中间那段时间足够域名把 A 记录换成 127.0.0.1（DNS rebinding）。
func ValidateURLIPs(ctx context.Context, raw string) ([]net.IP, error) {
	return Resolve(ctx, lookupIPAddr, raw, EnvTrue(AllowPrivateOEMEnv), AllowPrivateOEMEnv)
}

// ValidateOutboundURL 给「非 OEM 回调」的出站地址用同一套校验，但用调用方自己的放行开关。
// allowEnv 为空表示不允许放行。
func ValidateOutboundURL(ctx context.Context, raw, allowEnv string) error {
	_, err := ValidateOutboundIPs(ctx, raw, allowEnv)
	return err
}

// ValidateOutboundIPs 与 ValidateOutboundURL 同规则，但把**校验时解析出来的 IP**一并返回，
// 供调用方交给 httpx.GuardedClient 钉死连接目标。
func ValidateOutboundIPs(ctx context.Context, raw, allowEnv string) ([]net.IP, error) {
	return Resolve(ctx, lookupIPAddr, raw, EnvTrue(allowEnv), allowEnv)
}

// pluginURLKeys 插件/接入点配置里承载**出站请求地址**的字段名。
//
// 这些值会被直接拼成请求 URL 发出去（provisioner 的 base_url/api_url、
// 易支付的 base_url），而它们来自后台表单——不校验就是一个管理端可触发的
// SSRF：填 http://100.100.100.200/latest/meta-data/ 能读走云主机的临时凭据。
var pluginURLKeys = []string{"base_url", "api_url"}

// PluginURLKeys 承载出站请求地址的配置字段名（副本）。插件配置保存时据此判断「地址改了」，
// 改了就不能沿用库里的密钥（cr-1210 sec-05）。
func PluginURLKeys() []string { return append([]string(nil), pluginURLKeys...) }

// PluginAddressKeys 插件全局配置里「改了就不能沿用库里密钥」的地址类字段名（副本）：
// 上面的出站地址，加上邮件插件的 SMTP 主机 host、西部数码的接口地址 api_base 和实名资料上传地址 upload_url
// （2.6.3.1 sec-05 残留）。只用于「要求重填密钥」，不等于都过 SSRF 校验（那份是 pluginURLKeys）。
// 新插件用了别的键名放请求地址，要补进来。
func PluginAddressKeys() []string {
	return append(PluginURLKeys(), "host", "api_base", "upload_url")
}

// ValidatePluginConfigURLs 在**写入侧**校验插件配置里的出站地址。
//
// 放在写入侧而不是每个插件的请求路径上：插件有五六个、请求点更多，
// 逐个补一遍必然漏；而配置只有两个入口（插件配置、开通接入点），
// 在这里挡住就等于挡住了所有下游用法，且管理员填错时当场就有反馈。
func ValidatePluginConfigURLs(ctx context.Context, cfg map[string]string) error {
	for _, k := range pluginURLKeys {
		v := strings.TrimSpace(cfg[k])
		if v == "" {
			continue
		}
		if err := ValidateOutboundURL(ctx, v, AllowPrivatePluginURLEnv); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

// Resolve 协议/主机名校验 + DNS 解析 + 内网网段判定，返回本次解析出的 IP。
//
// allow 为真时跳过网段判定，但**仍然解析**：调用方要拿这些 IP 去钉连接目标，
// 放行内网不等于放弃"只连校验过的地址"这条约束。lookup 为 nil 用默认解析器。
func Resolve(ctx context.Context, lookup LookupFunc, raw string, allow bool, allowEnv string) ([]net.IP, error) {
	if lookup == nil {
		lookup = DefaultLookup
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("回调地址非法: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("回调地址必须是 http/https")
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("回调地址缺少主机名")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()
	addrs, err := lookup(rctx, host)
	if err != nil {
		return nil, fmt.Errorf("回调地址解析失败: %w", err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("回调地址解析不到任何 IP")
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if !allow && IsPrivate(a.IP) {
			return nil, fmt.Errorf("回调地址指向内网地址 %s，已拒绝（自建内网部署可设 %s=true 放行）",
				a.IP, allowEnv)
		}
		ips = append(ips, a.IP)
	}
	return ips, nil
}

// IsPrivate 内网/保留/特殊用途地址。
//
// 判定委托给 pkg/httpx 的显式 CIDR 黑名单，不用 net.IP.IsPrivate()——
// 后者不含 RFC6598 的 100.64.0.0/10，而阿里云的元数据服务就在
// 100.100.100.200，用标准库判定等于原样放行（详见 httpx/guard.go 的注释）。
func IsPrivate(ip net.IP) bool { return httpx.IsBlockedIP(ip) }
