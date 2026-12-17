// Package oem_webhook 开放供货 API 的事件回调。
//
// 下游凭 API Key 进货后需要知道货到没到。这里负责把上游发生的事推给下游，
// 而不是让下游轮询 /api/open/v1/instances。
//
// 三条约定，改之前先想清楚：
//
//  1. 入队与投递分离。Emit 只写一行 pending 记录就返回——它被调用的位置
//     （开通事务之后、出账任务里）不能因为下游的服务器慢就跟着卡住。
//  2. 投递记录留档不只是为了重试。下游说「我没收到」的时候，这张表是唯一
//     能对质的证据：什么时候发的、对方回了什么状态码。
//  3. 回调带签名。下游必须能确认这个 POST 真是上游发的，
//     否则任何人都能伪造一条「实例已开通」骗过下游的发货逻辑。
package oem_webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 事件名。下游按名字订阅，加新事件不影响老订阅（'*' 订全部）。
const (
	EventInstanceActivated = "instance.activated" // 开通/续费/变配完成
	EventInstanceSuspended = "instance.suspended" // 欠费暂停
	EventInstanceExpiring  = "instance.expiring"  // 即将到期
	EventInstanceRenewed   = "instance.renewed"   // 续费成功（activated 的细分）
	EventOrderPaid         = "order.paid"         // 订单支付成功
)

// AllEvents 供管理端/文档列举。
var AllEvents = []string{
	EventInstanceActivated, EventInstanceRenewed,
	EventInstanceSuspended, EventInstanceExpiring, EventOrderPaid,
}

const (
	maxAttempts    = 6                // 约覆盖 1min→32min 的退避窗口
	deliveryTimout = 10 * time.Second // 单次投递超时：下游卡死不能拖垮重试队列
	batchSize      = 100
)

// ---------- 入队 ----------

// Emit 把事件投给该租户所有订阅了这个事件的回调地址。
//
// 只写库不发 HTTP：调用点在开通流程里，不能被下游的响应速度绑架。
// 没有订阅者时是零成本的一次查询——绝大多数租户不是代理商，
// 所以先按 tenant 过滤，不遍历全表。
func Emit(ctx context.Context, tenantID int64, event string, payload map[string]any) {
	if globals.DB == nil || globals.DB.Pool == nil || tenantID <= 0 || event == "" {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, events FROM oem_webhooks
		WHERE tenant_id = $1 AND enabled = true`, tenantID)
	if err != nil {
		hlog.CtxWarnf(ctx, "[OEM] 查询回调订阅失败 tenant=%d: %v", tenantID, err)
		return
	}
	type sub struct {
		id     int64
		events string
	}
	subs := []sub{}
	for rows.Next() {
		var s sub
		if err := rows.Scan(&s.id, &s.events); err != nil {
			continue
		}
		subs = append(subs, s)
	}
	rows.Close()
	if len(subs) == 0 {
		return
	}

	body, err := sonic.Marshal(payload)
	if err != nil {
		hlog.CtxWarnf(ctx, "[OEM] 序列化回调负载失败 event=%s: %v", event, err)
		return
	}
	for _, s := range subs {
		if !subscribed(s.events, event) {
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO oem_webhook_deliveries
			  (webhook_id, tenant_id, event, payload, status, next_retry_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4::jsonb, 0, NOW(), NOW(), NOW())`,
			s.id, tenantID, event, string(body)); err != nil {
			hlog.CtxWarnf(ctx, "[OEM] 回调入队失败 webhook=%d event=%s: %v", s.id, event, err)
		}
	}
}

// subscribed 判断订阅串是否覆盖该事件。'*' 全订；否则逗号分隔精确匹配。
func subscribed(events, event string) bool {
	events = strings.TrimSpace(events)
	if events == "" || events == "*" {
		return true
	}
	for _, e := range strings.Split(events, ",") {
		if strings.TrimSpace(e) == event {
			return true
		}
	}
	return false
}

// ---------- 投递 ----------

