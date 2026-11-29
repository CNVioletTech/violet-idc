// 进程外插件参考实现合集（Go，仅标准库）：通知 / 验证码 / 实名 / 开通 四种类型，
// 用 PLUGIN_TYPE 选一种起服务（一个插件服务只能是一种类型）。支付类见 external-plugin-go。
//
//	PLUGIN_TYPE=notification PLUGIN_SECRET=change-me go run .     # 或 captcha / realname / provisioner
//	smart plugin-check http://127.0.0.1:9000 change-me --smoke
//
// 签名校验、信封、nonce 去重与支付示例完全一样；差别只在清单与动词。
package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

var (
	secret     = os.Getenv("PLUGIN_SECRET")
	pluginType = os.Getenv("PLUGIN_TYPE")
)

func manifest() map[string]any {
	base := map[string]any{"contract": 1, "version": "1.0.0", "author": "your-company"}
	switch pluginType {
	case "notification":
		base["name"], base["type"], base["title"] = "fakenotify", "notification", "示例通知渠道"
		base["config_schema"] = []map[string]any{{"key": "api_key", "label": "API Key", "type": "password", "required": true, "secret": true}}
	case "captcha":
		base["name"], base["type"], base["title"] = "fakecaptcha", "captcha", "示例验证码"
		base["capabilities"] = []string{"challenge"} // 服务端出题（不声明就是 widget 模式：前端挂第三方脚本）
	case "realname":
		base["name"], base["type"], base["title"] = "fakerealname", "realname", "示例实名认证"
		base["config_schema"] = []map[string]any{{"key": "app_id", "label": "应用 ID", "type": "text", "required": true}}
	case "provisioner":
		base["name"], base["type"], base["title"] = "fakeprov", "provisioner", "示例开通渠道"
		base["timeouts"] = map[string]int{"provision": 60}
	default:
		log.Fatal("PLUGIN_TYPE 必须是 notification / captcha / realname / provisioner")
	}
	return base
}

// ---- 签名校验（与支付示例相同）----
var (
	nonceMu sync.Mutex
	nonces  = map[string]int64{}
)

func verify(r *http.Request, body []byte) (int, string) {
	if r.Header.Get("X-Smart-Contract") != "1" {
		return 400, "unsupported contract"
	}
	ts, nonce, sig := r.Header.Get("X-Smart-Timestamp"), r.Header.Get("X-Smart-Nonce"), r.Header.Get("X-Smart-Signature")
	t, err := strconv.ParseInt(ts, 10, 64)
	now := time.Now().Unix()
	if err != nil || t < now-300 || t > now+300 {
		return 401, "timestamp out of window"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + r.Method + "." + r.URL.EscapedPath() + "." + nonce + "."))
	mac.Write(body)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(sig)) {
		return 401, "bad signature"
	}
	nonceMu.Lock()
	defer nonceMu.Unlock()
	for n, seen := range nonces {
		if now-seen > 600 {
			delete(nonces, n)
		}
	}
	if nonce == "" || nonces[nonce] != 0 {
		return 401, "nonce replayed"
	}
	nonces[nonce] = now
	return 0, ""
}

