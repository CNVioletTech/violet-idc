package middleware

import (
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

type maskPlugin struct{}

func (maskPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "t_mask", Type: plugin.TypePayment, Title: "t", Version: "0", ConfigSchema: []plugin.ConfigField{
		{Key: "key", Secret: true}, {Key: "pin", Type: plugin.FieldPassword}, {Key: "pid"}, {Key: "base_url"},
	}}
}

func init() { plugin.Register(maskPlugin{}) }

const (
	mtJSON = "application/json; charset=utf-8"
	mtForm = "application/x-www-form-urlencoded"
)

// authz-04：密钥（用例里都以 S3C 开头）不进日志；其余内容照常留下。guess=false 是把打码开关关掉。
func TestLogRules_Body(t *testing.T) {
	const plug, plugURI = "/api/v1/admin/plugins/:name/config", "/api/v1/admin/plugins/t_mask/config"
	const ep = "/api/v1/admin/provisioner-endpoints"
	const order = "/api/v1/admin/orders"
	for _, tc := range []struct {
		name, route, uri, contentType, body string
		guess                               bool
		keep                                []string
	}{
		{"插件密钥字段", plug, plugURI, mtJSON, `{"config":{"key":"S3Ca","pin":"S3Cb","pid":"1001","base_url":"https://pay.example.com"}}`, true, []string{`"pid":"1001"`, "https://pay.example.com", `"key"`, `"pin"`}},
		{"开关关了也打", plug, plugURI, mtJSON, `{"config":{"key":"S3Ca","other":"S3Cb","pid":"1001"}}`, false, []string{`"pid":"1001"`, `"other"`}},
		{"大小写变体不认", plug, plugURI, mtJSON, `{"CONFIG":{"KEY":"S3Ca","Pid":"S3Cb"}}`, false, nil},
		{"密钥放错层", plug, plugURI, mtJSON, `{"key":"S3Ca","config":"S3Cb"}`, false, nil},
		{"不认识的插件", plug, "/api/v1/admin/plugins/nope/config", mtJSON, `{"config":{"pid":"S3Ca"}}`, true, []string{`"pid"`}},
		{"接入点按正文里的插件名", ep, ep, mtJSON, `{"plugin_name":"t_mask","title":"一号","config":{"key":"S3Ca","pid":"1001"}}`, false, []string{"一号", `"pid":"1001"`}},
		{"接入点没带插件名", ep + "/:id", ep + "/3", mtJSON, `{"title":"一号","config":{"pid":"S3Ca"}}`, false, []string{"一号"}},
		{"入口码", "/api/v1/admin/entry-code", "/api/v1/admin/entry-code", mtJSON, `{"code":"S3Ca"}`, false, nil},
		{"授权", "/api/v1/admin/license/activate", "", mtJSON, `{"license_id":"S3Ca"}`, false, nil},
		{"系统配置值", "/api/v1/admin/config", "", mtJSON, `{"key":"site.title","value":"S3Ca"}`, true, []string{"site.title"}},
		{"渠道配置", "/api/v1/admin/notification-configs/:id", "", mtJSON, `{"configname":"邮件","metadata":"{\"x\":\"S3Ca\"}"}`, false, []string{"邮件"}},
		{"截断的 JSON", order, order, mtJSON, `{"note":"S3Ca"`, false, []string{`"size":14`}},
		{"纯文本", order, order, "text/plain", `S3Ca`, false, []string{`"size":4`}},
		{"只有一个字符串", order, order, mtJSON, `"S3Ca"`, false, []string{`"size":6`}},
		{"JSON 当表单", order, order, mtForm, `{"note":"S3Ca=="}`, false, []string{`"size":17`}},
		{"纯文本当表单", order, order, mtForm, `S3Ca`, false, []string{`"size":4`}},
		{"表单", order, order, mtForm, `private_key=S3Ca&title=ok`, true, []string{`"title":"ok"`}},
		{"按名字兜底", order, order, mtJSON, `{"a":[{"captcha_key":"S3Ca","auth_code":"S3Cb","apiV3Key":"S3Cc"}],"order_no":"NO1","template_key":"home"}`, true, []string{"NO1", `"template_key":"home"`}},
		{"成对写法", order, order, mtJSON, `{"items":[{"key":"smtp.password","value":"S3Ca"},{"key":"site.name","value":"紫薇"}]}`, true, []string{"smtp.password", "site.name", "紫薇"}},
		{"单独的 key 是密钥", order, order, mtJSON, `{"key":"S3Ca-9f3a"}`, true, nil},
		{"普通业务内容", order, order, mtJSON, `{"username":"zhang","amount":"9.90","reason":"客户要求","key":"billing"}`, true, []string{"zhang", "9.90", "客户要求", `"key":"billing"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := marshalCompact(newLogRules(tc.route, tc.uri, tc.guess).body([]byte(tc.body), tc.contentType))
			if strings.Contains(got, "S3C") {
				t.Errorf("明文进了日志: %s", got)
			}
			for _, k := range tc.keep {
				if !strings.Contains(got, k) {
					t.Errorf("应留下 %s: %s", k, got)
				}
			}
		})
	}
}

// 请求日志（log 表）还记响应、请求头和没匹配上的地址。
func TestLogRules_ResponseHeadersAndPath(t *testing.T) {
	entry := newLogRules("/api/v1/admin/entry-code", "/api/v1/admin/entry-code", false)
	got := marshalCompact(entry.response([]byte(`{"code":10000,"success":true,"data":{"code":"S3Ca","path":"/console/e/S3Ca"}}`), mtJSON))
	if strings.Contains(got, "S3C") || !strings.Contains(got, `"code":10000`) {
		t.Errorf("入口码应打掉、业务码应留下: %s", got)
	}
	list := newLogRules("/api/v1/admin/plugins", "/api/v1/admin/plugins", false)
	if got := marshalCompact(list.response([]byte(`{"code":10000,"data":[{"name":"t_mask","config":{"key":"S3Ca"}}]}`), mtJSON)); strings.Contains(got, "S3C") || !strings.Contains(got, "t_mask") {
		t.Errorf("插件列表的响应: %s", got)
	}
	if got := marshalCompact(list.response([]byte(`<p>S3Ca</p>`), "text/html")); strings.Contains(got, "S3C") {
		t.Errorf("不是 JSON 的响应只记长度: %s", got)
	}

	h := map[string][]string{"X-Admin-Entry": {"S3Ca"}, "Referer": {"https://x.example.com/console/e/S3Ca?a=1"}, "User-Agent": {"Mozilla"}, "Idempotency-Key": {"abc-1"}}
	maskHeaders(h)
	if s := marshalCompact(h); strings.Contains(s, "S3C") || !strings.Contains(s, "Mozilla") || !strings.Contains(s, "abc-1") {
		t.Errorf("请求头: %s", s)
	}
	if got := maskEntryPath("/console/e/S3Ca/login"); got != "/console/e/***/login" {
		t.Errorf("后台入口地址: %s", got)
	}
}

func TestLogRules_URI(t *testing.T) {
	r := newLogRules("/api/v1/admin/plugins/:name/config", "/api/v1/admin/plugins/t_mask/config?key=S3Ca", false)
	for in, want := range map[string]string{
		"/a/b":                "/a/b",
		"/a?page=2":           "/a?page=2",
		"/a?key=S3Ca&page=2":  "/a?key=%2A%2A%2A&page=2",
		"/a?page=2&x=S3C%ZZa": "/a",
	} {
		if got := r.uri(in); got != want {
			t.Errorf("uri(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskStoredOperation(t *testing.T) {
	const plug, uri = "/api/v1/admin/plugins/:name/config", "/api/v1/admin/plugins/t_mask/config"
	for _, tc := range []struct{ name, params, keep string }{
		{"插件配置", `{"body":{"config":{"key":"S3Ca","pid":"1001"}}}`, `"pid":"1001"`},
		{"存了原文的", `{"body":{"raw":"{\"config\":{\"key\":\"S3Ca\""}}`, `"unparsed":true`},
		{"JSON 当表单存的", `{"body":{"{\"config\":{\"key\":\"S3Ca\"}}":""}}`, `"unparsed":true`},
		{"正文是一个字符串", `{"body":"S3Ca"}`, `"unparsed":true`},
		{"参数整段坏掉", `{"body":{"key":"S3Ca"`, `"unparsed":true`},
		{"网址参数", `{"query":{"key":"S3Ca","page":"2"}}`, `"page":"2"`},
		{"太大没存的", `{"omitted":"params too large","size":99999}`, `"size":99999`},
		{"没有参数", ``, ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got := MaskStoredOperation(plug, uri, tc.params)
			if strings.Contains(got, "S3C") || !strings.Contains(got, tc.keep) {
				t.Errorf("got %s", got)
			}
		})
	}
}
