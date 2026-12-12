package service_instance_service

// 2.6.1 #110 A12 / A9 核对：
//   - 客户端只看得到、只执行得了 scope=user / both 的插件自定义动作，scope 为空按管理端算；
//   - 客户看到的 panel_url 不含插件 PanelLinker 算出来的管理端地址（Proxmox 的 PVE 管理后台），
//     上游 / 管理员给的面板地址照旧，管理端照旧全给。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

func TestActionVisibleTo(t *testing.T) {
	list := []plugin.ActionSpec{
		{Key: "a_empty"}, {Key: "a_admin", Scope: plugin.ActionScopeAdmin},
		{Key: "a_user", Scope: plugin.ActionScopeUser}, {Key: "a_both", Scope: plugin.ActionScopeBoth},
	}
	want := map[string][]string{
		plugin.ActionScopeUser:  {"a_user", "a_both"},
		plugin.ActionScopeAdmin: {"a_empty", "a_admin", "a_both"},
	}
	for scope, keys := range want {
		var got []string
		for _, a := range list {
			if actionVisibleTo(a, scope) {
				got = append(got, a.Key)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(keys) {
			t.Errorf("scope=%s 看到 %v，想要 %v", scope, got, keys)
		}
	}
}

const fuPanelFakeName = "fupanelfake"

// fuPanelFake 实现 PanelLinker 的假渠道：管理端面板地址 = https://pve.example.com:8006/#qemu/<external_id>。
type fuPanelFake struct{}

func (*fuPanelFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fuPanelFakeName, Type: plugin.TypeProvisioner, Title: "假 PVE", Version: "0"}
}
func (*fuPanelFake) WithConfig(map[string]string) plugin.Plugin { return &fuPanelFake{} }
func (*fuPanelFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*fuPanelFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*fuPanelFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*fuPanelFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fuPanelFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*fuPanelFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*fuPanelFake) PanelURL(_ context.Context, ref plugin.ResourceRef) (string, error) {
	return "https://pve.example.com:8006/#qemu/" + ref.ExternalID, nil
}

func init() { plugin.Register(&fuPanelFake{}) }

func TestCustomerHostHidesAdminPanelURL(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	var steps []func()
	t.Cleanup(func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	})
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	if err := globals.PluginManager.SetEnabled(ctx, fuPanelFakeName, true); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), fuPanelFakeName, false) })
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "fu_panel_u_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	tid := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'fu_panel', 1, 1) RETURNING id`, uid)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	ep := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{}'::jsonb, true) RETURNING id`,
		fuPanelFakeName, "pve-"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM provisioner_endpoints WHERE id = $1`, ep) })
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "fu_panel_c_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, $2, 1) RETURNING id`, "fu_panel_rt_"+sfx, fuPanelFakeName)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "fu_panel_p_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	host := func(ext, panel string) *entity.ServiceInstance {
		t.Helper()
		sid := id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tid, pid)
		steps = append(steps, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, sid)
			_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid)
		})
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, panel_url,
			power_status, provision_status, last_synced_at) VALUES ($1, $2, $3, $4, $5, 'on', 'active', NOW())`,
			sid, fuPanelFakeName, ep, ext, panel); err != nil {
			t.Fatal(err)
		}
		return &entity.ServiceInstance{Id: sid, TenantId: tid, ProductId: pid, Status: 1}
	}

	// 「拉取信息」写进去的是 PanelLinker 的管理端地址：客户看不到，管理端照旧
	derived := host("pve1/101", "https://pve.example.com:8006/#qemu/pve1/101")
	if v := HostViewFor(ctx, derived); v.PanelUrl != "" {
		t.Fatalf("客户不该拿到管理端面板地址: %q", v.PanelUrl)
	}
	if v := HostViewFor(WithAdminOps(ctx), derived); v.PanelUrl != "https://pve.example.com:8006/#qemu/pve1/101" {
		t.Fatalf("管理端应照旧看到: %q", v.PanelUrl)
	}
	// 管理员手工填的（或开通时上游给的）面板地址：客户照旧能拿到
	manual := host("pve1/102", "https://panel.example.com/login")
	if v := HostViewFor(ctx, manual); v.PanelUrl != "https://panel.example.com/login" {
		t.Fatalf("上游 / 管理员给的面板地址客户应能看到: %q", v.PanelUrl)
	}
}
