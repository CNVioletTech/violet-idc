package extplugin

import (
	"bytes"
	"context"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"

	"github.com/bytedance/sonic"
)

// Client 带签名的插件服务客户端。
type Client struct {
	BaseURL string
	Secret  string
	// Timeout 默认超时；Timeouts 按动词覆盖（秒）。
	Timeout  time.Duration
	Timeouts map[string]int
	// HTTPClient 测试可替换；nil 时每次请求先解析主机名、过出站黑名单，再把解析出的 IP
	// 钉死到连接上（pkg/httpx：防 SSRF 与 DNS rebinding），且不跟随重定向。
	HTTPClient *http.Client
	// AllowPrivate 放行内网/回环目标（本机 Docker 里的插件、本地联调）。仍会钉 IP。
	AllowPrivate bool
}

// Envelope 响应信封。
type Envelope struct {
	Code    int                    `json:"code"`
	Message string                 `json:"message"`
	Data    sonic.NoCopyRawMessage `json:"data"`
}

// Sign 计算 v2 签名：hex(HMAC-SHA256(secret, ts.method.path.nonce.body))。
// 导出给 plugin-check 与参考实现的测试复用。
func Sign(secret, ts, method, urlPath, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + method + "." + urlPath + "." + nonce + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// NewNonce 32 位十六进制随机串。
func NewNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := crand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (c *Client) timeoutFor(path string) time.Duration {
	key := strings.TrimPrefix(path, "/")
	if n, ok := c.Timeouts[key]; ok && n > 0 && n <= 180 {
		return time.Duration(n) * time.Second
	}
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 30 * time.Second
}

func (c *Client) do(ctx context.Context, method, path string, body []byte) ([]byte, int, error) {
	if c.BaseURL == "" {
		return nil, 0, errors.New("插件地址为空")
	}
	if c.Secret == "" {
		return nil, 0, errors.New("插件签名密钥为空")
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, err := NewNonce()
	if err != nil {
		return nil, 0, fmt.Errorf("生成 nonce 失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Smart-Contract", strconv.Itoa(ContractVersion))
	req.Header.Set("X-Smart-Timestamp", ts)
	req.Header.Set("X-Smart-Nonce", nonce)
	req.Header.Set("X-Smart-Signature", Sign(c.Secret, ts, method, req.URL.EscapedPath(), nonce, body))

	timeout := c.timeoutFor(path)
	hc := c.HTTPClient
	if hc == nil {
		// 每次请求解析一次主机名并把 IP 钉死到连接上：管理员填的地址不能把主程序
		// 变成一个能打内网/云元数据的跳板，校验与真正建连之间也不再有第二次 DNS。
		// 不跟随重定向：请求里带着配置与密钥，跟随 302 会把它们送到别处。
		ips, err := httpx.ResolveHost(ctx, req.URL.Hostname(), c.AllowPrivate)
		if err != nil {
			return nil, 0, fmt.Errorf("插件地址校验失败（%s）: %w", path, err)
		}
		gc := httpx.GuardedClient(timeout, ips)
		defer gc.CloseIdleConnections()
		hc = gc
	}
	ctx2, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := hc.Do(req.WithContext(ctx2))
	if err != nil {
		return nil, 0, fmt.Errorf("插件服务不可达（%s）: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("读取插件响应失败（%s）: %w", path, err)
	}
	return data, resp.StatusCode, nil
}

// Call 签名调用一个动词，返回信封里的 data。code != 0 时 message 原话进错误。
func (c *Client) Call(ctx context.Context, path string, body any) ([]byte, error) {
	raw, err := sonic.Marshal(body)
	if err != nil {
		return nil, err
	}
	data, status, err := c.do(ctx, http.MethodPost, path, raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("插件 %s 返回 HTTP %d: %s", path, status, truncate(data))
	}
	var env Envelope
	if err := sonic.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("插件 %s 响应不是契约信封: %s", path, truncate(data))
	}
	if env.Code != 0 {
		return nil, fmt.Errorf("插件 %s 失败(code=%d): %s", path, env.Code, env.Message)
	}
	return env.Data, nil
}

// CallInto 调用并把 data 解进 out。
func (c *Client) CallInto(ctx context.Context, path string, body any, out any) error {
	data, err := c.Call(ctx, path, body)
	if err != nil {
		return err
	}
	if out == nil || len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := sonic.Unmarshal(data, out); err != nil {
		return fmt.Errorf("插件 %s 的 data 形状不对: %v", path, err)
	}
	return nil
}

// FetchManifest GET /manifest（也签名：插件据此确认是自己认识的主程序在问）。
func (c *Client) FetchManifest(ctx context.Context) (*Manifest, error) {
	data, status, err := c.do(ctx, http.MethodGet, PathManifest, nil)
	if err != nil {
		return nil, err
	}
	if status == 401 || status == 403 {
		return nil, fmt.Errorf("插件拒绝了签名（HTTP %d）：请核对签名密钥是否与插件侧一致，以及两边时钟是否同步", status)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("读取清单失败：HTTP %d %s", status, truncate(data))
	}
	// 清单允许两种形状：裸清单，或信封里 data 是清单
	var m Manifest
	if err := sonic.Unmarshal(data, &m); err == nil && m.Name != "" {
		return &m, nil
	}
	var env Envelope
	if err := sonic.Unmarshal(data, &env); err != nil || len(env.Data) == 0 {
		return nil, fmt.Errorf("清单不是合法 JSON: %s", truncate(data))
	}
	if env.Code != 0 {
		return nil, fmt.Errorf("读取清单失败(code=%d): %s", env.Code, env.Message)
	}
	if err := sonic.Unmarshal(env.Data, &m); err != nil {
		return nil, fmt.Errorf("清单形状不对: %v", err)
	}
	return &m, nil
}

// Health GET /health，2xx 即在线。
func (c *Client) Health(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, status, err := c.do(ctx, http.MethodGet, PathHealth, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("健康检查返回 HTTP %d", status)
	}
	return nil
}

func truncate(b []byte) string {
	// 按字符截断而不是按字节：错误原文会进 JSON 响应，切在多字节字符中间就是非法 UTF-8
	return truncateRunes(strings.TrimSpace(string(b)), 200)
}
