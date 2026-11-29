package middleware

import (
	"context"
	"net/netip"
	"net/url"
	"strings"
	"sync"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/requestid"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func DBLog() app.HandlerFunc {
	var (
		logRepo repo.LogRepo
		once    sync.Once
	)

	return func(ctx context.Context, c *app.RequestContext) {
		cfg := globals.Cfg
		if cfg == nil || !cfg.Observability.DBLog.Enabled {
			c.Next(ctx)
			return
		}
		once.Do(func() {
			logRepo = repo.NewLogRepo()
		})

		maskSensitive := cfg.Observability.DBLog.MaskSensitive

		reqHeaders := extractHeaders(c)
		if maskSensitive {
			maskHeaders(reqHeaders)
		}
		reqContentType := string(c.GetHeader("Content-Type"))
		reqBodyBytes := c.Request.Body()
		if len(reqBodyBytes) == 0 {
			reqBodyBytes = c.GetRawData()
		}
		reqBodyAny := bodyToAny(reqBodyBytes, reqContentType, maskSensitive)
		reqQueryAny := queryToAny(c, maskSensitive)
		reqAny := mergeRequestAny(reqBodyAny, reqQueryAny)

		c.Next(ctx)

		respContentType := string(c.Response.Header.ContentType())
		respBodyAny := bodyToAny(c.Response.Body(), respContentType, maskSensitive)
		if respBodyAny != nil {
			normalized := normalizeEmbeddedJSONFields(any(respBodyAny))
			if maskSensitive {
				normalized = maskAny(normalized)
			}
			respBodyAny = types.ANY(normalized)
		}

		logEntity := &entity.Log{
			RequestId: requestid.Get(c),
			UserId:    zeronull.Int8(utils.CurrentUserID(c)),
			AdminId:   zeronull.Int8(utils.CurrentAdminID(c)),
			Ip:        parseClientIP(c.ClientIP()),
			Method:    strings.ToUpper(string(c.Method())),
			Route:     getRoute(c),
			Headers:   types.ANY(reqHeaders),
			Request:   reqAny,
			Response:  respBodyAny,
		}

		_ = logRepo.Create(ctx, logEntity)
	}
}

func getRoute(c *app.RequestContext) string {
	route := string(c.FullPath())
	if route != "" {
		return route
	}
	return string(c.Path())
}

func parseClientIP(ipStr string) netip.Addr {
	ip, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err == nil && ip.IsValid() {
		return ip
	}
	return netip.IPv4Unspecified()
}

func queryToAny(c *app.RequestContext, maskSensitive bool) types.ANY {
	if c == nil {
		return types.ANY(nil)
	}
	values := make(map[string][]string, 8)
	c.VisitAllQueryArgs(func(key, value []byte) {
		k := string(key)
		values[k] = append(values[k], string(value))
	})
	if len(values) == 0 {
		return types.ANY(nil)
	}

	out := make(map[string]any, len(values))
	for k, vs := range values {
		if maskSensitive && isSensitiveKey(k) {
			out[k] = "***"
			continue
		}
		if len(vs) == 1 {
			out[k] = vs[0]
			continue
		}
		arr := make([]any, 0, len(vs))
		for _, v := range vs {
			arr = append(arr, v)
		}
		out[k] = arr
	}
	return types.ANY(out)
}

func mergeRequestAny(bodyAny types.ANY, queryAny types.ANY) types.ANY {
	out := make(map[string]any, 2)
	if bodyAny != nil {
		out["body"] = any(bodyAny)
	}
	if queryAny != nil {
		out["query"] = any(queryAny)
	}
	if len(out) == 0 {
		return types.ANY(map[string]any{})
	}
	return types.ANY(out)
}

func extractHeaders(c *app.RequestContext) map[string][]string {
	headers := make(map[string][]string, 16)
	c.Request.Header.VisitAll(func(key, value []byte) {
		k := string(key)
		headers[k] = append(headers[k], string(value))
	})
	return headers
}

func maskHeaders(headers map[string][]string) {
	for k := range headers {
		if isSensitiveKey(k) {
			headers[k] = []string{"***"}
		}
	}
}

