// Package pvecloudhook_service 是 PVE Cloud 事件回调（webhook）的接收侧逻辑。
//
// pve-cloud 的投递约定（与本站 oem_webhook 同款）：
//
//	sign = hex(HMAC_SHA256(secret, timestamp + rawBody))
//	头：X-PveCloud-Event / X-PveCloud-Timestamp / X-PveCloud-Sign / X-PveCloud-Delivery
//	重试发的是同一个 Delivery id；下游 2xx 视为成功，否则 1/2/4/8/16/32 分钟退避重试 6 次。
//
// secret 存在 pvecloud 插件的接入点配置 `webhook_secret`（全局配置或任一 provisioner_endpoints 行），
// 验签时逐个试；没配 secret 的接入点不参与，全都没配等于不启用接收。
//
// 事件 → 主机行：按 external_id（=payload.instanceId，provisioner=pvecloud）找 service_instance_hosts，
// 只改开通进度 / 电源态 / 主 IP / raw.billing_state，并落一条 instance_action_logs；**不改计费状态**
// （status 由开通任务与账单引擎管，回调只是"渠道那边变了"的信号）。
//
// 放在 plugins 外：插件包不能 import biz。
package pvecloudhook_service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	PluginName      = "pvecloud"
	HeaderEvent     = "X-PveCloud-Event"
	HeaderTimestamp = "X-PveCloud-Timestamp"
	HeaderSign      = "X-PveCloud-Sign"
	HeaderDelivery  = "X-PveCloud-Delivery"

	// MaxSkew 时间戳容差：超过即拒绝（防重放）。
	MaxSkew = 5 * time.Minute
	// dedupeTTL 投递 id 的去重窗口；pve-cloud 最长重试跨度约 1 小时，48h 足够。
	dedupeTTL = 48 * time.Hour
	dedupeCap = 10000
)

var (
	ErrNotEnabled   = errors.New("pvecloud webhook: 未配置 webhook_secret")
	ErrBadTimestamp = errors.New("pvecloud webhook: 时间戳缺失或超出容差")
	ErrBadSignature = errors.New("pvecloud webhook: 签名不匹配")
)

