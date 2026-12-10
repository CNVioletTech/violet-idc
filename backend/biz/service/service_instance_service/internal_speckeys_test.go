package service_instance_service

// 规格里 _ 开头的内部键（第三步一期，前端提出；复查建议修第 3 条改了 _addons）：
// 接口返回去掉 _route_id / _domain_id、保留 _addons（开发者文档里的字段）；发给开通插件的全部去掉。原说明：
// 实例接口返回、开通结果页、发给开通插件的开通请求、变配请求（当场的和落库重试的）都不带；库里的快照不动。

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
)

func hasInternalKey(m map[string]any) bool {
	for k := range m {
		if len(k) > 0 && k[0] == '_' {
			return true
		}
	}
	return false
}

func TestInternalSpecKeysStayInside(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(rvFakeName)
	ep := f.endpoint(rvFakeName, true)
	pid := f.product(rvFakeName, ep)
	si := f.buyActive(pid)
	f.exec(`UPDATE service_instances SET specs = '{"cpu": 2, "os": "101", "_route_id": 12, "_domain_id": 47, "_addons": [{"id": 1}]}'::jsonb WHERE id = $1`, si.Id)
	fresh := loadInstanceAnyState(ctx, si.Id)

	// 实例接口返回
	info, rc := Get().AdminGetServiceInstance(ctx, nil, &service_instance.AdminGetServiceInstanceReq{Id: si.Id})
	if rc != 0 && info == nil {
		t.Fatalf("取实例失败 %d", rc)
	}
	// _route_id / _domain_id 不带；_addons 是开发者文档里写明的字段，接口返回里保留（复查建议修第 3 条）
	m := info.Specs.AsMap()
	if m["_route_id"] != nil || m["_domain_id"] != nil || m["cpu"] == nil || m["os"] != "101" {
		t.Fatalf("实例接口的规格不该带 _route_id / _domain_id、业务键要在: %v", m)
	}
	if addons, _ := m["_addons"].([]any); len(addons) != 1 {
		t.Fatalf("实例接口的规格应保留 _addons: %v", m)
	}
	// 开通请求
	if req := provisionRequestOf(ctx, fresh); hasInternalKey(req.Specs) || req.Specs["cpu"] == nil || req.Extra["os"] != "101" {
		t.Fatalf("开通请求的规格不该带内部键: %v", req.Specs)
	}
	// 库里的快照不动
	var raw string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT specs::text FROM service_instances WHERE id = $1`, si.Id).Scan(&raw)
	if !contains(raw, "_route_id") {
		t.Fatalf("库里的快照应原样: %s", raw)
	}

	// 变配：当场发给插件的
	rvFail.Store(false)
	rvBlocking.Store(false)
	out := SyncRemote(ctx, fresh, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade,
		Specs: map[string]any{"cpu": 4, "_route_id": 12, "_addons": []any{1}}})
	rvMu.Lock()
	last := rvLastSpecs
	rvMu.Unlock()
	if !out.Done || hasInternalKey(last) || anyToInt64(last["cpu"]) != 4 {
		t.Fatalf("发给插件的变配规格不该带内部键: %+v %v", out, last)
	}
	// 变配：当场失败、落库重试的那一份
	rvFail.Store(true)
	out = SyncRemote(ctx, fresh, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade,
		Specs: map[string]any{"cpu": 8, "_domain_id": 47}})
	rvFail.Store(false)
	if out.TaskID == 0 {
		t.Fatalf("应落任务: %+v", out)
	}
	specs, _ := anyToMap(f.task(out.TaskID).Request)["specs"].(map[string]any)
	if hasInternalKey(specs) || anyToInt64(specs["cpu"]) != 8 {
		t.Fatalf("落库的变配请求不该带内部键: %v", specs)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
