package notification

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// 「使用 SSL」开关的值来自后台表单，历史上被写成过 true/false、1/0，
// 也可能压根不存在（老配置）。判定错的后果不是配置项没生效，
// 而是握手形态对不上：587 走隐式 TLS 直接超时，465 走明文被服务端挂断。
func TestSSLEnabled(t *testing.T) {
	cases := []struct {
		v    string
		port int
		want bool
	}{
		// 465 是隐式 TLS 端口，开关填什么都得走 TLS
		{"", 465, true},
		{"true", 465, true},
		{"false", 465, true},
		{"0", 465, true},

		// 其它端口按开关值判定
		{"", 587, true},
		{"1", 587, true},
		{"true", 587, true},
		{"True", 587, true},
		{"TRUE", 587, true},
		{" true ", 587, true},
		{"0", 587, false},
		{"false", 587, false},
		{"False", 587, false},
		{" false ", 587, false},

		{"0", 25, false},
		{"false", 25, false},
		{"1", 25, true},
	}
	for _, c := range cases {
		if got := sslEnabled(c.v, c.port); got != c.want {
			t.Errorf("sslEnabled(%q, %d) = %v，期望 %v", c.v, c.port, got, c.want)
		}
	}
}

// truncBody 按 rune 截断：切出半个汉字会让这段文本变成非法 UTF-8，
// 随后写 notification_logs 时序列化失败，整条错误日志丢掉。
func TestTruncBodyKeepsValidUTF8(t *testing.T) {
	long := strings.Repeat("渠道返回错误", 100) // 远超 200 rune
	got := truncBody([]byte(long))
	if !utf8.ValidString(got) {
		t.Fatalf("截断后不是合法 UTF-8: %q", got)
	}
	if n := utf8.RuneCountInString(got); n != 200 {
		t.Fatalf("截断后 rune 数 = %d，期望 200", n)
	}
	if s := truncBody([]byte("短错误")); s != "短错误" {
		t.Fatalf("短文本被改写成 %q", s)
	}
}
