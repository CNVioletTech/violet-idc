package zjmfcompat

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/service/oem_webhook"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 回推：魔方下游在结算成功那一刻就把主机标成 Active，之后的真相（开通成功/失败、暂停、删除、
// 续费后的新到期日、IP）靠上游主动推 `POST {downstream_url}/console/v1/upstream/sync`，
// 载荷用下游供应商记录里那把 RSA 私钥配对的公钥加密（协议 §5.2）。
//
// 这里不挂事件总线，而是定时扫描经 /zjmf 下的单（orders.extra.zjmf.downstream 非空）、
// 与上次推送的快照 extra.zjmf.pushed 比对，有变化就推——MQ 关闭也能工作，重启不丢。

const (
	rsaBits      = 4096
	rsaChunk     = 117 // 魔方 openssl_public_encrypt 的分块；下游按 512 字节块解密，所以密钥必须是 4096 位
	pushInterval = 20 * time.Second
	pushMaxTries = 12
)

// pushClientFor 按 downstream_url 造一个出站客户端。
//
// downstream_url 是下游在 cart/clear 时**自报**的，代理商账号即可写入任意地址；
// 回推时服务端会带表单往它 POST。不校验就是一个已登录代理商可触发的 SSRF：
// 指到 127.0.0.1 / 169.254.169.254 / 内网段就能替它探测、打内网服务。
// 复用 OEM 回调那套规则（禁内网 + DNS 解析结果钉死 + 不跟随重定向），
// 放行开关同样是 APP_OEM_WEBHOOK_ALLOW_PRIVATE —— 它的语义正是"下游就在我内网"。
func pushClientFor(ctx context.Context, rawURL string) (*http.Client, error) {
	ips, err := oem_webhook.ValidateURLIPs(ctx, rawURL)
	if err != nil {
		return nil, &pushRejected{msg: "downstream_url 不允许: " + err.Error()}
	}
	return httpx.GuardedClient(15*time.Second, ips), nil
}

// GenerateKeypair 生成回推用的 RSA-4096 密钥对：私钥交给下游填进「供应商 → secret」，公钥留在 api_keys。
func GenerateKeypair() (privPEM, pubPEM string, err error) {
	key, err := rsa.GenerateKey(rand.Reader, rsaBits)
	if err != nil {
		return "", "", err
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", err
	}
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
	pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	return privPEM, pubPEM, nil
}

func parsePublicKey(s string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(s)))
	if block == nil {
		return nil, errors.New("公钥不是 PEM")
	}
	if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if r, ok := k.(*rsa.PublicKey); ok {
			return r, nil
		}
	}
	if r, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return r, nil
	}
	return nil, errors.New("不是 RSA 公钥")
}

