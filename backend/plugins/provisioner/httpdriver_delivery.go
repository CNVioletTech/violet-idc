package provisioner

// HTTP 开通驱动的接入点探测：GET {base_url}/health。
//
// 与外部插件契约（docs/external-plugin-contract.md）的探活是同一个地址，返回 2xx 即在线。
// 只读：不带请求体，接收方不该因为这个请求做任何事。签名头照常带上
// （方法签 GET、请求体为空），按契约校验签名的驱动也能认出是主程序在探。

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"
)

var _ plugin.EndpointProber = (*httpDriverPlugin)(nil)

// ProbeEndpoint GET /health。没实现 /health 的老驱动会回 404，按失败报出来并说明原因。
func (p *httpDriverPlugin) ProbeEndpoint(ctx context.Context) error {
	cfg := p.cfg()
	base := strings.TrimRight(cfg["base_url"], "/")
	if base == "" {
		return errors.New("httpdriver: base_url 未配置")
	}
	if cfg["secret"] == "" {
		return errors.New("httpdriver: 签名密钥未配置")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, err := newNonce()
	if err != nil {
		return fmt.Errorf("httpdriver /health: 生成 nonce 失败: %w", err)
	}
	mac := hmac.New(sha256.New, []byte(cfg["secret"]))
	mac.Write([]byte(ts + "." + http.MethodGet + "." + req.URL.EscapedPath() + "." + nonce + "."))
	req.Header.Set("X-Smart-Timestamp", ts)
	req.Header.Set("X-Smart-Nonce", nonce)
	req.Header.Set("X-Smart-Signature", hex.EncodeToString(mac.Sum(nil)))

	resp, err := (&http.Client{Timeout: 15 * time.Second, CheckRedirect: httpx.NoRedirect, Transport: netguard.PluginTransport()}).Do(req)
	if err != nil {
		return fmt.Errorf("httpdriver /health: %w", err)
	}
	defer resp.Body.Close()
	_, _ = httpx.ReadLimited(resp.Body, 64<<10)
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return fmt.Errorf("httpdriver /health: 上游返回 http %d（服务能连上，但没有实现 GET /health，或地址填错了）", resp.StatusCode)
	}
	return fmt.Errorf("httpdriver /health: 上游返回 http %d", resp.StatusCode)
}
