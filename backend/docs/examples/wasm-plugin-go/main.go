//go:build wasip1

// WASM 支付插件参考实现。编译：
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o fakepay.wasm .
//	smart plugin-check fakepay.wasm --smoke --config merchant_id=m1
//
// 这是一个"假网关"：/payment/create 不出网，直接返回假的付款链接；
// 配置里填了 gateway_url 时会通过宿主 HTTP 去调它（域名要在清单 host_allow 里）。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"Printf/backend_template/sdk/wasm/go/smartplugin"
)

func init() {
	smartplugin.SetManifest(map[string]any{
		"contract":    1,
		"name":        "fakepay_wasm",
		"type":        "payment",
		"title":       "示例支付网关（WASM）",
		"version":     "1.0.0",
		"author":      "your-company",
		"description": "WASM 插件参考实现",
		"config_schema": []map[string]any{
			{"key": "merchant_id", "label": "商户号", "type": "text", "required": true},
			{"key": "api_key", "label": "API Key", "type": "password", "required": true, "secret": true},
			{"key": "gateway_url", "label": "网关地址（可选）", "type": "text", "help": "填了就真的去调；域名须在 host_allow 里"},
		},
		"capabilities": []string{"refund", "query"},
		"host_allow":   []string{"gateway.example.com", ".fakepay.invalid"},
	})

	smartplugin.Handle("payment/create", func(env smartplugin.Envelope) (any, error) {
		var a struct {
			OutTradeNo string `json:"out_trade_no"`
			Amount     string `json:"amount"`
			Currency   string `json:"currency"`
			Subject    string `json:"subject"`
		}
		if err := env.Bind(&a); err != nil {
			return nil, err
		}
		if a.OutTradeNo == "" || a.Amount == "" {
			return nil, errors.New("out_trade_no / amount 必填")
		}
		if env.Config["merchant_id"] == "" {
			return nil, errors.New("商户号未配置")
		}
		if gw := env.Config["gateway_url"]; gw != "" {
			body, _ := json.Marshal(map[string]any{"merchant": env.Config["merchant_id"], "order": a.OutTradeNo, "amount": a.Amount})
			resp, err := smartplugin.HTTP(smartplugin.HTTPRequest{Method: "POST", URL: strings.TrimRight(gw, "/") + "/create",
				Headers: map[string]string{"Content-Type": "application/json", "X-Api-Key": env.Config["api_key"]}, Body: body})
			if err != nil {
				return nil, err
			}
			if resp.Status != 200 {
				return nil, errors.New("网关返回 HTTP " + itoa(resp.Status))
			}
			var r struct {
				PayURL string `json:"pay_url"`
			}
			_ = json.Unmarshal(resp.Body, &r)
			_ = smartplugin.KVSet("order:"+a.OutTradeNo, `{"amount":"`+a.Amount+`","paid":false}`, 86400)
			return map[string]any{"pay_url": r.PayURL, "charged_amount": a.Amount, "charged_currency": a.Currency}, nil
		}
		_ = smartplugin.KVSet("order:"+a.OutTradeNo, `{"amount":"`+a.Amount+`","paid":false}`, 86400)
		smartplugin.Log("info", "create payment "+a.OutTradeNo)
		return map[string]any{
			"pay_url": "https://pay.fakepay.invalid/" + a.OutTradeNo, "qr_content": "fakepay:" + a.OutTradeNo,
			"charged_amount": a.Amount, "charged_currency": a.Currency, "manual": false,
		}, nil
	})

	smartplugin.Handle("payment/verify-callback", func(env smartplugin.Envelope) (any, error) {
		var a struct {
			BodyBase64 string `json:"body_base64"`
		}
		_ = env.Bind(&a)
		raw := decodeB64(a.BodyBase64)
		var cb struct {
			OutTradeNo  string `json:"out_trade_no"`
			TotalAmount string `json:"total_amount"`
			Paid        bool   `json:"paid"`
			Sign        string `json:"sign"`
		}
		_ = json.Unmarshal(raw, &cb)
		// 假网关的验签：sha256(out_trade_no + api_key)。真网关换成它的验签方式。
		want := sha256.Sum256([]byte(cb.OutTradeNo + env.Config["api_key"]))
		if cb.Sign != hex.EncodeToString(want[:]) {
			return nil, errors.New("回调验签失败")
		}
		if cb.Paid {
			_ = smartplugin.KVSet("order:"+cb.OutTradeNo, `{"amount":"`+cb.TotalAmount+`","paid":true}`, 86400)
		}
		return map[string]any{"paid": cb.Paid, "out_trade_no": cb.OutTradeNo, "gateway_trade_no": "FK" + cb.OutTradeNo, "total_amount": cb.TotalAmount}, nil
	})

	smartplugin.Handle("payment/query", func(env smartplugin.Envelope) (any, error) {
		var a struct {
			OutTradeNo string `json:"out_trade_no"`
		}
		_ = env.Bind(&a)
		v, ok := smartplugin.KVGet("order:" + a.OutTradeNo)
		if !ok {
			return map[string]any{"paid": false}, nil
		}
		var o struct {
			Amount string `json:"amount"`
			Paid   bool   `json:"paid"`
		}
		_ = json.Unmarshal([]byte(v), &o)
		return map[string]any{"paid": o.Paid, "gateway_trade_no": "FK" + a.OutTradeNo, "total_amount": o.Amount}, nil
	})

	smartplugin.Handle("payment/refund", func(env smartplugin.Envelope) (any, error) {
		var a struct {
			RefundNo string `json:"refund_no"`
		}
		_ = env.Bind(&a)
		return map[string]any{"gateway_refund_no": "RF" + a.RefundNo}, nil
	})
}

func main() {}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func decodeB64(s string) []byte {
	const tbl = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out []byte
	var buf, bits uint
	for _, c := range s {
		i := strings.IndexRune(tbl, c)
		if i < 0 {
			continue
		}
		buf = buf<<6 | uint(i)
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(buf>>bits))
		}
	}
	return out
}
