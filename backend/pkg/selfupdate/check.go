// Package selfupdate 在线更新：检查新版本、下载、校验、替换、回滚。
//
// 这个包做的是**不可逆的事**（替换正在运行的程序），所以每一步都按
// "失败了要能退回去"来设计：先下载到临时文件、校验通过才替换、
// 旧版本留一份备份、替换后起不来能换回来。
package selfupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"
)

// versionRe 版本号允许的字符集。
//
// info.Version 完全来自更新服务器的响应，却会被直接拼进磁盘文件名
// （download.go 的 "update-%s.pkg"）和后续的日志、审计记录里。
// 一个 "../../etc/cron.d/x" 或带空格/换行的值就能把包写到目录外、
// 或者把日志切成两行伪造记录。这里只放行语义化版本用得上的字符。
var versionRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// ValidVersion 版本号是否是安全的标识符。
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

// Info 服务端返回的版本信息。
type Info struct {
	HasUpdate  bool   `json:"has_update"`
	Version    string `json:"version"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256"`
	Notes      string `json:"notes"`
	Channel    string `json:"channel"`
	MinVersion string `json:"min_version"`
	// Blocked 当前版本太旧，不能直升到最新版
	// （中间版本可能有必须依次执行的数据迁移）。
	Blocked     bool   `json:"blocked"`
	PublishedAt string `json:"published_at"`
	// Signature 发布方对 `SigningMessage(Version, SHA256)` 的 Ed25519 签名，
	// base64 标准编码。契约与生成方式见 verify.go 与 tools/signrelease。
	// 空值在非 local 构建上直接导致拒绝升级（fail-closed）。
	Signature string `json:"signature"`

	// 以下字段全部只用于显示与流程提示，**不参与任何校验**：安全边界仍是 sha256 + 签名。

	// Edition 给出的包登记在哪条发布记录下：2.6.3.0 起是 oss。老服务器不带。
	Edition string `json:"edition,omitempty"`
	// LicenseEdition 这次查询用的授权是哪一类（证书里的 edition），只用来显示。
	LicenseEdition string `json:"license_edition,omitempty"`
	// Package 包名 smart-<version>，只用于显示。
	Package string `json:"package,omitempty"`
	// Security 建议尽快升级：界面醒目提示。
	Security bool `json:"security,omitempty"`
	// Kind / Slug product（主程序）/ plugin。
	Kind string `json:"kind,omitempty"`
	Slug string `json:"slug,omitempty"`
}

// CheckError 更新服务器明确的拒绝（HTTP 200 + ok:false）。Code 为空表示老服务器没给错误码。
//
// 调用方按 Code 分支：license_required 不是故障，只是还没激活授权码；service_expired 是售后服务到期。
// ClaimURL / RenewURL 由服务端拼好（领取 / 换绑授权码、续费的页面），客户端不要写死。
type CheckError struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	ClaimURL       string `json:"claim_url,omitempty"`
	LicensedDomain string `json:"licensed_domain,omitempty"`
	// RenewURL 续费页（service_expired 时带）。
	RenewURL string `json:"renew_url,omitempty"`
	// Service 售后服务信息原文（service_expired 时带，形状见 pkg/license 的 Service），只用来显示。
	Service json.RawMessage `json:"service,omitempty"`
}

func (e *CheckError) Error() string { return e.Message }

// 契约里的错误码（只加不改）。
const (
	// CodeLicenseRequired 2.6.3.0 起查更新必须带授权码（免费的社区授权码就行），没带就是它。
	CodeLicenseRequired = "license_required"
	// CodeCommunityLicenseRequired 老社区版通道的同一个意思。授权服务器没升级完时可能还回它，当 license_required 处理。
	CodeCommunityLicenseRequired = "community_license_required"
	CodeLicenseInvalid           = "license_invalid"
	CodeLicenseRevoked           = "license_revoked"
	CodeLicenseExpired           = "license_expired"
	CodeDomainMismatch           = "domain_mismatch"
	CodeMachineMismatch          = "machine_mismatch"
	// CodeServiceExpired 这份授权挂的售后服务到期了：不能在线更新、不能新买插件，网站和已买插件照常用。
	CodeServiceExpired = "service_expired"
	CodeEditionInvalid = "edition_invalid"
)

// Checker 版本检查器。
type Checker struct {
	ServerURL string
	Product   string
	Channel   string
	Version   string
	// LocalDev 当前是否 local 开发环境（APP_PROJECT_ENV=local）。
	// 只影响一件事：没内置发布公钥时是拒绝升级还是打条 Warn 放行（见 verify.go）。
	// 默认 false —— 默认必须是严格的那一边，忘了设的后果是"升不了级"而不是"不验签"。
	LocalDev bool

	// Edition 上报的版本值：主程序查更新固定报 oss。空 = 不带（查插件包时不带）。
	Edition string
	// 以下三项有值就随请求发出。2.6.3.0 起主程序查更新必须带有效授权（免费的社区授权码就行）；
	// 没激活的站点也照常发请求（不带授权码），好让服务端回领取链接。
	// Domain 本站域名，与激活时上报的一致。授权绑了域名，这里必须对得上。
	Domain string
	// MachineID 机器码，可选。
	MachineID string
	// LicenseID 授权码，走 X-License-Id 请求头（不放 query：查询串会落进反代和 CDN 的访问日志）。
	// 证书过期、被吊销了也照样带，由服务端说为什么不给。
	LicenseID string

	client *http.Client
}

