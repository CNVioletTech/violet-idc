package provisioner

// 各渠道声明开通 / 变配能不能安全重试（2.6.3.1 第二轮复核 R2h）。没声明的平台按不能处理：发到过上游、没拿到结果的直接转待人工。
// 判断依据（详见各插件里 ProvisionRetrySafe / ChangePlanRetrySafe 的注释）：
//   - PVE（proxmox）：开通先按实例编号找同名虚拟机，找到就复用；变配是把核数、内存设成绝对值，磁盘只扩不缩。
//   - PVE 云（pvecloud）：开通先按实例编号查同名实例，再带 Idempotency-Key 创建；变配 PUT 绝对值。
//   - HTTP 驱动（httpdriver，含按契约接入的外部插件）：契约要求 /provision 按 instance_no 判重、所有调用幂等。
//   - 智简魔方（zjmf）：开通先清购物车做探针，上游按下游身份认出「已下过单」（找回机器，或付上次没付的那张订单）；
//     变配是下升配单 + 付款，不能。
//   - 魔方云（mofang）：开通直接建机器，不能；变配 PUT 绝对值（CPU、内存），能。
//   - 老魔方财务（mofang_finance）、SSL 证书（xinssl）、通用上游（upstream）：开通、变配都是下单 + 付款，不声明。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func TestRetrySafetyDeclarations(t *testing.T) {
	type provisionSafe interface{ ProvisionRetrySafe() bool }
	type changePlanSafe interface{ ChangePlanRetrySafe() bool }
	cases := []struct {
		name               string
		provision, changes bool
	}{
		{"proxmox", true, true},
		{"pvecloud", true, true},
		{"httpdriver", true, true},
		{"zjmf", true, false},
		{"mofang", false, true},
		{"mofang_finance", false, false},
		{"xinssl", false, false},
		{"upstream", false, false},
	}
	for _, c := range cases {
		p, ok := plugin.Get(c.name)
		if !ok {
			t.Errorf("%s：插件没注册", c.name)
			continue
		}
		gotP, gotC := false, false
		if s, ok := p.(provisionSafe); ok {
			gotP = s.ProvisionRetrySafe()
		}
		if s, ok := p.(changePlanSafe); ok {
			gotC = s.ChangePlanRetrySafe()
		}
		if gotP != c.provision || gotC != c.changes {
			t.Errorf("%s：开通能安全重试=%v（应为 %v），变配能安全重试=%v（应为 %v）", c.name, gotP, c.provision, gotC, c.changes)
		}
	}
}

// PVE 开通声明能安全重试，靠的是「先按实例编号找同名虚拟机」。找的那一步（读集群虚拟机列表）出错时不能当成「没有」接着克隆：
// 上一次可能已经克隆出来了，重试再克隆一台就是两台。现在直接报错，等下一次重试再找。
func TestProxmoxProvisionLookupErrorDoesNotClone(t *testing.T) {
	var cloned bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"data":null}`))
		default:
			cloned = true
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	_, err := newTestProxmox(srv.URL).Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "SI-LOOKUP-1",
		Specs:      map[string]any{"cpu": 1, "memory_gb": 1},
		Extra:      map[string]any{"node": "pve1", "template": "100"},
	})
	if err == nil || cloned {
		t.Fatalf("读集群虚拟机列表出错时应直接报错、不再取 vmid / 克隆：err=%v，后续调用=%v", err, cloned)
	}
}