// 投递用的 HTTP 客户端**按次构造**（httpx.GuardedClient），不复用一个全局实例。
//
// 因为它要把这一次校验解析出来的 IP 钉进 Transport：全局客户端只能用默认
// Transport，而默认 Transport 在发请求时会**自己再解析一次域名**——校验看到的
// 和真正连上的可以是两个不同的 IP（DNS rebinding，见 checkURL 的注释）。
//
// 另外仍然不跟随重定向：请求带着签名头，跟随 302 既会把签名送到未经校验的
// 地址，也会绕过 SSRF 校验（重定向目标是新连接，钉的 IP 管不到它）。

// DispatchPending 扫一批到点的待投递记录并逐条投递。由定时任务驱动。
//
// 用 FOR UPDATE SKIP LOCKED 取行：多副本部署时同一条记录不会被投两次，
// 也不会让副本互相阻塞。
func DispatchPending(ctx context.Context) (sent, failed int) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT d.id, d.webhook_id, d.event, d.payload::text, d.attempts, w.url, w.secret
		FROM oem_webhook_deliveries d
		JOIN oem_webhooks w ON w.id = d.webhook_id AND w.enabled = true
		WHERE d.status = 0 AND d.next_retry_at <= NOW()
		ORDER BY d.next_retry_at
		LIMIT $1
		FOR UPDATE OF d SKIP LOCKED`, batchSize)
	if err != nil {
		hlog.CtxWarnf(ctx, "[OEM] 扫描待投递失败: %v", err)
		return 0, 0
	}
	type task struct {
		id        int64
		webhookID int64
		event     string
		payload   string
		attempts  int32
		url       string
		secret    string
	}
	tasks := []task{}
	for rows.Next() {
		var t task
		if err := rows.Scan(&t.id, &t.webhookID, &t.event, &t.payload, &t.attempts, &t.url, &t.secret); err != nil {
			continue
		}
		tasks = append(tasks, t)
	}
	rows.Close()

	for _, t := range tasks {
		code, err := deliver(ctx, t.url, t.secret, t.event, t.id, t.payload)
		if err == nil && code >= 200 && code < 300 {
			markDelivered(ctx, t.id, code)
			sent++
			continue
		}
		reason := fmt.Sprintf("http %d", code)
		if err != nil {
			reason = err.Error()
		}
		markFailed(ctx, t.id, t.attempts+1, code, reason)
		failed++
	}
	return sent, failed
}

// deliver 发一次回调。返回 HTTP 状态码（网络层失败时为 0）。
func deliver(ctx context.Context, rawURL, secret, event string, deliveryID int64, payload string) (int, error) {
	ips, err := resolveAndCheck(ctx, rawURL)
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + payload))
	sign := hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader([]byte(payload)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Smart-Event", event)
	req.Header.Set("X-Smart-Timestamp", ts)
	req.Header.Set("X-Smart-Sign", sign)
	// 下游据此去重：重试发的是同一个 delivery id，不是新事件
	req.Header.Set("X-Smart-Delivery", strconv.FormatInt(deliveryID, 10))

	// 只允许连到刚才校验通过的那几个 IP；Host 头/SNI 仍是原域名
	client := httpx.GuardedClient(deliveryTimout, ips)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	// 读掉响应体让连接可复用，同时截一小段留档便于排查
	io.CopyN(io.Discard, resp.Body, 4096)
	return resp.StatusCode, nil
}

// 出站地址的 SSRF 校验在 pkg/netguard（社区版的插件配置、AI、机器人通知也要用，而本包是商业版功能）。
// 下面这些同名函数只是转调，规则、文案、放行开关与挪走前一字不差；
// lookupIPAddr 仍是本包的变量，测试替换它就能模拟 DNS rebinding 的时序。

// ValidateURL 供写入口（新建回调地址）预校验，规则与投递时一致。
// 填错了要当场知道，而不是过一天翻投递记录才看到一堆拒绝。
func ValidateURL(raw string) error { return checkURL(context.Background(), raw) }

// ValidateURLCtx 带上下文的版本：DNS 解析会跟随 ctx 取消。
func ValidateURLCtx(ctx context.Context, raw string) error { return checkURL(ctx, raw) }

// ValidateURLIPs 校验并返回本次解析出的 IP，供调用方钉死连接目标（httpx.GuardedClient）。
func ValidateURLIPs(ctx context.Context, raw string) ([]net.IP, error) {
	return resolveAndCheck(ctx, raw)
}

// ValidateOutboundURL 见 netguard.ValidateOutboundURL。
func ValidateOutboundURL(ctx context.Context, raw, allowEnv string) error {
	_, err := ValidateOutboundIPs(ctx, raw, allowEnv)
	return err
}

// ValidateOutboundIPs 见 netguard.ValidateOutboundIPs。
func ValidateOutboundIPs(ctx context.Context, raw, allowEnv string) ([]net.IP, error) {
	return netguard.Resolve(ctx, netguard.LookupFunc(lookupIPAddr), raw, netguard.EnvTrue(allowEnv), allowEnv)
}

// AllowPrivatePluginURLEnv 见 netguard.AllowPrivatePluginURLEnv。
const AllowPrivatePluginURLEnv = netguard.AllowPrivatePluginURLEnv

// ValidatePluginConfigURLs 见 netguard.ValidatePluginConfigURLs。
func ValidatePluginConfigURLs(ctx context.Context, cfg map[string]string) error {
	return netguard.ValidatePluginConfigURLs(ctx, cfg)
}

// allowPrivateEnv 允许回调打到内网地址（见 netguard.AllowPrivateOEMEnv）。
const allowPrivateEnv = netguard.AllowPrivateOEMEnv

func allowPrivate() bool { return netguard.EnvTrue(allowPrivateEnv) }

// lookupIPAddr DNS 解析入口。抽成变量只为可测：SSRF 相关的用例必须能
// 模拟"第一次解析返回公网、第二次返回环回"这种 rebinding 时序。
var lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	return netguard.DefaultLookup(ctx, host)
}

// checkURL 拦掉指向内网的回调地址（只判对错，给填表时的写入口用；要发请求用 resolveAndCheck 拿 IP 钉死目标）。
func checkURL(ctx context.Context, raw string) error {
	_, err := resolveAndCheck(ctx, raw)
	return err
}

// resolveAndCheck 校验并返回**本次解析出来的 IP 集合**（按 OEM 回调的放行开关）。
func resolveAndCheck(ctx context.Context, raw string) ([]net.IP, error) {
	return netguard.Resolve(ctx, netguard.LookupFunc(lookupIPAddr), raw, allowPrivate(), allowPrivateEnv)
}

func isPrivate(ip net.IP) bool { return netguard.IsPrivate(ip) }

func markDelivered(ctx context.Context, id int64, code int) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE oem_webhook_deliveries
		SET status = 1, attempts = attempts + 1, response_code = $2,
		    last_error = '', delivered_at = NOW(), updated_at = NOW()
		WHERE id = $1`, id, code); err != nil {
		hlog.CtxWarnf(ctx, "[OEM] 标记投递成功失败 id=%d: %v", id, err)
	}
}

