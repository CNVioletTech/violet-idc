package middleware

import (
	"strings"
	"testing"
)

// TestOperationTarget 钉住路由 → 业务段的提取。
func TestOperationTarget(t *testing.T) {
	cases := []struct {
		name  string
		route string
		want  string
	}{
		{"典型管理端路由", "/api/v1/admin/products", "products"},
		{"带路径参数", "/api/v1/admin/products/:id", "products"},
		{"子动作", "/api/v1/admin/orders/:id/cancel", "orders/cancel"},
		{"多级参数", "/api/v1/admin/tenants/:tid/accounts/:aid", "tenants/accounts"},
		{"通配符段", "/api/v1/admin/files/*filepath", "files"},
		{"非管理端路由", "/api/v1/auth/login", "auth/login"},
		{"无版本号", "/api/admin/config", "config"},
		{"两位版本号", "/api/v10/admin/config", "config"},
		{"首尾斜杠", "/api/v1/admin/products/", "products"},
		{"带空白", "  /api/v1/admin/products  ", "products"},

		// 前缀段只在业务段之前跳过：真有模块叫 admin 时不该被吃掉
		{"业务位置上的 admin 保留", "/api/v1/admin/admin/roles", "admin/roles"},

		// 兜底
		{"全是前缀段", "/api/v1/admin", "unknown"},
		{"空路由", "", "unknown"},
		{"只有斜杠", "/", "unknown"},
		{"只有参数", "/:id", "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := operationTarget(tc.route); got != tc.want {
				t.Fatalf("operationTarget(%q) = %q, want %q", tc.route, got, tc.want)
			}
		})
	}
}

// TestOperationModule 模块名必须是 target 的第一段（表上按它建了索引）。
func TestOperationModule(t *testing.T) {
	cases := map[string]string{
		"products":         "products",
		"orders/cancel":    "orders",
		"tenants/accounts": "tenants",
		"unknown":          "unknown",
		"a/b/c/d":          "a",
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			if got := operationModule(in); got != want {
				t.Fatalf("operationModule(%q) = %q, want %q", in, got, want)
			}
		})
	}
}

// TestOperationDescription 描述由动词 + 业务段拼成。
func TestOperationDescription(t *testing.T) {
	cases := []struct {
		method, target, want string
	}{
		{"POST", "products", "新增 products"},
		{"PUT", "products", "修改 products"},
		{"PATCH", "products", "修改 products"},
		{"DELETE", "products", "删除 products"},
		{"post", "products", "新增 products"}, // 大小写不敏感
		{" DELETE ", "products", "删除 products"},
		{"POST", "orders/cancel", "新增 orders/cancel"},
		// 未登记的动词回落成动词本身，不能丢掉信息
		{"OPTIONS", "products", "OPTIONS products"},
	}
	for _, tc := range cases {
		t.Run(tc.method+"_"+tc.target, func(t *testing.T) {
			if got := operationDescription(tc.method, tc.target); got != tc.want {
				t.Fatalf("operationDescription(%q, %q) = %q, want %q", tc.method, tc.target, got, tc.want)
			}
		})
	}
}

// TestParseOutcome 钉住成败判定。
//
// 关键点：本项目业务错误一律 HTTP 200 + body.code 区分，只看 HTTP 状态码
// 会把所有业务失败都记成"正常"，审计表就废了。
func TestParseOutcome(t *testing.T) {
	cases := []struct {
		name       string
		httpStatus int
		body       string
		wantStatus int16
		wantErrMsg string
	}{
		{
			name: "业务成功", httpStatus: 200,
			body:       `{"code":10000,"success":true,"message":"操作成功"}`,
			wantStatus: OperationStatusOK,
		},
		{
			// 这条是核心：HTTP 200 但业务失败
			name: "HTTP200_业务失败", httpStatus: 200,
			body:       `{"code":40001,"success":false,"message":"参数错误"}`,
			wantStatus: OperationStatusError, wantErrMsg: "参数错误",
		},
		{
			name: "HTTP500", httpStatus: 500,
			body:       `{"code":50000,"success":false,"message":"内部错误"}`,
			wantStatus: OperationStatusError, wantErrMsg: "内部错误",
		},
		{
			// 非 2xx 时 message 要留下：它是排查"谁被挡在哪一步"的唯一线索。
			// （401 实际不会入库——adminID 为 0 时中间件直接跳过——但判定函数本身要正确）
			name: "HTTP401_认证失败", httpStatus: 401,
			body:       `{"message":"unauthorized"}`,
			wantStatus: OperationStatusError, wantErrMsg: "unauthorized",
		},
		{
			name: "空响应体", httpStatus: 200, body: "",
			wantStatus: OperationStatusOK,
		},
		{
			name: "非 JSON 响应体", httpStatus: 200, body: `<html>oops</html>`,
			wantStatus: OperationStatusOK,
		},
		{
			name: "非 JSON 且 HTTP 非 2xx", httpStatus: 502, body: `bad gateway`,
			wantStatus: OperationStatusError,
		},
		{
			// 成功时不留 message：它恒为"操作成功"，没有留存价值
			name: "成功不记 message", httpStatus: 200,
			body:       `{"code":10000,"success":true,"message":"操作成功"}`,
			wantStatus: OperationStatusOK, wantErrMsg: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseOutcome(tc.httpStatus, []byte(tc.body))
			if got.status != tc.wantStatus {
				t.Errorf("status = %d, want %d", got.status, tc.wantStatus)
			}
			if got.errMessage != tc.wantErrMsg {
				t.Errorf("errMessage = %q, want %q", got.errMessage, tc.wantErrMsg)
			}
			// resultJSON 永远不能带上响应体里的业务数据
			if strings.Contains(got.resultJSON, "data") {
				t.Errorf("resultJSON 不应含响应体内容: %q", got.resultJSON)
			}
			if !strings.Contains(got.resultJSON, "httpStatus") {
				t.Errorf("resultJSON 应含 httpStatus: %q", got.resultJSON)
			}
		})
	}
}

