package speckeys

import "testing"

func TestPublic(t *testing.T) {
	in := map[string]any{"cpu": 2, "line_id": "58", "_route_id": 12, "_domain_id": 47, "_addons": []any{1}}
	out := Public(in)
	if len(out) != 2 || out["cpu"] != 2 || out["line_id"] != "58" {
		t.Fatalf("应只剩业务键: %v", out)
	}
	if len(in) != 5 {
		t.Fatal("不能改入参")
	}
	if Public(nil) != nil {
		t.Fatal("nil 进 nil 出")
	}
	if got := PublicAny("x"); got != "x" {
		t.Fatal("不是 map 原样返回")
	}
	if m, _ := PublicAny(map[string]any{"_a": 1}).(map[string]any); len(m) != 0 {
		t.Fatal("PublicAny 也要去内部键")
	}
	// 接口返回：保留 _addons，其余内部键去掉
	resp := Response(in)
	if len(resp) != 3 || resp["_addons"] == nil || resp["_route_id"] != nil || resp["_domain_id"] != nil || resp["cpu"] != 2 {
		t.Fatalf("接口返回应保留 _addons、去掉 _route_id / _domain_id: %v", resp)
	}
	if len(in) != 5 || Response(nil) != nil {
		t.Fatal("Response 不能改入参，nil 进 nil 出")
	}
	if m, _ := ResponseAny(map[string]any{"_a": 1, "_addons": 2}).(map[string]any); len(m) != 1 || m["_addons"] != 2 {
		t.Fatal("ResponseAny 同 Response")
	}
	if got := ResponseAny("x"); got != "x" {
		t.Fatal("不是 map 原样返回")
	}
}