// encryptChunks 魔方 HostModel::upstreamSyncHost 的加密：117 字节一块 PKCS#1 v1.5，密文拼接后 base64。
func encryptChunks(pub *rsa.PublicKey, data []byte) (string, error) {
	var out bytes.Buffer
	for len(data) > 0 {
		n := rsaChunk
		if len(data) < n {
			n = len(data)
		}
		ct, err := rsa.EncryptPKCS1v15(rand.Reader, pub, data[:n])
		if err != nil {
			return "", err
		}
		out.Write(ct)
		data = data[n:]
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

// pushState 上次推送的快照（orders.extra.zjmf.pushed）。
type pushState struct {
	Status   string `json:"status"`
	DueTime  int64  `json:"due_time"`
	IP       string `json:"ip"`
	Action   string `json:"action,omitempty"`
	At       string `json:"at,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	NextTry  int64  `json:"next_try,omitempty"`
	Error    string `json:"error,omitempty"`
}

type pushCandidate struct {
	OrderID   int64
	TenantID  int64
	URL       string
	HostID    string
	Token     string // 下游报的 downstream_token（老财务面签名用）
	Type      string // default = 魔方 v10（RSA）；finance = 老财务（md5 签名表单）
	PublicKey string
	Prev      pushState
}

// decideAction 按状态变化选魔方的 action；"" = 不用推。
func decideAction(prev, cur pushState) string {
	switch cur.Status {
	case "", "Pending", "Unpaid":
		return "" // 还没结果，等
	}
	if prev.Status == "" {
		switch cur.Status {
		case "Active", "Failed":
			return "module_create"
		case "Deleted", "Cancelled":
			return "module_terminate"
		}
		return "update_host"
	}
	if prev.Status == "Failed" && cur.Status == "Failed" {
		return "" // 还没开出来，到期时间、IP 变不变都不用说
	}
	if prev.Status != cur.Status {
		switch {
		case prev.Status == "Failed" && cur.Status == "Active":
			return "module_create" // 上回说开通失败，后来重试开好了：按开通成功再推一次，下游才会改回已开通
		case cur.Status == "Suspended":
			return "module_suspend"
		case cur.Status == "Active" && prev.Status == "Suspended":
			return "module_unsuspend"
		case cur.Status == "Deleted" || cur.Status == "Cancelled":
			return "module_terminate"
		}
		return "update_host"
	}
	if cur.DueTime != 0 && prev.DueTime != cur.DueTime {
		return "host_renew"
	}
	if prev.IP != cur.IP {
		return "update_host"
	}
	return ""
}

var pusherOnce sync.Once

// StartPusher 启动回推轮询（进程内只起一次）。
func StartPusher() {
	pusherOnce.Do(func() {
		go func() {
			t := time.NewTicker(pushInterval)
			defer t.Stop()
			for range t.C {
				func() {
					defer func() {
						if r := recover(); r != nil {
							hlog.Errorf("zjmfcompat: pusher panic: %v", r)
						}
					}()
					PushOnce(context.Background())
				}()
			}
		}()
	})
}

// PushOnce 扫一遍需要回推的单。
func PushOnce(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT o.id, o.tenant_id,
		       COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_url', ''),
		       COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_host_id', ''),
		       COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_token', ''),
		       COALESCE(o.extra->'zjmf'->'downstream'->>'type', ''),
		       COALESCE(o.extra->'zjmf'->'pushed', '{}'::jsonb)::text,
		       COALESCE(ak.zjmf_public_key, '')
		  FROM orders o
		  LEFT JOIN api_keys ak ON ak.id = NULLIF(o.extra->'zjmf'->>'api_key_id', '')::bigint
		 WHERE o.type = 'new' AND o.status = 1
		   AND COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_url', '') <> ''
		   AND COALESCE(o.extra->'zjmf'->'downstream'->>'downstream_host_id', '') <> ''
		   AND COALESCE(o.extra->'zjmf'->'pushed'->>'status', '') NOT IN ('Deleted', 'Cancelled')
		 ORDER BY o.id`)
	if err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: pusher scan: %v", err)
		return
	}
	var cands []pushCandidate
	for rows.Next() {
		var c pushCandidate
		var prevRaw string
		if err := rows.Scan(&c.OrderID, &c.TenantID, &c.URL, &c.HostID, &c.Token, &c.Type, &prevRaw, &c.PublicKey); err != nil {
			continue
		}
		_ = sonic.Unmarshal([]byte(prevRaw), &c.Prev)
		cands = append(cands, c)
	}
	rows.Close()

	now := time.Now().Unix()
	for _, cand := range cands {
		if cand.Prev.NextTry > now {
			continue // 退避中
		}
		if cand.Type != "finance" && cand.PublicKey == "" {
			continue // 魔方 v10 面：代理商没配回推公钥
		}
		h, err := resolveHost(ctx, cand.TenantID, cand.OrderID)
		if err != nil || h.Transferred {
			continue // 过户走的：新主人的续费、停机、换 IP 不告诉原代理商
		}
		ipd := hostIPData(ctx, h)
		cur := pushState{Status: h.mfStatus(), DueTime: unix(h.ExpiresAt), IP: str(ipd, "dedicate_ip")}
		action := decideAction(cand.Prev, cur)
		if action == "" {
			continue
		}
		state := cur
		state.Action = action
		state.At = time.Now().Format(time.RFC3339)
		if action == "host_renew" || action == "module_suspend" || action == "module_unsuspend" {
			state.IP = cand.Prev.IP // 下游收这几种时不看 IP：一起变了的，下一轮再推一次 update_host
		}
		if err := pushHost(ctx, cand, h, ipd, action, cur.Status); err != nil {
			var rejected *pushRejected
			if errors.As(err, &rejected) {
				// 下游收到了但不认（比如它那边主机已删）：记下来不再重试，状态照常前进
				state.Error = err.Error()
				hlog.CtxWarnf(ctx, "zjmfcompat: push order=%d action=%s rejected: %v", cand.OrderID, action, err)
			} else {
				// 网络类失败：保留旧快照，退避重试
				state = cand.Prev
				state.Attempts++
				state.Error = err.Error()
				if state.Attempts >= pushMaxTries {
					state.NextTry = now + 6*3600 // 放弃一阵子（6h），别一直打
					state.Attempts = 0
				} else {
					state.NextTry = now + int64(state.Attempts)*int64(pushInterval/time.Second)
				}
				hlog.CtxWarnf(ctx, "zjmfcompat: push order=%d action=%s failed (try %d): %v", cand.OrderID, action, state.Attempts, err)
			}
		} else {
			hlog.CtxInfof(ctx, "zjmfcompat: pushed order=%d action=%s status=%s to %s", cand.OrderID, action, cur.Status, cand.URL)
		}
		savePushState(ctx, cand.OrderID, state)
	}
}

type pushRejected struct{ msg string }