// TestParseOutcome_DropsResponseBody 单独钉住"响应体不入库"这条。
//
// 管理端响应体里有实名证件号、支付密钥、新签发的令牌，原样落进审计表
// 等于把它们复制一份给所有有日志查看权限的人。
func TestParseOutcome_DropsResponseBody(t *testing.T) {
	body := `{"code":10000,"success":true,"message":"操作成功","data":{
		"idCard":"110101199001011234",
		"token":"eyJhbGciOiJIUzI1NiJ9.secret",
		"apiSecret":"sk-live-abcdef"
	}}`
	got := parseOutcome(200, []byte(body))
	for _, leak := range []string{"110101199001011234", "eyJhbGciOiJIUzI1NiJ9", "sk-live-abcdef", "idCard", "apiSecret"} {
		if strings.Contains(got.resultJSON, leak) {
			t.Fatalf("resultJSON 泄漏了 %q: %s", leak, got.resultJSON)
		}
	}
}

// TestClampText 截断按字符算（varchar(n) 的 n 数的是字符），并顺带净化。
func TestClampText(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		maxLen int
		want   string
	}{
		{"未超长", "abc", 10, "abc"},
		{"恰好等长", "abc", 3, "abc"},
		{"ASCII 截断", "abcdef", 3, "abc"},
		{"中文按字符截断", "新增用户信息", 3, "新增用"},
		{"中英混排", "新增 user", 4, "新增 u"},
		{"空串", "", 10, ""},
		{"maxLen 为零不截", "abc", 0, "abc"},
		{"去掉 NUL", "ab\x00c", 10, "abc"},
		{"NUL 在截断前先去掉", "a\x00bcdef", 3, "abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := clampText(tc.in, tc.maxLen); got != tc.want {
				t.Fatalf("clampText(%q, %d) = %q, want %q", tc.in, tc.maxLen, got, tc.want)
			}
		})
	}
}

// TestSanitizeText 钉住"不能让 INSERT 整条失败"。
//
// params / error 的内容由请求方决定。含 0x00 或非法 UTF-8 时 PostgreSQL 会
// 拒收整条记录——等于给了对方一个"让自己的操作不被审计"的开关。
func TestSanitizeText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"正常文本原样", "hello 世界", "hello 世界"},
		{"空串", "", ""},
		{"单个 NUL", "\x00", ""},
		{"NUL 夹在中间", "a\x00b", "ab"},
		{"多个 NUL", "\x00a\x00b\x00", "ab"},
		{"非法 UTF-8 被剔除", "abc\xff\xfedef", "abcdef"},
		{"NUL 与非法字节混合", "a\x00b\xffc", "abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeText(tc.in)
			if got != tc.want {
				t.Fatalf("sanitizeText(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if strings.IndexByte(got, 0) >= 0 {
				t.Errorf("结果仍含 NUL: %q", got)
			}
		})
	}
}

// TestWriteMethods 只记写操作。
//
// GET 若被记下，管理端翻页、下拉框、轮询会把这张表撑成请求日志，
// 既淹没真正的变更记录，也让保留期形同虚设。
func TestWriteMethods(t *testing.T) {
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !writeMethods[m] {
			t.Errorf("%s 应被记录", m)
		}
	}
	for _, m := range []string{"GET", "HEAD", "OPTIONS", "TRACE", "CONNECT"} {
		if writeMethods[m] {
			t.Errorf("%s 不应被记录", m)
		}
	}
}

// TestSensitiveKeyCoverage 复用 DBLog 的脱敏判定，确认管理端常见的敏感字段名都命中。
func TestSensitiveKeyCoverage(t *testing.T) {
	sensitive := []string{
		"password", "Password", "old_password", "newPassword", "passwd", "pwd",
		"token", "accessToken", "refresh_token", "Authorization", "cookie",
		"secret", "client_secret", "apiKey", "api_key", "accessKey",
		"private_key", "privateKey", "api_v3_key", "captcha_key", "alipay_public_key",
		"auth_code", "license_id", "X-Admin-Entry",
	}
	for _, k := range sensitive {
		t.Run(k, func(t *testing.T) {
			if !isSensitiveKey(k) {
				t.Fatalf("%q 应被判为敏感字段", k)
			}
		})
	}
	for _, k := range []string{"username", "nickname", "amount", "status", "id", "template_key", "line_key", "config_key", "keyword", "key_code", "entry_file", "Idempotency-Key"} {
		t.Run("非敏感_"+k, func(t *testing.T) {
			if isSensitiveKey(k) {
				t.Fatalf("%q 不应被判为敏感字段", k)
			}
		})
	}
}