func NewChecker(serverURL, product, channel, version string) *Checker {
	if channel == "" {
		channel = "stable"
	}
	return &Checker{
		ServerURL: strings.TrimRight(serverURL, "/"),
		Product:   product, Channel: channel, Version: version,
		// 不跟随重定向：更新服务器地址是部署方可配的（OEM 私有更新源），
		// 而这个请求会带上产品/渠道/当前版本这些标识。跟随 302 等于让更新源
		// 把本站的探测请求转发到任意地址；下面读响应体也已按 1MB 封顶。
		// 单次 8 秒、失败换连接再试一次（见 httpx.DoRetry 的注释：CDN 后面
		// 十几个节点，挑中半死的那个就是干等到超时）。总耗时与原先的 15 秒相当，
		// 但多了一次落到别的节点上的机会。
		// 关 keep-alive：这两条回连一天也没几次，复用连接省不下什么，
		// 却会把后续请求钉死在同一个（可能是坏的）节点上。
		client: &http.Client{
			Timeout:       8 * time.Second,
			CheckRedirect: httpx.NoRedirect,
			Transport:     httpx.NoKeepAliveTransport(),
		},
	}
}

// Check 查询有没有新版本。
func (c *Checker) Check(ctx context.Context) (*Info, error) {
	if c.ServerURL == "" {
		return nil, fmt.Errorf("未配置更新服务器地址")
	}
	// 开发版不参与升级检查：开发机上的二进制不该被自动替换掉，
	// 而且 "dev" 跟任何语义化版本比较都没有意义。
	if c.Version == "" || c.Version == "dev" {
		return &Info{HasUpdate: false}, nil
	}
	// 明文 HTTP 上的更新元数据可以被中间人整段替换（换掉 url 和 sha256，
	// 校验和自然就对得上），自更新会老老实实装上攻击者的包。
	// 传输通道锁死只是第一层；发布方身份由 verify.go 的 Ed25519 验签负责，
	// 两层都要有 —— https 挡中间人，签名挡"更新服务器自己（或被攻破后）乱推"。
	if !isHTTPS(c.ServerURL) {
		return nil, fmt.Errorf("更新服务器地址必须是 https://")
	}

	q := url.Values{}
	q.Set("product", c.Product)
	q.Set("version", c.Version)
	q.Set("channel", c.Channel)
	if c.Edition != "" {
		q.Set("edition", c.Edition)
	}
	if c.Domain != "" {
		q.Set("domain", c.Domain)
	}
	if c.MachineID != "" {
		q.Set("machine_id", c.MachineID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.ServerURL+"/v1/update/check?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if c.LicenseID != "" {
		req.Header.Set("X-License-Id", c.LicenseID)
	}
	resp, err := httpx.DoRetry(c.client, req, 2)
	if err != nil {
		// 这个错几乎总是"客户这台机器出不去"，而不是我们的服务挂了 ——
		// 光把 Go 的原始错误摆出来（context deadline exceeded …）没人知道该查什么。
		// 授权激活走的是同一个地址，所以这里连不通，激活也一定失败：得先修网络。
		return nil, fmt.Errorf("连接更新服务器失败（%s，超时 %s）：本机到该地址的出站不通。"+
			"请在服务器上执行 curl -v %s/v1/update/check 看是 DNS 解析不了、还是 443 出站被挡；"+
			"授权激活连的是同一个地址，这里不通激活也会失败：%w",
			c.ServerURL, c.client.Timeout, c.ServerURL, err)
	}
	defer resp.Body.Close()

	var body struct {
		OK             bool            `json:"ok"`
		Message        string          `json:"message"`
		Code           string          `json:"code"`
		ClaimURL       string          `json:"claim_url"`
		LicensedDomain string          `json:"licensed_domain"`
		RenewURL       string          `json:"renew_url"`
		Service        json.RawMessage `json:"service"`
		Info
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("更新服务器返回异常（HTTP %d）", resp.StatusCode)
	}
	if !body.OK {
		// Error() 只是 message 本身，与从前 fmt.Errorf("%s", message) 一字不差；
		// 需要按错误码分支的调用方用 errors.As 取 *CheckError
		return nil, &CheckError{Code: body.Code, Message: body.Message, ClaimURL: body.ClaimURL,
			LicensedDomain: body.LicensedDomain, RenewURL: body.RenewURL, Service: body.Service}
	}
	// 只在真有更新时校验：没有更新时服务端通常不带 version。
	if body.Info.HasUpdate {
		if !ValidVersion(body.Info.Version) {
			return nil, fmt.Errorf("更新服务器返回的版本号非法: %q", body.Info.Version)
		}
		// 在**检查阶段**就验一次签：让"这个构建根本没法验签"或者
		// "服务端给的签名不对"在管理页面上立刻显形，而不是等管理员点了
		// "立即升级"、等半小时下完几百 MB 才报错。
		// 真正的安全边界在 Download 里（那里才有包体哈希可对），这里是提前报警。
		if err := verifyRelease(&body.Info, c.LocalDev); err != nil {
			return nil, err
		}
	}
	return &body.Info, nil
}

// isHTTPS 只接受 https:// 开头的地址（大小写不敏感）。
func isHTTPS(u string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "https://")
}
