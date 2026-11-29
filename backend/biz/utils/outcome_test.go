package utils

import "testing"

func TestBodyOutcome(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		parsed bool
		ok     bool
		code   int
		msg    string
	}{
		// 冒烟 6.2-1：开放 API 改自动续费回服务实例模块的成功码，按 code==10000 判断会记成失败
		{"模块成功码", `{"code":60500,"success":true,"message":"服务实例操作成功"}`, true, true, 60500, "服务实例操作成功"},
		{"通用成功码", `{"code":10000,"success":true,"message":"操作成功"}`, true, true, 10000, "操作成功"},
		{"OkMessage 的 0", `{"code":0,"success":true}`, true, true, 0, ""},
		{"业务失败", `{"code":60501,"success":false,"message":"实例不存在"}`, true, false, 60501, "实例不存在"},
		{"没有 success 的成功", `{"code":10000,"msg":"ok"}`, true, true, 10000, "ok"},
		{"没有 success 的失败", `{"code":400,"msg":"参数错误"}`, true, false, 400, "参数错误"},
		{"success 说了算", `{"code":10000,"success":false,"message":"x"}`, true, false, 10000, "x"},
		{"code 是字符串", `{"status":200,"code":"Paid"}`, true, true, 0, ""},
		{"前导空白", " \n{\"code\":60500,\"success\":true}", true, true, 60500, ""},
		{"zip 文件", "PK\x03\x04binary", false, false, 0, ""},
		{"空", "", false, false, 0, ""},
		{"坏 JSON", `{"code":`, false, false, 0, ""},
	}
	for _, tc := range cases {
		o := BodyOutcome([]byte(tc.body))
		if o.Parsed != tc.parsed || o.OK != tc.ok || o.Code != tc.code || o.Message != tc.msg {
			t.Errorf("%s: got %+v, want parsed=%v ok=%v code=%d msg=%q", tc.name, o, tc.parsed, tc.ok, tc.code, tc.msg)
		}
	}
}
