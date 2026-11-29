package vmops

import "testing"

func TestResponseOutcome(t *testing.T) {
	cases := []struct {
		name   string
		status int
		ct     string
		body   string
		ok     bool
		errMsg string
	}{
		{"开放 API 改自动续费成功（60500）", 200, "application/json; charset=utf-8",
			`{"code":60500,"success":true,"message":"服务实例操作成功"}`, true, ""},
		{"通用成功", 200, "application/json", `{"code":10000,"success":true,"message":"操作成功"}`, true, ""},
		{"业务失败带文案", 200, "application/json",
			`{"code":400,"success":false,"message":"请求参数错误：json: cannot unmarshal"}`, false, "请求参数错误：json: cannot unmarshal"},
		{"失败没有文案", 200, "application/json", `{"code":60501,"success":false}`, false, "code 60501"},
		{"证书下载回 zip", 200, "application/zip", "PK\x03\x04zip", true, ""},
		{"JSON 头但解析不了", 200, "application/json", `{"code":`, false, "unparsable response"},
		{"非 2xx 回文件", 500, "text/plain", "boom", false, "unparsable response"},
		{"空响应", 200, "application/json", "", false, "empty response"},
		{"HTTP 403 的 JSON", 403, "application/json", `{"code":30004,"success":false,"message":"权限不足"}`, false, "权限不足"},
	}
	for _, tc := range cases {
		ok, msg := responseOutcome(tc.status, tc.ct, []byte(tc.body))
		if ok != tc.ok || msg != tc.errMsg {
			t.Errorf("%s: got ok=%v msg=%q, want ok=%v msg=%q", tc.name, ok, msg, tc.ok, tc.errMsg)
		}
	}
}
