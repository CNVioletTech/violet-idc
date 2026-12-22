package vmops

// 远端状态回给客户前剥掉上游内部键（2.6.3.1 renew-04）。
//
// GET /api/v1/service-instances/:id/remote-status（客户控制台）和开放接口同名路由原样回渠道 QueryStatus 的 metrics：
// 转售渠道在里面放了上游的到期时间、上游状态（zjmf 的 upstream_status / upstream_due_time、老魔方财务同名两个键、
// 通用上游的 upstream_expires_at）——那是我们在上游的那一单，不是客户的，客户看了会拿上游到期去对自己的到期。
// 现在客户端、开放接口只留白名单里的键（C9：以前只剥 upstream_ 开头的，换个键名就漏），管理端（WithAdminOps）照旧全给。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

const rsFakeName = "rsupstreamfake"

type rsFake struct{}

func (*rsFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: rsFakeName, Type: plugin.TypeProvisioner, Title: "测试转售渠道", Version: "0"}
}
func (*rsFake) WithConfig(map[string]string) plugin.Plugin { return &rsFake{} }
func (*rsFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*rsFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*rsFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*rsFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*rsFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*rsFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running", Metrics: map[string]any{
		"cpu_usage": 12.5, "mem_usage": 40, "power_status": "on",
		"upstream_status": "Active", "upstream_due_time": "2027-01-05", "upstream_expires_at": "2027-01-05T00:00:00+08:00",
		// 不带 upstream_ 前缀的渠道内部键（C9：PVE 云的计费状态、第三方驱动随手放的东西）
		"billing_state": "active", "reseller_cost": "30.00",
	}}, nil
}

func init() { plugin.Register(&rsFake{}) }

func TestRemoteStatusHidesUpstreamKeysFromCustomer(t *testing.T) {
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
	if err := globals.PluginManager.SetEnabled(ctx, rsFakeName, true); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), rsFakeName, false) })
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "rs_u_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	tid := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'rs', 1, 1) RETURNING id`, uid)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	ep := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{}'::jsonb, true) RETURNING id`, rsFakeName, "rs-"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM provisioner_endpoints WHERE id = $1`, ep) })
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "rs_c_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, $2, 1) RETURNING id`, "rs_rt_"+sfx, rsFakeName)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "rs_p_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	sid := id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tid, pid)
	steps = append(steps, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_upstream_expiry WHERE service_instance_id = $1`, sid)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, sid)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, $3, 'rs-1', 'active')`, sid, rsFakeName, ep); err != nil {
		t.Fatal(err)
	}

	call := func(admin bool) map[string]any {
		t.Helper()
		c := app.NewContext(0)
		c.Params = param.Params{{Key: "id", Value: fmt.Sprint(sid)}}
		cctx := ctx
		if admin {
			cctx = service_instance_service.WithAdminOps(ctx)
		} else {
			c.Set("tenant_id", tid)
		}
		RemoteStatus(cctx, c)
		var r struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		}
		if err := sonic.Unmarshal(c.Response.Body(), &r); err != nil || r.Data == nil {
			t.Fatalf("响应解析失败: %s %v", c.Response.Body(), err)
		}
		m, _ := r.Data["metrics"].(map[string]any)
		return m
	}

	cm := call(false)
	t.Logf("客户 remote-status metrics：%v", cm)
	for k := range cm {
		if strings.HasPrefix(k, "upstream_") || k == "billing_state" || k == "reseller_cost" {
			t.Errorf("客户不该看到渠道内部键 %s：%v", k, cm)
		}
	}
	if cm["cpu_usage"] != 12.5 || cm["mem_usage"] != float64(40) || cm["power_status"] != "on" {
		t.Errorf("客户的 CPU / 内存指标、电源态照旧，得到 %v", cm)
	}
	am := call(true)
	if am["upstream_status"] != "Active" || am["upstream_due_time"] != "2027-01-05" || am["upstream_expires_at"] == nil || am["cpu_usage"] != 12.5 ||
		am["billing_state"] != "active" || am["reseller_cost"] != "30.00" {
		t.Errorf("管理端 remote-status 应照旧全给，得到 %v", am)
	}
}
