package notification

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// 本文件收敛「运营侧」通知渠道的公共部分与通用 Webhook；钉钉机器人 / 企业微信机器人是收费插件，在 robots_paid.go。
// 与邮件/短信不同，它们不面向单个租户收件人（寻址在插件配置里），
// 用于把到期/欠费/停机等事件同步到运营群或第三方系统；
// notify_service 的租户通知偏好对这三个渠道不生效。

// postJSON 发 JSON 并读回 body。用默认客户端（目标是各家厂商的固定域名）。
func postJSON(ctx context.Context, urlStr string, body any, header map[string]string) ([]byte, error) {
	return postJSONWith(ctx, defaultRobotClient(), urlStr, body, header)
}

// defaultRobotClient 钉钉/企微这类**固定厂商域名**用的客户端。
// 地址不是后台自由填写的，不需要钉 IP；不跟随重定向的理由见下面 postJSONWith。
func defaultRobotClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second, CheckRedirect: httpx.NoRedirect}
}

// postJSONWith 用调用方指定的客户端发 JSON。
//
// 之所以要能换客户端：webhook 插件的地址是后台自由填的，必须用
// httpx.GuardedClient 把「校验时解析出的 IP」钉进 Transport，
// 否则发请求时的第二次 DNS 解析可以指向内网（DNS rebinding），
// 前面那道 SSRF 校验就白做了。
func postJSONWith(ctx context.Context, client *http.Client, urlStr string, body any, header map[string]string) ([]byte, error) {
	raw, err := sonic.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	// 客户端一律不跟随重定向：请求里带着机器人 webhook 的密钥/签名，
	// 跟随 302 等于把它发到重定向目标去
	resp, err := client.Do(req)
	if err != nil {
		// Go 传输层错误是 *url.Error，它的文本里带着**完整 URL**。
		// 钉钉的 access_token、企微的 key、公众号的 secret 按各家协议只能放在
		// query 里（没有 header 形态），于是这条错误会把凭据原样带出去——
		// 而它随后会被写进 notification_logs.error 并显示在管理端页面上。
		// 剥掉 url.Error 外壳、只报脱敏后的地址。
		return nil, fmt.Errorf("请求 %s 失败: %w", redactURL(urlStr), stripURLError(err))
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http %d: %s", resp.StatusCode, truncBody(data))
	}
	return data, nil
}

// redactURL 去掉 URL 的 query/fragment，只留下 scheme+host+path。
// 凭据放在 query 是钉钉/企微/微信公众号的协议规定，改不了；
// 能做的是保证凭据不随错误信息、日志一起流到别处。
func redactURL(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		return raw[:i] + "?<redacted>"
	}
	return raw
}

// stripURLError 剥掉 *url.Error 外壳，只留底层错误。
// *url.Error.Error() 会把完整请求 URL 拼进文本，是 query 里凭据泄漏的主路径。
func stripURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

// truncBody 截一小段响应体用于错误文案。
//
// 按 rune 而不是按字节切：上游的错误信息基本都是中文（钉钉/企微/公众号），
// 一个汉字 3 字节，s[:200] 有很大概率把最后一个汉字劈成半个，
// 留下一个 0xEF 之类的孤字节。这段文本会被写进 notification_logs.error 再
// 渲染到管理端页面上——非法 UTF-8 在 JSON 序列化时要么被替换成 U+FFFD，
// 要么直接让 sonic 报错，整条日志就此丢掉。
func truncBody(b []byte) string {
	s := string(b)
	rs := []rune(s)
	if len(rs) > 200 {
		return string(rs[:200])
	}
	return s
}

// checkErrcode 钉钉/企微响应统一 {"errcode":0,"errmsg":"ok"}。
func checkErrcode(name string, data []byte) error {
	var r struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := sonic.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("%s: 响应解析失败: %s", name, truncBody(data))
	}
	if r.ErrCode != 0 {
		return fmt.Errorf("%s: errcode=%d %s", name, r.ErrCode, r.ErrMsg)
	}
	return nil
}

