package money

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestParseLenient(t *testing.T) {
	cases := map[string]string{
		"":       "0",
		"abc":    "0",
		" 1.10 ": "1.1",
		"-3.5":   "-3.5",
	}
	for in, want := range cases {
		if got := Parse(in).String(); got != want {
			t.Errorf("Parse(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestStringOps(t *testing.T) {
	if got := Add("0.1", "0.2"); got != "0.30" {
		t.Errorf("Add(0.1,0.2) = %s, want 0.30", got) // float64 会得到 0.30000000000000004
	}
	if got := MulInt("19.99", 3); got != "59.97" {
		t.Errorf("MulInt(19.99,3) = %s, want 59.97", got)
	}
	if got := Sub("1.00", "2.50"); got != "-1.50" {
		t.Errorf("Sub(1.00,2.50) = %s, want -1.50", got)
	}
	if got := SubFloor0("1.00", "2.50"); got != "0.00" {
		t.Errorf("SubFloor0(1.00,2.50) = %s, want 0.00", got)
	}
	if got := Normalize("1.005"); got != "1.01" {
		t.Errorf("Normalize(1.005) = %s, want 1.01", got)
	}
}

func TestCmp(t *testing.T) {
	if Cmp("1.10", "1.1") != 0 {
		t.Error("Cmp(1.10, 1.1) should be 0")
	}
	if Cmp("0.01", "0.02") != -1 {
		t.Error("Cmp(0.01, 0.02) should be -1")
	}
	if !IsPositive("0.01") || IsPositive("0") || IsPositive("-1") {
		t.Error("IsPositive misbehaves")
	}
}

func TestFormat4(t *testing.T) {
	if got := Format4(decimal.RequireFromString("1.23456")); got != "1.2346" {
		t.Errorf("Format4 = %s, want 1.2346", got)
	}
}

// TestParseBounds 量级/精度闸门：匿名可达的试算接口会把用户输入原样喂进
// Parse，超限输入必须在进 decimal 运算之前就被挡掉。
func TestParseBounds(t *testing.T) {
	cases := []struct {
		in     string
		strict bool   // ParseStrict 是否应成功
		want   string // 期望的 Format(2 位) 结果
	}{
		{"1e999999999", false, "0.00"},           // 指数放大 DoS：Format 曾耗时数秒、产出 10MB
		{"1E+999999999", false, "0.00"},          // 大写 + 显式正号同样要挡
		{"-1e999999999", false, "0.00"},          // 负方向
		{"1e-999999999", false, "0.00"},          // 负指数同样会触发巨型 rescale
		{"0e999999999", true, "0.00"},            // 零值放行但归一化，不保留巨大指数
		{"1e16", false, "0.00"},                  // 恰好越过 |x| < 1e16
		{"1e15", true, "1000000000000000.00"},    // 上限内：1PB 级用量仍要算得出来
		{"0.000000001", false, "0.00"},           // 9 位小数超过 MaxScale=8
		{"0.00000001", true, "0.00"},             // 8 位小数（汇率 numeric(20,8)）必须保留
		{"7.12345678", true, "7.12"},             // 典型汇率
		{"99.90", true, "99.90"},                 // 正常金额
		{"-12.34", true, "-12.34"},               // 正常负数
		{"", false, "0.00"},                      // 空串：Parse 归 0，ParseStrict 报错
		{"abc", false, "0.00"},                   // 非法
		{strings.Repeat("9", 65), false, "0.00"}, // 超长字面量先被长度闸挡下
	}
	for _, tc := range cases {
		start := time.Now()
		got := Format(Parse(tc.in))
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("Parse+Format(%q) 耗时 %v，量级闸门没生效", tc.in, elapsed)
		}
		if got != tc.want {
			t.Errorf("Format(Parse(%q)) = %q, want %q", tc.in, got, tc.want)
		}
		d, err := ParseStrict(tc.in)
		if tc.strict && err != nil {
			t.Errorf("ParseStrict(%q) 意外报错: %v", tc.in, err)
		}
		if !tc.strict && err == nil {
			t.Errorf("ParseStrict(%q) = %s, 期望报错", tc.in, d)
		}
	}
}

// TestParseStrictOutOfRangeError 超限与「格式非法」要能区分开：调用方对
// 前者返回「金额超出范围」，对后者返回「金额格式错误」。
func TestParseStrictOutOfRangeError(t *testing.T) {
	if _, err := ParseStrict("1e999999999"); !errors.Is(err, ErrOutOfRange) {
		t.Fatalf("want ErrOutOfRange, got %v", err)
	}
	if _, err := ParseStrict("abc"); errors.Is(err, ErrOutOfRange) {
		t.Fatal("格式非法不应报 ErrOutOfRange")
	}
}
