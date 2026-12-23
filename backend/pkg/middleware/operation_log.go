package middleware

import (
	"context"
	"net/netip"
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
		route := getRoute(c)
		rules := newLogRules(route, string(c.URI().RequestURI()), maskSensitive)
		var reqBodyAny, reqQueryAny types.ANY
		if len(reqBodyBytes) > 0 {
			reqBodyAny = types.ANY(rules.body(reqBodyBytes, reqContentType))
		}
		if q := rules.query(queryValues(c)); q != nil {
			reqQueryAny = types.ANY(q)
		}
		reqAny := mergeRequestAny(reqBodyAny, reqQueryAny)

		c.Next(ctx)

		var respBodyAny types.ANY
		if body := c.Response.Body(); len(body) > 0 {
			respBodyAny = types.ANY(rules.response(body, string(c.Response.Header.ContentType())))
		}

		logEntity := &entity.Log{
			RequestId: requestid.Get(c),
			UserId:    zeronull.Int8(utils.CurrentUserID(c)),
			AdminId:   zeronull.Int8(utils.CurrentAdminID(c)),
			Ip:        parseClientIP(c.ClientIP()),
			Method:    strings.ToUpper(string(c.Method())),
			Route:     maskEntryPath(route), // 没匹配上路由的地址会原样记下，后台入口地址里带着入口码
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

func queryValues(c *app.RequestContext) map[string][]string {
	values := make(map[string][]string, 8)
	c.VisitAllQueryArgs(func(key, value []byte) {
		k := string(key)
		values[k] = append(values[k], string(value))
	})
	return values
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
			headers[k] = []string{logMasked}
			continue
		}
		for i, v := range headers[k] { // Referer 里会带后台入口地址
			headers[k][i] = maskEntryPath(v)
		}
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

// identifierKeys 以 key 结尾、但装的是标识而不是密钥的字段（去掉分隔符、小写）。
var identifierKeys = map[string]bool{
	"key":         true, // 单独叫 key 的要看值，见 isSensitivePair
	"templatekey": true, "solutionkey": true, "linekey": true, "productlinekey": true, "configkey": true,
	"blockkey": true, "upstreamkey": true, "endpointkey": true, "metrickey": true, "groupkey": true,
	"idempotencykey": true, "sortkey": true, "menukey": true, "rowkey": true, "publickey": true,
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
	// private_key / api_v3_key / captcha_key …：以 key 结尾的默认当密钥，标识类的在 identifierKeys 里放行
	if strings.Contains(normalized, "privatekey") || (strings.HasSuffix(normalized, "key") && !identifierKeys[normalized]) {
		return true
	}
	// 域名转移码、授权编号、后台入口码（X-Admin-Entry）、OAuth 换票用的一次性码
	for _, k := range []string{"authcode", "oauthcode", "codeverifier", "licenseid", "adminentry"} {
		if strings.Contains(normalized, k) {
			return true
		}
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
