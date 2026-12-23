package middleware

import (
	"net/url"
	"regexp"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// 日志打码的规则都在这里，操作日志（operation_records）和请求日志（log 表）共用，读老日志时也用同一套。
//
// 三层，前两层不受「打码开关」影响：
//  1. 按接口认：入口码、授权、系统配置值这些字段在自己的接口里必是密钥；插件和接入点的 config
//     按插件清单的 Secret 标记打码，清单里没有的键、认不出是哪个插件的，一律打码。
//  2. 正文解析不了（不是 JSON / 表单）：只记长度，不记原文。
//  3. 按字段名猜（isSensitiveKey）：兜底，由 MASK_SENSITIVE 开关控制。
//
// 新加会收密钥的接口时，字段名猜不中的要登记进 moduleSecrets。

const logMasked = "***"

// moduleSecrets 接口模块（operationModule 取的那一段）→ 必是密钥的字段（小写）。
var moduleSecrets = map[string][]string{
	"entry-code":           {"code", "path"},
	"license":              {"license_id", "token"},
	"config":               {"value"}, // 系统配置：什么都可能往里放，只记改了哪个键
	"external-plugins":     {"secret"},
	"notification-configs": {"metadata"}, // 渠道配置整段是一串 JSON
}

type logRules struct {
	fields map[string]bool // 这个接口里必是密钥的字段（小写）
	plugin bool            // 插件 / 接入点接口：config 按清单打码
	open   map[string]bool // 清单里声明了、又不是密钥的键；空 = 不认识这个插件
	guess  bool            // 再按字段名猜一遍
}

// newLogRules route 是路由模板，uri 是实际地址（插件名在路径里）。
func newLogRules(route, uri string, guess bool) logRules {
	r := logRules{fields: map[string]bool{}, guess: guess}
	module := operationModule(operationTarget(route))
	for _, f := range moduleSecrets[module] {
		r.fields[f] = true
	}
	switch module {
	case "plugins":
		r.plugin = true
		path, _, _ := strings.Cut(uri, "?")
		if _, rest, ok := strings.Cut(path, "/plugins/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			r.usePlugin(name)
		}
	case "provisioner-endpoints":
		r.plugin = true // 插件名在正文的 plugin_name 里，见 body
	}
	return r
}

func (r *logRules) usePlugin(name string) {
	p, ok := plugin.Get(name)
	if !ok {
		return
	}
	r.open = map[string]bool{}
	for _, f := range p.Manifest().ConfigSchema {
		if f.Secret || f.Type == plugin.FieldPassword {
			r.fields[strings.ToLower(f.Key)] = true // 密钥没包在 config 里（放错层、放在网址上）也要认得
		} else {
			r.open[f.Key] = true
		}
	}
}

// body 请求正文打码。返回 nil 表示没有正文。
func (r logRules) body(raw []byte, contentType string) any {
	v, ok := parseLogBody(raw, contentType)
	if !ok {
		return unparsed(len(raw))
	}
	return r.requestValue(v)
}

func (r logRules) requestValue(v any) any {
	if m, ok := v.(map[string]any); ok && r.plugin && r.open == nil {
		for k, name := range m {
			if s, isStr := name.(string); isStr && strings.EqualFold(k, "plugin_name") {
				r.usePlugin(s)
			}
		}
	}
	return r.mask(v)
}

// response 响应正文打码。最外层的 code 是业务码，不是入口码。
func (r logRules) response(raw []byte, contentType string) any {
	v, ok := parseLogBody(raw, contentType)
	if !ok {
		return unparsed(len(raw))
	}
	v = normalizeEmbeddedJSONFields(v)
	out := r.mask(v)
	if src, isMap := v.(map[string]any); isMap {
		if bizCode, isNum := src["code"].(float64); isNum {
			out.(map[string]any)["code"] = bizCode
		}
	}
	return out
}

// query 网址参数打码。
func (r logRules) query(values map[string][]string) map[string]any {
	if len(values) == 0 {
		return nil
	}
	return r.mask(pairsToAny(values)).(map[string]any)
}

// uri 整条网址打码；参数解析不了时只留路径。
func (r logRules) uri(raw string) string {
	path, rawQuery, ok := strings.Cut(raw, "?")
	if !ok {
		return raw
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return path
	}
	masked := r.query(values)
	for k := range values {
		if masked[k] == logMasked {
			values[k] = []string{logMasked}
		}
	}
	if encoded := values.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

func (r logRules) mask(v any) any {
	switch vv := v.(type) {
	case map[string]any:
		hideValue := r.guess && namesSecret(vv)
		out := make(map[string]any, len(vv))
		for k, child := range vv {
			low := strings.ToLower(k)
			switch {
			case r.fields[low], hideValue && low == "value", r.guess && isSensitivePair(k, child):
				out[k] = logMasked
			case r.plugin && low == "config":
				out[k] = r.maskPluginConfig(child)
			default:
				out[k] = r.mask(child)
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(vv))
		for _, child := range vv {
			out = append(out, r.mask(child))
		}
		return out
	default:
		return v
	}
}

// maskPluginConfig 只留清单里声明了、又没标密钥的键；其余键名照记，值打码。
func (r logRules) maskPluginConfig(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		if v == nil {
			return nil
		}
		return logMasked
	}
	out := make(map[string]any, len(m))
	for k, child := range m {
		if r.open[k] && !(r.guess && isSensitiveKey(k)) {
			out[k] = r.mask(child)
		} else {
			out[k] = logMasked
		}
	}
	return out
}

// parseLogBody 把正文解析成 JSON 对象 / 数组或表单；解析不了返回 false。
func parseLogBody(raw []byte, contentType string) (any, bool) {
	contentType = strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	if contentType == "multipart/form-data" {
		return map[string]any{"multipart": true}, true
	}
	if contentType == "application/x-www-form-urlencoded" {
		values, err := url.ParseQuery(string(raw))
		if err != nil || !strings.Contains(string(raw), "=") {
			return nil, false
		}
		m := pairsToAny(values)
		return m, plausibleKeys(m)
	}
	var v any
	if sonic.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	switch v.(type) {
	case map[string]any, []any:
		return v, true
	}
	return nil, false // 光秃秃一个字符串 / 数字：看不出是什么，按解析不了处理
}

// plausibleKeys 键名像不像字段名。JSON 被当成表单提交时，整段正文会变成一个「键名」。
func plausibleKeys(m map[string]any) bool {
	for k := range m {
		if len(k) > 128 || strings.ContainsAny(k, "{}\"\r\n") {
			return false
		}
	}
	return true
}

func pairsToAny(values map[string][]string) map[string]any {
	out := make(map[string]any, len(values))
	for k, vs := range values {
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
	return out
}

func unparsed(size int) map[string]any {
	return map[string]any{"unparsed": true, "size": size}
}

// configNameRe 像配置项名字的值：site.title、currency.base、epay_enabled。
var configNameRe = regexp.MustCompile(`^[a-z]{1,24}([._-][a-z]{1,24})*$`)

// isSensitivePair 在 isSensitiveKey 之外多认一种：单独叫 key 的字段，有的是配置项的名字，
// 有的就是密钥本身（易支付、企业微信机器人），值不像名字的按密钥处理。
func isSensitivePair(key string, v any) bool {
	if !strings.EqualFold(key, "key") {
		return isSensitiveKey(key)
	}
	switch vv := v.(type) {
	case nil, map[string]any, []any:
		return false
	case string:
		return !configNameRe.MatchString(vv)
	default:
		return true
	}
}

// namesSecret {"key":"smtp.password","value":"…"} 这种成对写法，名字像密钥时 value 要打码。
func namesSecret(m map[string]any) bool {
	for k, v := range m {
		switch strings.ToLower(k) {
		case "key", "name", "code", "field":
			if s, ok := v.(string); ok && isSensitiveKey(strings.ReplaceAll(s, ".", "")) {
				return true
			}
		}
	}
	return false
}

// entryPathRe 后台入口地址里的入口码。
var entryPathRe = regexp.MustCompile(`(/console/e/)[^/?#\s"]+`)

func maskEntryPath(s string) string {
	return entryPathRe.ReplaceAllString(s, "${1}"+logMasked)
}

// MaskStoredOperation 把库里一条操作日志的网址和参数按现在的规则再打一遍码。
// 老版本写进去的行可能带着明文，查日志的接口要先过这一道再给出去。
func MaskStoredOperation(route, uri, params string) (maskedURI, maskedParams string) {
	guess := globals.Cfg == nil || globals.Cfg.Observability.OperationLog.MaskSensitive
	r := newLogRules(route, uri, guess)
	maskedURI = r.uri(uri)
	if params == "" {
		return maskedURI, ""
	}
	var fields map[string]any
	if sonic.UnmarshalString(params, &fields) != nil {
		return maskedURI, marshalCompact(unparsed(len(params)))
	}
	for k, v := range fields {
		switch k {
		case "body":
			fields[k] = r.storedBody(v)
		case "query":
			fields[k] = r.mask(v)
		}
	}
	return maskedURI, marshalCompact(fields)
}

// storedBody 老版本把解析不了的正文原样放在 raw 里，或者拆成一个大「键名」。
func (r logRules) storedBody(v any) any {
	switch vv := v.(type) {
	case map[string]any:
		if raw, ok := vv["raw"].(string); ok && len(vv) == 1 {
			return unparsed(len(raw))
		}
		if !plausibleKeys(vv) {
			return unparsed(len(marshalCompact(vv)))
		}
	case []any, nil:
	default:
		return unparsed(len(marshalCompact(vv)))
	}
	return r.requestValue(v)
}
