package utils

import (
	"bytes"

	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
)

// Outcome 从一份已经写出的统一响应体里读出的成败。
type Outcome struct {
	// Parsed 响应体是 JSON 对象。false 时其余字段都是零值，由调用方按 HTTP 状态码 / 内容类型自己判断
	// （例如证书下载回的是 zip，不是 JSON）。
	Parsed  bool
	OK      bool
	Code    int
	Message string
}

// BodyOutcome 判断一次请求在业务上成没成功。日志、审计中间件都应走这里，不要自己比 code。
//
// 以 success 字段为准：各模块有自己的成功码（服务实例 60500、资产 60600……），
// 按 code == 10000 判断会把这些成功都记成失败。没有 success 字段的响应
// （hz 生成的 {code,msg} 之类）退回 code.IsSuccess；code 不是数字时按没有处理。
func BodyOutcome(body []byte) Outcome {
	body = bytes.TrimLeft(body, " \t\r\n")
	if len(body) == 0 || body[0] != '{' {
		return Outcome{}
	}
	var r struct {
		Code    any    `json:"code"`
		Success *bool  `json:"success"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := sonic.Unmarshal(body, &r); err != nil {
		return Outcome{}
	}
	out := Outcome{Parsed: true, Message: r.Message}
	if out.Message == "" {
		out.Message = r.Msg
	}
	if n, ok := r.Code.(float64); ok && n == float64(int(n)) {
		out.Code = int(n)
	}
	if r.Success != nil {
		out.OK = *r.Success
	} else {
		out.OK = code.IsSuccess(out.Code)
	}
	return out
}
