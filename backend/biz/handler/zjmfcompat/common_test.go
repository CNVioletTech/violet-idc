package zjmfcompat

import (
	"testing"

	"github.com/bytedance/sonic"
)

func TestSetBracketKey(t *testing.T) {
	out := map[string]any{}
	setBracketKey(out, "product_id", "6")
	setBracketKey(out, "config_options[cycle]", "monthly")
	setBracketKey(out, "config_options[cpu]", "2")
	setBracketKey(out, "self_defined_field[ip][]", "1.1.1.1")
	setBracketKey(out, "self_defined_field[ip][]", "2.2.2.2")
	setBracketKey(out, "a[b][c]", "deep")
	raw, _ := sonic.Marshal(out)
	want := map[string]any{
		"product_id":         "6",
		"config_options":     map[string]any{"cycle": "monthly", "cpu": "2"},
		"self_defined_field": map[string]any{"ip": []any{"1.1.1.1", "2.2.2.2"}},
		"a":                  map[string]any{"b": map[string]any{"c": "deep"}},
	}
	wantRaw, _ := sonic.Marshal(want)
	var a, b map[string]any
	_ = sonic.Unmarshal(raw, &a)
	_ = sonic.Unmarshal(wantRaw, &b)
	if str(sub(a, "config_options"), "cycle") != "monthly" || str(sub(sub(a, "a"), "b"), "c") != "deep" {
		t.Fatalf("nested parse wrong: %s", raw)
	}
	ips, _ := sub(a, "self_defined_field")["ip"].([]any)
	if len(ips) != 2 {
		t.Fatalf("array append wrong: %s", raw)
	}
	if num(a, "product_id") != 6 {
		t.Fatalf("num wrong")
	}
}

func TestSpecsFromConfig(t *testing.T) {
	specs, cycle := specsFromConfig(map[string]any{"cycle": "月付", "cpu": "2", "qty": "1"})
	if cycle != "monthly" || specs["cpu"] != "2" || specs["qty"] != nil || specs["cycle"] != nil {
		t.Fatalf("got %v %q", specs, cycle)
	}
	_, cycle = specsFromConfig(map[string]any{"cycle": "hourly"})
	if cycle != "hourly" {
		t.Fatalf("got %q", cycle)
	}
}

func TestJWTRoundTrip(t *testing.T) {
	// 没有全局配置时 issueJWT 应该报错而不是签空密钥
	if _, err := issueJWT(identity{APIKeyID: 1, TenantID: 1}); err == nil {
		t.Fatalf("expected error without secret")
	}
}