func bodyToAny(body []byte, contentType string, maskSensitive bool) types.ANY {
	if len(body) == 0 {
		return types.ANY(nil)
	}

	contentType = strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	switch {
	case strings.HasPrefix(contentType, "multipart/form-data"):
		return types.ANY(map[string]any{"multipart": true})
	case strings.HasPrefix(contentType, "application/x-www-form-urlencoded"):
		values, err := url.ParseQuery(string(body))
		if err != nil {
			break
		}
		m := make(map[string]any, len(values))
		for k, vs := range values {
			if maskSensitive && isSensitiveKey(k) {
				m[k] = "***"
				continue
			}
			if len(vs) == 1 {
				m[k] = vs[0]
				continue
			}
			arr := make([]any, 0, len(vs))
			for _, v := range vs {
				arr = append(arr, v)
			}
			m[k] = arr
		}
		return types.ANY(m)
	}

	var v any
	if isLikelyJSON(contentType) && sonic.Unmarshal(body, &v) == nil {
		if maskSensitive {
			v = maskAny(v)
		}
		return types.ANY(v)
	}

	if sonic.Unmarshal(body, &v) == nil {
		if maskSensitive {
			v = maskAny(v)
		}
		return types.ANY(v)
	}

	return types.ANY(map[string]any{"raw": string(body)})
}

func isLikelyJSON(contentType string) bool {
	if strings.HasSuffix(contentType, "+json") {
		return true
	}
	return contentType == "application/json" || contentType == "text/json"
}

func maskAny(v any) any {
	switch vv := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(vv))
		for k, child := range vv {
			if isSensitiveKey(k) {
				out[k] = "***"
				continue
			}
			out[k] = maskAny(child)
		}
		return out
	case []any:
		out := make([]any, 0, len(vv))
		for _, child := range vv {
			out = append(out, maskAny(child))
		}
		return out
	default:
		return v
	}
}

func normalizeEmbeddedJSONFields(v any) any {
	return normalizeEmbeddedJSONFieldsWithKey("", v)
}

func normalizeEmbeddedJSONFieldsWithKey(key string, v any) any {
	switch vv := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(vv))
		for k, child := range vv {
			out[k] = normalizeEmbeddedJSONFieldsWithKey(k, child)
		}
		return out
	case []any:
		out := make([]any, len(vv))
		for i := range vv {
			out[i] = normalizeEmbeddedJSONFieldsWithKey(key, vv[i])
		}
		return out
	case string:
		if key != "headers" && key != "request" && key != "response" {
			return vv
		}
		str := strings.TrimSpace(vv)
		if str == "" {
			return vv
		}
		var parsed any
		if sonic.Unmarshal([]byte(str), &parsed) == nil {
			return normalizeEmbeddedJSONFieldsWithKey("", parsed)
		}
		return vv
	default:
		return v
	}
}

func isSensitiveKey(key string) bool {
	normalized := strings.ToLower(key)
	normalized = strings.ReplaceAll(normalized, "-", "")
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, " ", "")

	if normalized == "authorization" || normalized == "cookie" || normalized == "setcookie" {
		return true
	}
	if strings.Contains(normalized, "password") || strings.Contains(normalized, "passwd") || strings.Contains(normalized, "pwd") {
		return true
	}
	if strings.Contains(normalized, "token") || strings.Contains(normalized, "secret") {
		return true
	}
	if strings.Contains(normalized, "apikey") || strings.Contains(normalized, "accesskey") {
		return true
	}
	// 个人敏感信息（PII）。审计/请求日志的访问面比业务库大得多（运维、日志采集、
	// 备份都能看到），证件号、手机号、银行卡号原样落进去等于把加密存储的字段
	// 又以明文复制了一份，还绕开了业务侧的调证审计。
	for _, k := range []string{
		"idcard",   // id_card / idCard / idcard
		"certno",   // cert_no
		"realname", // real_name
		"bankcard", // bank_card
		"cardno",   // card_no / bank_card_no
		"phone",
		"mobile",
	} {
		if strings.Contains(normalized, k) {
			return true
		}
	}
	return false
}