func pluginCfg(name string) map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config(name)
}

// ==================== 通用 Webhook ====================

// webhookPlugin 把通知以 JSON POST 给任意第三方（HMAC-SHA256 签名，
// 与 provisioner httpdriver 同一签名口径：hex(HMAC(secret, ts + "." + body))）。
type webhookPlugin struct{}

func (webhookPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "webhook",
		Type:        plugin.TypeNotification,
		Title:       "Webhook",
		Version:     "1.0.0",
		Description: "把通知事件以 JSON POST 到第三方地址（X-Smart-Timestamp / X-Smart-Signature HMAC-SHA256 签名），用于对接自有告警或自动化系统",
		ConfigSchema: []plugin.ConfigField{
			{Key: "url", Label: "回调地址", Type: plugin.FieldText, Required: true, Help: "接收 POST 的完整 URL"},
			{Key: "secret", Label: "签名密钥", Type: plugin.FieldPassword, Secret: true, Help: "留空则不签名；建议配置并在接收方校验"},
		},
	}
}

func (p webhookPlugin) Send(ctx context.Context, msg plugin.NotifyMessage) error {
	c := pluginCfg("webhook")
	target := strings.TrimSpace(c["url"])
	if target == "" {
		return errors.New("webhook: 回调地址未配置")
	}
	// SSRF：回调地址是后台可填的自由文本，不校验的话填 http://169.254.169.254/
	// 就能让本服务去读云厂商元数据（临时凭据），填 http://127.0.0.1:xxxx/
	// 能打自己的内部接口。复用 OEM 回调那套校验，保持同一口径与同一放行开关
	// （自建内网部署可设 APP_OEM_WEBHOOK_ALLOW_PRIVATE=true）。
	// 校验拿回本次解析出的 IP：紧接着的请求只允许连到这几个地址，
	// 否则域名可以在"校验完"和"发请求"之间改指向内网（DNS rebinding）。
	ips, err := netguard.ValidateURLIPs(ctx, target)
	if err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	client := httpx.GuardedClient(15*time.Second, ips)
	defer client.CloseIdleConnections()
	event, _ := msg.Extra["event"].(string)
	tenantID, _ := msg.Extra["tenant_id"].(int64)
	payload := map[string]any{
		"event":     event,
		"tenant_id": tenantID,
		"subject":   msg.Subject,
		"content":   msg.Content,
		"vars":      msg.Vars,
		"sent_at":   time.Now().Unix(),
	}
	header := map[string]string{}
	if secret := strings.TrimSpace(c["secret"]); secret != "" {
		raw, _ := sonic.Marshal(payload)
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + "."))
		mac.Write(raw)
		header["X-Smart-Timestamp"] = ts
		header["X-Smart-Signature"] = hex.EncodeToString(mac.Sum(nil))
		// 签名基于本次序列化结果，body 必须原样发送
		return p.post(ctx, client, target, raw, header)
	}
	if _, err := postJSONWith(ctx, client, target, payload, header); err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	return nil
}

// post 发已序列化的 body（保证与签名一致）。client 由调用方给：
// 它是把校验过的 IP 钉死之后的客户端，见 Send。
func (webhookPlugin) post(ctx context.Context, client *http.Client, target string, raw []byte, header map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	// client 已禁重定向：URL 虽已过 SSRF 校验，但跟随 302 会把校验整个绕过
	//（新目标是新连接，钉住的 IP 管不到它），同时把自定义请求头
	// （可能含签名/令牌）送到未经校验的地址
	resp, err := client.Do(req)
	if err != nil {
		// 同 postJSON：回调地址的 query 里常带着接收方的令牌，
		// *url.Error 会把整条 URL 写进错误文本再流进 notification_logs
		return fmt.Errorf("webhook: 请求 %s 失败: %w", redactURL(target), stripURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
		return fmt.Errorf("webhook: http %d: %s", resp.StatusCode, truncBody(data))
	}
	return nil
}

func init() {
	plugin.Register(webhookPlugin{})
}
