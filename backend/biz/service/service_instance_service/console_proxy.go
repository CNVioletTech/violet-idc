package service_instance_service

// 控制台 WebSocket 代理：浏览器里的 noVNC ⇄ 平台 ⇄ 渠道（PVE vncwebsocket 等）。
//
// 流程：
//  1. GET /service-instances/:id/console → VMConsoleURL：插件实现了 WebConsoleProvider 时
//     取上游连接目标，签一张一次性票据（随机 token，默认 60s，存缓存），
//     返回 noVNC 页面地址 /console/novnc/console.html?token=…&password=…
//  2. 浏览器打开页面，noVNC 连 wss://<平台>/api/v1/console/ws/<token>
//  3. ConsoleWS 校验并作废票据 → 用票据里的目标拨上游（带认证头 / 自签证书开关）→ 双向转发帧
//
// 票据里存的是上游地址与认证头，只在服务端流转；浏览器只拿到 token 与 VNC 口令。

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	gws "github.com/gorilla/websocket"
)

const (
	consoleTicketPrefix  = "console:ticket:"
	consoleTicketDefault = 60 * time.Second
	consoleTicketMax     = 10 * time.Minute
	// ConsolePagePath noVNC 页面（前端 public/novnc/console.html，控制台部署在 /console/ 子路径）
	ConsolePagePath = "/console/novnc/console.html"
)

type consoleTicket struct {
	InstanceID   int64       `json:"instance_id"`
	URL          string      `json:"url"`
	Header       http.Header `json:"header,omitempty"`
	Subprotocols []string    `json:"subprotocols,omitempty"`
	InsecureTLS  bool        `json:"insecure_tls,omitempty"`
}

// issueConsoleTicket 签一次性票据并返回 noVNC 页面 URL。
func issueConsoleTicket(ctx context.Context, si *entity.ServiceInstance, target *plugin.ConsoleTarget) (string, error) {
	if target == nil || target.URL == "" {
		return "", errors.New("empty console target")
	}
	if globals.CacheClient == nil {
		return "", errors.New("cache not ready")
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	ttl := consoleTicketDefault
	if target.TTLSeconds > 0 {
		ttl = time.Duration(target.TTLSeconds) * time.Second
		if ttl > consoleTicketMax {
			ttl = consoleTicketMax
		}
	}
	raw, _ := sonic.Marshal(consoleTicket{InstanceID: si.Id, URL: target.URL, Header: target.Header,
		Subprotocols: target.Subprotocols, InsecureTLS: target.InsecureTLS})
	if err := globals.CacheClient.Set(ctx, consoleTicketPrefix+token, string(raw), ttl); err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("token", token)
	if target.Password != "" {
		q.Set("password", target.Password)
	}
	title := target.Title
	if title == "" {
		title = si.Name
	}
	q.Set("name", title)
	return ConsolePagePath + "?" + q.Encode(), nil
}

// consumeConsoleTicket 取出并作废票据（一次性）。
func consumeConsoleTicket(ctx context.Context, token string) (*consoleTicket, bool) {
	if globals.CacheClient == nil || len(token) < 16 || len(token) > 128 {
		return nil, false
	}
	for _, r := range token {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return nil, false
		}
	}
	key := consoleTicketPrefix + token
	raw, err := globals.CacheClient.Get(ctx, key)
	if err != nil || raw == "" {
		return nil, false
	}
	_ = globals.CacheClient.Del(ctx, key)
	var t consoleTicket
	if err := sonic.Unmarshal([]byte(raw), &t); err != nil || t.URL == "" {
		return nil, false
	}
	return &t, true
}

// consoleTargetOf 插件的上游目标（实现了 WebConsoleProvider 才有）。
func consoleTargetOf(ctx context.Context, pp plugin.ProvisionerPlugin, ref plugin.ResourceRef) (*plugin.ConsoleTarget, bool, error) {
	wp, ok := pp.(plugin.WebConsoleProvider)
	if !ok {
		return nil, false, nil
	}
	t, err := wp.ConsoleTarget(ctx, ref)
	return t, true, err
}

// ConsoleUpstream 按票据拨上游 WebSocket。调用方负责浏览器侧的升级与转发。
func ConsoleUpstream(ctx context.Context, token string) (*gws.Conn, int64, int) {
	t, ok := consumeConsoleTicket(ctx, token)
	if !ok {
		return nil, 0, code.VMNotProvisioned
	}
	dialer := &gws.Dialer{
		HandshakeTimeout: 15 * time.Second,
		Subprotocols:     t.Subprotocols,
		// 渠道 WebSocket 直连，不走平台出站代理（http(s)_proxy）：渠道地址常在内网，
		// 走代理只会把内网地址交给外部代理导致失败。与 provisioner 自建 http.Client 同策略。
		Proxy: nil,
	}
	if t.InsecureTLS {
		dialer.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 渠道自签证书，由接入点配置显式开启
	}
	hdr := http.Header{}
	for k, v := range t.Header {
		hdr[k] = v
	}
	conn, resp, err := dialer.DialContext(ctx, t.URL, hdr)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		hlog.CtxErrorf(ctx, "console proxy: dial upstream for si=%d failed (http %d): %v", t.InstanceID, status, err)
		return nil, t.InstanceID, code.VMPowerFailed
	}
	return conn, t.InstanceID, code.Success
}

// consoleURLFallbackTitle 页面标题：实例名去掉订单号后缀那段太长的部分。
func consoleURLFallbackTitle(si *entity.ServiceInstance) string {
	if i := strings.LastIndex(si.Name, "-"); i > 0 && len(si.Name)-i > 12 {
		return si.Name[:i]
	}
	return si.Name
}
