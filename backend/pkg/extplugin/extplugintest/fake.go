// Package extplugintest 一个符合契约的假支付插件服务，给单测、plugin-check 与文档示例用。
// 行为：校验 v2 签名与契约头、±300s 时间窗、nonce 去重；/manifest /health；
// /payment/create 返回付款指引与一个假 pay_url；/payment/verify-callback 认
// body 里的 {"out_trade_no","total_amount","paid"}；/payment/query 查内存里的单。
package extplugintest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"time"
)

// Manifest 假插件的清单，测试里可改后再起服务。
func Manifest() map[string]any {
	return map[string]any{
		"contract": 1, "name": "fakepay", "type": "payment", "title": "假支付（测试）", "version": "1.0.0",
		"author": "smart", "description": "extplugintest 假支付网关",
		"config_schema": []map[string]any{
			{"key": "merchant_id", "label": "商户号", "type": "text", "required": true},
			{"key": "api_key", "label": "API Key", "type": "password", "required": true, "secret": true},
		},
		"capabilities": []string{"refund", "query"},
		"timeouts":     map[string]int{"payment/create": 20},
	}
}

// Server 假插件。
type Server struct {
	Secret   string
	Manifest map[string]any
	// Calls 记录收到的动词与解析后的请求体，测试断言用。
	Calls []Call

	mu     sync.Mutex
	nonces map[string]int64
	orders map[string]map[string]any
}

// Call 一次收到的请求。
type Call struct {
	Path string
	Body map[string]any
}

// New 起一个 httptest 服务。
func New(secret string) (*Server, *httptest.Server) {
	s := &Server{Secret: secret, Manifest: Manifest(), nonces: map[string]int64{}, orders: map[string]map[string]any{}}
	return s, httptest.NewServer(s)
}

func (s *Server) verify(r *http.Request, body []byte) (int, string) {
	if r.Header.Get("X-Smart-Contract") != "1" {
		return 400, "unsupported contract"
	}
	ts, nonce, sig := r.Header.Get("X-Smart-Timestamp"), r.Header.Get("X-Smart-Nonce"), r.Header.Get("X-Smart-Signature")
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || t < time.Now().Unix()-300 || t > time.Now().Unix()+300 {
		return 401, "timestamp out of window"
	}
	mac := hmac.New(sha256.New, []byte(s.Secret))
	mac.Write([]byte(ts + "." + r.Method + "." + r.URL.EscapedPath() + "." + nonce + "."))
	mac.Write(body)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(sig)) {
		return 401, "bad signature"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	for n, seen := range s.nonces {
		if now-seen > 600 {
			delete(s.nonces, n)
		}
	}
	if _, dup := s.nonces[nonce]; dup || nonce == "" {
		return 401, "nonce replayed"
	}
	s.nonces[nonce] = now
	return 0, ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, 200, map[string]any{"code": 0, "message": "", "data": data})
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, 200, map[string]any{"code": code, "message": msg})
}

// ServeHTTP 路由。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if st, msg := s.verify(r, body); st != 0 {
		writeJSON(w, st, map[string]any{"code": st, "message": msg})
		return
	}
	var env struct {
		Config map[string]string `json:"config"`
		Args   map[string]any    `json:"args"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &env)
	}
	s.mu.Lock()
	s.Calls = append(s.Calls, Call{Path: r.URL.Path, Body: env.Args})
	s.mu.Unlock()
	switch r.URL.Path {
	case "/manifest":
		ok(w, s.Manifest)
	case "/health":
		writeJSON(w, 200, map[string]any{"ok": true})
	case "/payment/create":
		no, _ := env.Args["out_trade_no"].(string)
		amt, _ := env.Args["amount"].(string)
		if no == "" || amt == "" {
			fail(w, 1, "out_trade_no / amount 必填")
			return
		}
		if env.Config["merchant_id"] == "" {
			fail(w, 2, "商户号未配置")
			return
		}
		s.mu.Lock()
		s.orders[no] = map[string]any{"amount": amt, "paid": false}
		s.mu.Unlock()
		ok(w, map[string]any{"pay_url": "https://fakepay.invalid/pay/" + no, "qr_content": "fakepay:" + no,
			"charged_amount": amt, "charged_currency": env.Args["currency"], "instructions": "假网关：模拟付款即可", "manual": false})
	case "/payment/verify-callback":
		raw, _ := base64.StdEncoding.DecodeString(func() string { v, _ := env.Args["body_base64"].(string); return v }())
		var cb struct {
			OutTradeNo  string `json:"out_trade_no"`
			TotalAmount string `json:"total_amount"`
			Paid        bool   `json:"paid"`
			Sign        string `json:"sign"`
		}
		_ = json.Unmarshal(raw, &cb)
		// 网关回调的验签：假网关用 sha256(out_trade_no + secret)
		want := sha256.Sum256([]byte(cb.OutTradeNo + s.Secret))
		if cb.Sign != hex.EncodeToString(want[:]) {
			fail(w, 3, "回调验签失败")
			return
		}
		s.mu.Lock()
		if o := s.orders[cb.OutTradeNo]; o != nil {
			o["paid"] = cb.Paid
		}
		s.mu.Unlock()
		ok(w, map[string]any{"paid": cb.Paid, "out_trade_no": cb.OutTradeNo, "gateway_trade_no": "FK" + cb.OutTradeNo, "total_amount": cb.TotalAmount})
	case "/payment/query":
		no, _ := env.Args["out_trade_no"].(string)
		s.mu.Lock()
		o := s.orders[no]
		s.mu.Unlock()
		if o == nil {
			ok(w, map[string]any{"paid": false})
			return
		}
		ok(w, map[string]any{"paid": o["paid"], "gateway_trade_no": "FK" + no, "total_amount": o["amount"]})
	case "/payment/refund":
		no, _ := env.Args["refund_no"].(string)
		ok(w, map[string]any{"gateway_refund_no": "RF" + no})
	default:
		writeJSON(w, 404, map[string]any{"code": 404, "message": "unknown verb " + r.URL.Path})
	}
}

// CallbackBody 生成一条假网关回调（给 VerifyCallback 用）。
func (s *Server) CallbackBody(outTradeNo, amount string, paid bool) []byte {
	sum := sha256.Sum256([]byte(outTradeNo + s.Secret))
	b, _ := json.Marshal(map[string]any{"out_trade_no": outTradeNo, "total_amount": amount, "paid": paid, "sign": hex.EncodeToString(sum[:])})
	return b
}
