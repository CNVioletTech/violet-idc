package middleware

// 开放 API（代理商供货、客户访问密钥）是商业版功能，鉴权中间件在 api_key_auth.go（社区版构建里没有）。
// 上下文键留在这里：下单 / 付款链路要据此判断「这一单是不是开放 API 下的」，社区版里恒为否。

// 上下文键：供调用日志与下单风控读取当前密钥。
const (
	CtxKeyApiKeyID   = "open_api_key_id"
	CtxKeyApiKeyCode = "open_api_key_code"
)