type envelope struct {
	Config map[string]string `json:"config"`
	Args   map[string]any    `json:"args"`
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func ok(w http.ResponseWriter, data any) {
	reply(w, 200, map[string]any{"code": 0, "message": "", "data": data})
}
func fail(w http.ResponseWriter, code int, m string) {
	reply(w, 200, map[string]any{"code": code, "message": m})
}
func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// ---- 各类型的动词 ----
var (
	stateMu    sync.Mutex
	challenges = map[string]string{} // 验证码 id → 答案（一次性）
	certs      = map[string]int{}    // 实名 certify_id → 查询次数（第 2 次起返回已通过，模拟异步核验）
	hosts      = map[string]string{} // 开通 instance_no → 状态
)

func handle(w http.ResponseWriter, path string, env envelope) {
	switch path {
	// 通知：真渠道在这里调短信/IM 平台的 API；to 为空就报错，message 会原样显示给运营
	case "/notify/send":
		if str(env.Args, "to") == "" {
			fail(w, 1, "收件人为空")
			return
		}
		log.Printf("notify to=%s subject=%s", str(env.Args, "to"), str(env.Args, "subject"))
		ok(w, nil)
	// 验证码：challenge 模式出一道题；verify 必须一次性
	case "/captcha/client-config":
		ok(w, map[string]any{"mode": "challenge", "params": map[string]string{}})
	case "/captcha/challenge":
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		id := hex.EncodeToString(b)
		stateMu.Lock()
		challenges[id] = "1234"
		stateMu.Unlock()
		ok(w, map[string]any{"id": id, "kind": "text", "image": "", "prompt": "请输入 1234", "expires_in": 300})
	case "/captcha/verify":
		stateMu.Lock()
		want, found := challenges[str(env.Args, "id")]
		delete(challenges, str(env.Args, "id")) // 一次性：查完即作废
		stateMu.Unlock()
		if !found || want != str(env.Args, "answer") {
			fail(w, 1, "验证码错误")
			return
		}
		ok(w, nil)
	// 实名：init 建单，certify-url 给 H5 地址，query 第二次起返回已通过
	case "/realname/init":
		if env.Config["app_id"] == "" {
			fail(w, 2, "应用 ID 未配置")
			return
		}
		id := "CERT" + strconv.FormatInt(time.Now().UnixNano(), 10)
		stateMu.Lock()
		certs[id] = 0
		stateMu.Unlock()
		ok(w, map[string]any{"certify_id": id})
	case "/realname/certify-url":
		ok(w, map[string]any{"url": "https://fake-realname.invalid/verify/" + str(env.Args, "certify_id")})
	case "/realname/query":
		id := str(env.Args, "certify_id")
		stateMu.Lock()
		n, found := certs[id]
		certs[id] = n + 1
		stateMu.Unlock()
		if !found {
			fail(w, 1, "核验单不存在")
			return
		}
		ok(w, map[string]any{"done": n >= 1, "passed": n >= 1, "fail_reason": "", "identity_info": ""})
	// 开通：契约见 docs/provisioner-http-driver.md（这里只实现最小集合，其余动词回非零 code）
	case "/provision":
		no := str(env.Args, "instance_no")
		stateMu.Lock()
		hosts[no] = "running"
		stateMu.Unlock()
		ok(w, map[string]any{"external_id": "vm-" + no, "status": "running", "access_info": map[string]any{"ip": "10.0.0.1"}})
	case "/suspend", "/unsuspend", "/terminate", "/change-plan":
		ok(w, nil)
	case "/status":
		stateMu.Lock()
		st := hosts[str(env.Args, "instance_no")]
		stateMu.Unlock()
		if st == "" {
			st = "unknown"
		}
		ok(w, map[string]any{"status": st})
	default:
		reply(w, 404, map[string]any{"code": 404, "message": "unknown verb " + path})
	}
}

func main() {
	if secret == "" {
		log.Fatal("PLUGIN_SECRET 未设置")
	}
	mf := manifest()
	port := os.Getenv("PLUGIN_PORT")
	if port == "" {
		port = "9000"
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if st, msg := verify(r, body); st != 0 {
			reply(w, st, map[string]any{"code": st, "message": msg})
			return
		}
		switch r.URL.Path {
		case "/manifest":
			ok(w, mf)
		case "/health":
			reply(w, 200, map[string]any{"ok": true})
		default:
			var env envelope
			if len(body) > 0 {
				_ = json.Unmarshal(body, &env)
			}
			// 开通驱动契约的入参是扁平的（不带 config/args 信封）；这里两种都认
			if env.Args == nil {
				_ = json.Unmarshal(body, &env.Args)
			}
			handle(w, r.URL.Path, env)
		}
	})
	log.Printf("外部插件示例(%s)监听 :%s", pluginType, port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