// Sign 计算投递签名：hex(HMAC_SHA256(secret, timestamp + body))，与 pve-cloud SignWebhook 逐字节一致。
func Sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Secrets 收集全部候选 secret：全局插件配置 + 所有已启用的 pvecloud 接入点。
func Secrets(ctx context.Context) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if globals.PluginManager != nil {
		add(globals.PluginManager.Config(PluginName)["webhook_secret"])
	}
	if globals.DB != nil && globals.DB.Pool != nil {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT COALESCE(config->>'webhook_secret', '') FROM provisioner_endpoints
			 WHERE plugin_name = $1 AND enabled = true`, PluginName)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var s string
				if rows.Scan(&s) == nil {
					add(s)
				}
			}
		}
	}
	return out
}

// Verify 校验时间戳与签名。now 传 time.Now()（测试可固定）。
func Verify(ctx context.Context, timestamp, sign string, body []byte, now time.Time) error {
	ts, err := strconv.ParseInt(strings.TrimSpace(timestamp), 10, 64)
	if err != nil || ts <= 0 {
		return ErrBadTimestamp
	}
	if d := now.Sub(time.Unix(ts, 0)); d > MaxSkew || d < -MaxSkew {
		return ErrBadTimestamp
	}
	secrets := Secrets(ctx)
	if len(secrets) == 0 {
		return ErrNotEnabled
	}
	sign = strings.ToLower(strings.TrimSpace(sign))
	if sign == "" {
		return ErrBadSignature
	}
	for _, s := range secrets {
		if hmac.Equal([]byte(Sign(s, strings.TrimSpace(timestamp), body)), []byte(sign)) {
			return nil
		}
	}
	return ErrBadSignature
}

// ---- 去重 ----

var (
	dedupeMu   sync.Mutex
	dedupeSeen = map[string]time.Time{}
)

// markDelivery 记录投递 id；已见过（窗口内）返回 false。空 id 不去重。
func markDelivery(id string, now time.Time) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return true
	}
	dedupeMu.Lock()
	defer dedupeMu.Unlock()
	if t, ok := dedupeSeen[id]; ok && now.Sub(t) < dedupeTTL {
		return false
	}
	if len(dedupeSeen) >= dedupeCap {
		for k, t := range dedupeSeen {
			if now.Sub(t) >= dedupeTTL {
				delete(dedupeSeen, k)
			}
		}
		if len(dedupeSeen) >= dedupeCap { // 全是新鲜的：整体清掉，宁可多处理一次也别无限长
			dedupeSeen = map[string]time.Time{}
		}
	}
	dedupeSeen[id] = now
	return true
}

// unmarkDelivery 处理失败时放行同一投递 id 的重试。
func unmarkDelivery(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	dedupeMu.Lock()
	delete(dedupeSeen, id)
	dedupeMu.Unlock()
}

// ResetDedupe 清空去重表（测试用）。
func ResetDedupe() {
	dedupeMu.Lock()
	dedupeSeen = map[string]time.Time{}
	dedupeMu.Unlock()
}

// ---- 事件 ----

// Payload pve-cloud instance.* 事件载荷（buildInstanceEventPayload）。
type Payload struct {
	Event          string `json:"event"`
	Timestamp      int64  `json:"timestamp"`
	InstanceID     string `json:"instanceId"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	BillingState   string `json:"billingState"`
	TenantID       string `json:"tenantId"`
	UserID         string `json:"userId"`
	ExternalSource string `json:"externalSource"`
	ExternalID     string `json:"externalId"`
	VMID           int    `json:"vmid"`
	Node           string `json:"node"`
	PrivateIP      string `json:"privateIp"`
	PublicIP       string `json:"publicIp"`
	CPU            int    `json:"cpu"`
	MemoryMB       int64  `json:"memoryMb"`
	DiskGB         int64  `json:"diskGb"`
	TaskID         string `json:"taskId"`
	Reason         string `json:"reason"`
	Error          string `json:"error"`
	Message        string `json:"message"`
}

// Result 一次投递的处理结果（回给 pve-cloud 的 JSON 也用它）。
type Result struct {
	OK         bool   `json:"ok"`
	Duplicate  bool   `json:"duplicate,omitempty"`
	Matched    bool   `json:"matched"`
	InstanceID int64  `json:"instance_id,omitempty"`
	Event      string `json:"event,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Handle 处理一条已验签的投递。找不到对应实例也返回成功（pve-cloud 不该为此重试）。
func Handle(ctx context.Context, event, delivery string, body []byte, now time.Time) (*Result, error) {
	res := &Result{OK: true, Event: event}
	if !markDelivery(delivery, now) {
		res.Duplicate = true
		res.Note = "duplicate delivery"
		return res, nil
	}
	var p Payload
	if err := sonic.Unmarshal(body, &p); err != nil {
		unmarkDelivery(delivery)
		return nil, fmt.Errorf("pvecloud webhook: 载荷不是 JSON: %w", err)
	}
	if event == "" {
		event = p.Event
		res.Event = event
	}
	if event == "ping" {
		res.Note = "pong"
		return res, nil
	}
	if p.InstanceID == "" {
		res.Note = "no instanceId"
		return res, nil
	}
	siID, tenantID, ok := findHost(ctx, p.InstanceID)
	if !ok {
		res.Note = "instance not found"
		return res, nil
	}
	res.Matched, res.InstanceID = true, siID
	if err := apply(ctx, siID, event, &p); err != nil {
		unmarkDelivery(delivery)
		return nil, err
	}
	params := map[string]any{
		"delivery": delivery, "external_id": p.InstanceID, "status": p.Status, "billing_state": p.BillingState,
	}
	if p.PublicIP != "" {
		params["public_ip"] = p.PublicIP
	}
	if p.TaskID != "" {
		params["task_id"] = p.TaskID
	}
	if r := firstNonBlank(p.Reason, p.Error, p.Message); r != "" {
		params["reason"] = r
	}
	service_instance_service.RecordAction(ctx, siID, tenantID,
		service_instance_service.LogActor{Type: entity.ActorSystem, Name: "pvecloud-webhook"},
		"webhook:"+event, params, event != "instance.failed", firstNonBlank(p.Error, p.Reason), 0, 0)
	return res, nil
}

// findHost 按渠道 + external_id 找主机行。
func findHost(ctx context.Context, externalID string) (siID, tenantID int64, ok bool) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, 0, false
	}
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT h.service_instance_id, si.tenant_id
		  FROM service_instance_hosts h
		  JOIN service_instances si ON si.id = h.service_instance_id AND si.deleted_at IS NULL
		 WHERE h.provisioner = $1 AND h.external_id = $2
		 ORDER BY h.service_instance_id DESC LIMIT 1`, PluginName, externalID).Scan(&siID, &tenantID)
	if err != nil {
		return 0, 0, false
	}
	return siID, tenantID, true
}

