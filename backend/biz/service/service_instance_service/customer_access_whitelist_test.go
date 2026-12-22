package service_instance_service

// 客户端实例详情 / 列表（开放接口同一组 handler）的 extra.access 只留白名单（2.6.3.1 B3；反驳型复核撞出来的，
// 复现用例改写成正式测试）。extra.provisioner / external_id 是开放接口文档里列了的，照旧给。
//
// 转售渠道开通回来的 AccessInfo 里有 upstream_order_id、upstream_name、upstream_invoice_id（通用上游 / 智简魔方 /
// 老魔方财务），PVE 有 node / vmid，provisionRemote 原样写进 extra.access；以前客户端出口原样给（renew-04 只剥了
// remote-status 那一处）。管理端照旧全给。需要真实 PostgreSQL。

import (
	"sort"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestCustomerInstanceExtraWhitelist(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	f.exec(`UPDATE service_instances SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('access',
	        '{"main_ip": "203.0.113.20", "username": "root", "port": 22, "ci_password": "x", "node": "pve-node-1", "vmid": 101,
	          "upstream_order_id": 98765, "upstream_name": "上游-HK-VPS-0042", "upstream_invoice_id": 5566,
	          "panel": {"url": "https://panel.example.com"}}'::jsonb) WHERE id = $1`, si.Id)

	c := app.NewContext(0)
	c.Set("tenant_id", f.tenant)
	c.Set("tenant_role", "owner")
	want := []string{"ci_password", "main_ip", "panel", "port", "username"}
	check := func(where string, extra *structpb.Struct) {
		t.Helper()
		access := extra.GetFields()["access"].GetStructValue().GetFields()
		got := keysOf(access)
		sort.Strings(got)
		t.Logf("%s extra.access 的键：%v；provisioner=%q external_id=%q", where, got,
			extra.GetFields()["provisioner"].GetStringValue(), extra.GetFields()["external_id"].GetStringValue())
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s extra.access 应只留 %v，得到 %v", where, want, got)
		}
	}

	info, rc := Get().GetServiceInstance(ctx, c, &service_instance.GetServiceInstanceReq{Id: si.Id})
	if info == nil {
		t.Fatalf("客户端详情失败 rc=%d", rc)
	}
	check("客户端详情", info.GetExtra())

	list, rc := Get().ListServiceInstance(ctx, c, &service_instance.ListServiceInstanceReq{Page: 1, Limit: 50})
	if list == nil || len(list.List) == 0 {
		t.Fatalf("客户端列表失败 rc=%d", rc)
	}
	for _, it := range list.List {
		if it.Id == si.Id {
			check("客户端列表", it.GetExtra())
		}
	}

	// 管理端照旧全给
	admin, _ := Get().AdminGetServiceInstance(ctx, app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: si.Id})
	if admin == nil {
		t.Fatal("管理端详情失败")
	}
	ak := admin.GetExtra().GetFields()["access"].GetStructValue().GetFields()
	if _, ok := ak["upstream_order_id"]; !ok {
		t.Errorf("管理端详情应照旧带 upstream_order_id，得到 %v", keysOf(ak))
	}
	if admin.GetExtra().GetFields()["provisioner"].GetStringValue() == "" {
		t.Errorf("管理端详情应照旧带 extra.provisioner")
	}
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
