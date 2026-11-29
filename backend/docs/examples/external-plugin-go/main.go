// 进程外支付插件参考实现（只用标准库，可直接复制出去当起点）。
//
//	PLUGIN_SECRET=与后台填的相同的密钥 PLUGIN_PORT=9000 go run .
//	smart plugin-check http://127.0.0.1:9000 <密钥> --smoke --config merchant_id=m1
//
// 契约见 docs/external-plugin-contract.md。这里实现的是一个"假网关"：
// /payment/create 返回一个假的付款链接；/payment/verify-callback 认自己签过的回调。
// 换成真网关时只改 handlePaymentCreate / handleVerifyCallback 两处。
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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

var secret = os.Getenv("PLUGIN_SECRET")

// manifest 插件自述。name 要与门户插件市场里的 slug 一致。
var manifest = map[string]any{
	"contract":    1,
	"name":        "fakepay",
	"type":        "payment",
	"title":       "示例支付网关",
	"version":     "1.0.0",
	"author":      "your-company",
	"description": "进程外插件参考实现",
	"config_schema": []map[string]any{
		{"key": "merchant_id", "label": "商户号", "type": "text", "required": true},
		{"key": "api_key", "label": "API Key", "type": "password", "required": true, "secret": true},
	},
	"capabilities": []string{"refund", "query"},
	"timeouts":     map[string]int{"payment/create": 20},
}

// ---- 签名校验：ts.method.path.nonce.body 的 HMAC-SHA256，±300s，nonce 去重 ----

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

// ---- 信封 ----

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

// ---- 假网关状态 ----

var (
	ordersMu sync.Mutex
	orders   = map[string]map[string]any{}
)

func handlePaymentCreate(w http.ResponseWriter, env envelope) {
	no, _ := env.Args["out_trade_no"].(string)
	amt, _ := env.Args["amount"].(string)
	if no == "" || amt == "" {
		fail(w, 1, "out_trade_no / amount 必填")
		return
	}
	if env.Config["merchant_id"] == "" {
		fail(w, 2, "商户号未配置") // 这句话会原样显示给运营
		return
	}
	ordersMu.Lock()
	orders[no] = map[string]any{"amount": amt, "paid": false}
	ordersMu.Unlock()
	// 真网关：在这里用 env.Config 里的商户号/密钥调网关下单，把返回的支付链接填进 pay_url
	ok(w, map[string]any{
		"pay_url": "https://fakepay.invalid/pay/" + no, "qr_content": "fakepay:" + no,
		"charged_amount": amt, "charged_currency": env.Args["currency"],
		"instructions": "", "manual": false,
	})
}

func handleVerifyCallback(w http.ResponseWriter, env envelope) {
	// 主程序把网关回调原样转过来：form / header / body_base64。这里只用 body。
	rawB64, _ := env.Args["body_base64"].(string)
	raw, _ := base64.StdEncoding.DecodeString(rawB64)
	var cb struct {
		OutTradeNo  string `json:"out_trade_no"`
		TotalAmount string `json:"total_amount"`
		Paid        bool   `json:"paid"`
		Sign        string `json:"sign"`
	}
	_ = json.Unmarshal(raw, &cb)
	// 真网关：换成网关的验签（RSA / HMAC）。假网关用 sha256(out_trade_no + secret)。
	want := sha256.Sum256([]byte(cb.OutTradeNo + secret))
	if cb.Sign != hex.EncodeToString(want[:]) {
		fail(w, 3, "回调验签失败")
		return
	}
	ordersMu.Lock()
	if o := orders[cb.OutTradeNo]; o != nil {
		o["paid"] = cb.Paid
	}
	ordersMu.Unlock()
	ok(w, map[string]any{"paid": cb.Paid, "out_trade_no": cb.OutTradeNo, "gateway_trade_no": "FK" + cb.OutTradeNo, "total_amount": cb.TotalAmount})
}

func handleQuery(w http.ResponseWriter, env envelope) {
	no, _ := env.Args["out_trade_no"].(string)
	ordersMu.Lock()
	o := orders[no]
	ordersMu.Unlock()
	if o == nil {
		ok(w, map[string]any{"paid": false})
		return
	}
	ok(w, map[string]any{"paid": o["paid"], "gateway_trade_no": "FK" + no, "total_amount": o["amount"]})
}

func handleRefund(w http.ResponseWriter, env envelope) {
	no, _ := env.Args["refund_no"].(string)
	ok(w, map[string]any{"gateway_refund_no": "RF" + no})
}

func main() {
	if secret == "" {
		log.Fatal("PLUGIN_SECRET 未设置")
	}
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
		var env envelope
		if len(body) > 0 {
			_ = json.Unmarshal(body, &env)
		}
		switch r.URL.Path {
		case "/manifest":
			ok(w, manifest)
		case "/health":
			reply(w, 200, map[string]any{"ok": true})
		case "/payment/create":
			handlePaymentCreate(w, env)
		case "/payment/verify-callback":
			handleVerifyCallback(w, env)
		case "/payment/query":
			handleQuery(w, env)
		case "/payment/refund":
			handleRefund(w, env)
		default:
			reply(w, 404, map[string]any{"code": 404, "message": "unknown verb"})
		}
	})
	log.Printf("外部插件示例监听 :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