func (e *pushRejected) Error() string { return e.msg }

func pushHost(ctx context.Context, cand pushCandidate, h *hostRef, ipd map[string]any, action, status string) error {
	if cand.Type == "finance" {
		return pushFinance(ctx, cand, h, ipd, action, status)
	}
	pub, err := parsePublicKey(cand.PublicKey)
	if err != nil {
		return &pushRejected{msg: "公钥无效: " + err.Error()}
	}
	host := hostPayload(ctx, h)
	if action == "module_terminate" {
		status = "Deleted"
	}
	host["status"], host["domainstatus"] = status, status
	payload, _ := sonic.Marshal(map[string]any{"action": action, "host": host, "host_ip": ipd})
	data, err := encryptChunks(pub, payload)
	if err != nil {
		return &pushRejected{msg: "加密失败: " + err.Error()}
	}
	form := url.Values{"host_id": {cand.HostID}, "data": {data}}
	endpoint := strings.TrimRight(cand.URL, "/") + "/console/v1/upstream/sync"
	client, err := pushClientFor(ctx, cand.URL)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var r struct {
		Status int    `json:"status"`
		Msg    string `json:"msg"`
	}
	if sonic.Unmarshal(body, &r) != nil {
		return fmt.Errorf("下游回了非 JSON: %s", truncate(string(body), 200))
	}
	if r.Status != 200 {
		return &pushRejected{msg: fmt.Sprintf("下游 status=%d msg=%s", r.Status, r.Msg)}
	}
	return nil
}

// ---- 老财务面回推：POST {下游}/api/host/sync（表单 + md5 签名）----

// financeSign 魔方 create_sign：{id, rand_str, token} 按键排序后 json_encode，md5 大写。
// idJSON 传 `20`（整型写法，魔方 v10 上游从库里读出来的 int）或 `"20"`（字符串写法，下游按请求参数重算时的形态）。
func financeSign(idJSON, randStr, token string) string {
	str := `{"id":` + idJSON + `,"rand_str":"` + phpJSONEscape(randStr) + `","token":"` + phpJSONEscape(token) + `"}`
	sum := md5.Sum([]byte(str))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// phpJSONEscape PHP json_encode 默认会把 / 写成 \/。
func phpJSONEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return strings.ReplaceAll(s, "/", `\/`)
}

func randStr(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// pushFinance 字段照 v10 HostModel::syncDownStreamHost；首次开通结果带 type=create（接收方据此保存 IP）。
// 签名的 id 写法两种都试：先字符串（v10 接收端按请求参数重算，参数一律是字符串），被拒再试整型。
func pushFinance(ctx context.Context, cand pushCandidate, h *hostRef, ipd map[string]any, action, status string) error {
	if cand.Token == "" {
		return &pushRejected{msg: "下游没有报 downstream_token，无法签名"}
	}
	endpoint := strings.TrimRight(cand.URL, "/") + "/api/host/sync"
	client, err := pushClientFor(ctx, cand.URL)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	variants := []string{`"` + phpJSONEscape(cand.HostID) + `"`, cand.HostID}
	var lastErr error
	for i, idJSON := range variants {
		rs := randStr(6)
		form := url.Values{
			"id": {cand.HostID}, "domain": {h.Name}, "username": {""}, "password": {""}, "os": {""}, "os_url": {""},
			"dedicatedip": {str(ipd, "dedicate_ip")}, "assignedips": {str(ipd, "assign_ip")}, "port": {""},
			"suspendreason": {""}, "nextduedate": {strconv.FormatInt(unix(h.ExpiresAt), 10)}, "domainstatus": {status},
			"signature": {financeSign(idJSON, rs, cand.Token)}, "rand_str": {rs},
		}
		if action == "module_create" {
			form.Set("type", "create")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var r struct {
			Status int    `json:"status"`
			Msg    string `json:"msg"`
		}
		if sonic.Unmarshal(body, &r) != nil {
			return fmt.Errorf("下游回了非 JSON: %s", truncate(string(body), 200))
		}
		if r.Status == 200 {
			return nil
		}
		lastErr = &pushRejected{msg: fmt.Sprintf("下游 status=%d msg=%s", r.Status, r.Msg)}
		msg := strings.ToLower(r.Msg)
		if i == 0 && (strings.Contains(msg, "签名") || strings.Contains(msg, "sign")) {
			continue // 换整型 id 的签名再试一次
		}
		break
	}
	return lastErr
}

func savePushState(ctx context.Context, orderID int64, st pushState) {
	raw, _ := sonic.Marshal(st)
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE orders SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{zjmf,pushed}', $2::jsonb, true) WHERE id = $1`, orderID, string(raw)); err != nil {
		hlog.CtxWarnf(ctx, "zjmfcompat: save push state order=%d: %v", orderID, err)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