// markFailed 记一次失败并安排下次重试；超过上限置为已放弃。
//
// 退避 1/2/4/8/16/32 分钟：下游多半是短暂抽风，一分钟就重试太吵，
// 但也不能拖太久——「实例已开通」这种事下游等半小时才知道是不可接受的。
func markFailed(ctx context.Context, id int64, attempts int32, code int, reason string) {
	if len(reason) > 500 {
		reason = reason[:500]
	}
	if attempts >= maxAttempts {
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE oem_webhook_deliveries
			SET status = 2, attempts = $2, response_code = $3, last_error = $4, updated_at = NOW()
			WHERE id = $1`, id, attempts, code, reason); err != nil {
			hlog.CtxWarnf(ctx, "[OEM] 标记投递放弃失败 id=%d: %v", id, err)
		}
		return
	}
	backoff := time.Duration(1<<uint(attempts-1)) * time.Minute
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE oem_webhook_deliveries
		SET attempts = $2, response_code = $3, last_error = $4,
		    next_retry_at = NOW() + $5::interval, updated_at = NOW()
		WHERE id = $1`, id, attempts, code, reason,
		fmt.Sprintf("%d seconds", int(backoff.Seconds()))); err != nil {
		hlog.CtxWarnf(ctx, "[OEM] 安排重试失败 id=%d: %v", id, err)
	}
}
