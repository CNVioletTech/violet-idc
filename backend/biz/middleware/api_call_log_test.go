package middleware

import "testing"

// 调用日志约定「业务码 0 = 成功」（日志中心筛选、前端红绿都按这个判断）。
func TestParseBizCode(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int32
	}{
		{"模块成功码记 0", `{"code":60500,"success":true,"message":"服务实例操作成功"}`, 0},
		{"通用成功码记 0", `{"code":10000,"success":true}`, 0},
		{"没有 success 的成功码记 0", `{"code":60600,"msg":"ok"}`, 0},
		{"业务失败原样", `{"code":60501,"success":false,"message":"实例不存在"}`, 60501},
		{"限额超限原样", `{"code":60762,"success":false,"message":"超限"}`, 60762},
		{"失败却没有业务码", `{"success":false,"message":"x"}`, -1},
		{"魔方接口成功", `{"status":200,"msg":"ok"}`, 0},
		{"魔方接口带字符串 code 的成功", `{"status":200,"msg":"ok","code":"Paid"}`, 0},
		{"魔方接口业务失败", `{"status":400,"msg":"余额不足"}`, 400},
		{"文件", "PK\x03\x04", 0},
		{"不是 JSON", "not json", 0},
		{"空", "", 0},
	}
	for _, tc := range cases {
		if got := parseBizCode([]byte(tc.body)); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}