// apply 按事件更新主机行。
func apply(ctx context.Context, siID int64, event string, p *Payload) error {
	raw := map[string]any{"vm_status": p.Status, "last_event": event, "last_event_at": time.Now().Format(time.RFC3339)}
	if p.BillingState != "" {
		raw["billing_state"] = p.BillingState
	}
	if p.Node != "" {
		raw["node_id"] = p.Node
	}
	if p.VMID > 0 {
		raw["vmid"] = p.VMID
	}
	if p.PrivateIP != "" {
		raw["private_ip"] = p.PrivateIP
	}
	set := []string{"raw = COALESCE(raw, '{}'::jsonb) || $2::jsonb", "last_synced_at = NOW()", "updated_at = NOW()"}
	args := []any{siID, mustJSON(raw)}
	n := 3
	add := func(col string, v any) {
		args = append(args, v)
		set = append(set, fmt.Sprintf("%s = $%d", col, n))
		n++
	}
	switch event {
	case "instance.ready":
		add("provision_status", entity.ProvisionStatusActive)
		add("provision_error", "")
		add("power_status", "on")
		if ip := strings.TrimSpace(p.PublicIP); ip != "" {
			add("main_ip", ip)
		} else if ip := strings.TrimSpace(p.PrivateIP); ip != "" {
			set = append(set, fmt.Sprintf("main_ip = CASE WHEN main_ip = '' THEN $%d ELSE main_ip END", n))
			args = append(args, ip)
			n++
		}
	case "instance.failed":
		add("provision_status", entity.ProvisionStatusFailed)
		add("provision_error", truncate(firstNonBlank(p.Error, p.Reason, p.Message, "PVE Cloud 报告开通失败"), 500))
	case "instance.created":
		if p.TaskID != "" {
			raw["taskid"] = p.TaskID
			args[1] = mustJSON(raw)
		}
	case "instance.suspended":
		add("power_status", "off")
	case "instance.unsuspended", "instance.restored":
		add("power_status", "on")
	case "instance.terminated":
		add("power_status", "off")
	case "instance.deleted":
		add("power_status", "off")
		raw["billing_state"] = "deleted"
		args[1] = mustJSON(raw)
	default:
		// 未知事件：只记 raw 与日志
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE service_instance_hosts SET `+strings.Join(set, ", ")+` WHERE service_instance_id = $1`, args...); err != nil {
		hlog.CtxWarnf(ctx, "pvecloud webhook: update host si=%d event=%s: %v", siID, event, err)
		return fmt.Errorf("pvecloud webhook: 更新主机行失败: %w", err)
	}
	return nil
}

func mustJSON(v any) string {
	b, _ := sonic.Marshal(v)
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func firstNonBlank(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
