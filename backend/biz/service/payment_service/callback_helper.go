package payment_service

import (
	"net/http"
	"net/url"

	"Printf/backend_template/pkg/plugin"
)

// pluginCallback 把网关回调原始数据装进插件通用容器。
// 支付宝用 form(values)，微信用 header + body。
func pluginCallback(values url.Values, header http.Header, body []byte) plugin.CallbackData {
	cb := plugin.CallbackData{Body: body}
	if values != nil {
		cb.Form = map[string][]string(values)
	}
	if header != nil {
		cb.Header = map[string][]string(header)
	}
	return cb
}
