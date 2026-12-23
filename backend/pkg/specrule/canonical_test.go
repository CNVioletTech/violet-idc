package specrule

import (
	"reflect"
	"testing"
)

func fp(v float64) *float64 { return &v }

func TestCanonical(t *testing.T) {
	slider := Spec{Code: "cpu", Min: fp(1), Max: fp(64), Step: fp(1)}
	half := Spec{Code: "mem", Min: fp(0.5), Max: fp(8), Step: fp(0.5)}
	offset := Spec{Code: "cap", Min: fp(0.25), Max: fp(9), Step: fp(1)}
	tenth := Spec{Code: "t", Min: fp(0), Step: fp(0.1)}
	fromZero := Spec{Code: "bw", Min: fp(1), Max: fp(100), Step: fp(10)}
	free := Spec{Code: "host", Free: true}
	noStep := Spec{Code: "n", Min: fp(1), Max: fp(16)}
	opts := Spec{Code: "o", Options: []Option{{Value: "0.5"}, {Value: "2.0"}, {Value: "pro"}}}
	for _, c := range []struct {
		sp   Spec
		in   string
		want string
		ok   bool
	}{
		{slider, "16", "16", true}, {slider, "16.000000001", "16", true}, {slider, "15.9999999999", "16", true},
		{slider, "1.6e1", "16", true}, {slider, "0x1p4", "16", true}, {slider, " 16 ", "16", true},
		{slider, "64.0000000001", "64", true}, {slider, "0.9999999999", "1", true},
		{slider, "16.5", "16.5", true}, // 不在刻度上：不擅自改，由 CheckValues 拒
		{slider, "abc", "", false}, {slider, "NaN", "", false}, {slider, "1e300", "", false},
		{half, "1.5000000001", "1.5", true}, {half, "0.5", "0.5", true},
		{offset, "2.2500000000001", "2.25", true},
		{tenth, "0.30000000000000004", "0.3", true},
		{fromZero, "20", "20", true}, {fromZero, "11", "11", true},
		{noStep, "16.0000000005", "16", true}, {noStep, "2.25", "2.25", true},
		{opts, "0.50", "0.5", true}, {opts, "2", "2.0", true}, {opts, "pro", "pro", true}, {opts, "3", "", false},
		{free, " my-host ", " my-host ", true},
	} {
		if got, ok := Canonical(c.sp, c.in); got != c.want || ok != c.ok {
			t.Errorf("Canonical(%s, %q) = %q, %v，应为 %q, %v", c.sp.Code, c.in, got, ok, c.want, c.ok)
		}
	}
	for in, want := range map[string]string{"5.000000000001": "5", "1e2": "100", "0.123456789": "0.12345679", "0": "0", "-1": "", "x": "", "1e20": ""} {
		if got, _ := PlainNumber(in); got != want {
			t.Errorf("PlainNumber(%q) = %q，应为 %q", in, got, want)
		}
	}
}

func TestWithCanonicalKeepsType(t *testing.T) {
	for _, c := range []struct {
		orig  any
		canon string
		want  any
	}{{float64(16), "16", float64(16)}, {16.000000001, "16", float64(16)}, {"16.0", "16", "16"}, {float64(2), "2.0", "2.0"}, {true, "true", true}} {
		if got := WithCanonical(c.orig, c.canon); !reflect.DeepEqual(got, c.want) {
			t.Errorf("WithCanonical(%v, %q) = %#v，应为 %#v", c.orig, c.canon, got, c.want)
		}
	}
}

func TestFillDefaults(t *testing.T) {
	specs := []Spec{
		{Code: "line", Options: []Option{{Value: "1"}, {Value: "2"}}},
		{Code: "bw", Min: fp(5), Max: fp(100), Step: fp(5), Default: "10", When: map[string]string{"line": "1"}},
		{Code: "bw2", Min: fp(5), Required: true, When: map[string]string{"line": "2"}},
		{Code: "bad", Min: fp(5), Max: fp(9), Default: "50"}, // 默认值配错了：退回下限
		{Code: "note", Options: []Option{{Value: "a"}}},
		{Code: "text", Free: true},
	}
	paid := map[string]bool{"bw": true, "bw2": true, "bad": true}
	m := map[string]any{}
	if miss := FillDefaults(specs, m, paid); len(miss) != 0 || !reflect.DeepEqual(m, map[string]any{"line": "1", "bw": float64(10), "bad": float64(5)}) {
		t.Errorf("补成 %v，缺 %v", m, miss)
	}
	m = map[string]any{"line": "2", "bw": nil}
	if miss := FillDefaults(specs, m, paid); !reflect.DeepEqual(miss, []string{"bw2"}) {
		t.Errorf("缺 %v，应为 bw2", miss)
	}
	paid["text"] = true
	if miss := FillDefaults(specs, map[string]any{"line": "1"}, paid); !reflect.DeepEqual(miss, []string{"text"}) {
		t.Errorf("缺 %v，应为 text", miss)
	}
}

func TestLeadingValue(t *testing.T) {
	specs := []Spec{
		{Code: "cpu", Min: fp(1), Max: fp(64), Step: fp(1)},
		{Code: "mem", Options: []Option{{Value: "2"}, {Value: "4.0"}}},
		{Code: "host", Free: true},
	}
	for _, c := range []struct {
		code, in, want string
		ok             bool
	}{
		{"cpu", "2核", "2", true}, {"cpu", " 2 核 ", "2", true}, {"cpu", "2", "2", true},
		{"mem", "4G", "4.0", true},
		{"cpu", "E5", "", false}, {"cpu", "", "", false}, {"cpu", "true", "", false},
		{"cpu", "2核4G", "", false},    // 两个数，不知道是哪个
		{"cpu", "2048MHz", "", false}, // 超出能选的范围，多半是单位不一样
		{"cpu", "2.5核", "", false},    // 不在刻度上
		{"cpu", "-2核", "", false},
		{"mem", "3G", "", false},
		{"host", "2核", "", false},
		{"gpu", "2核", "", false}, // 没有这个规格
	} {
		if got, ok := LeadingValue(specs, c.code, c.in); got != c.want || ok != c.ok {
			t.Errorf("LeadingValue(%s, %q) = %q, %v，应为 %q, %v", c.code, c.in, got, ok, c.want, c.ok)
		}
	}
}
