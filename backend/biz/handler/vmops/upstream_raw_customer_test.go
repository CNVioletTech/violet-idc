package vmops

// #100 第 5 项：上游原始数据不经客户端接口出去。
//   - GET /api/v1/service-instances/:id/host（客户控制台实例详情）：主机行的 raw 是渠道 / 上游原样回的数据（老财务的
//     host_data、V10 的主机详情——里面有上游价格、上游内部编号、备注……），客户只拿渠道回报的规格和 CPU / 内存 / 硬盘；
//     开通用的接入点编号和名字、渠道显示名、开通失败的渠道原话也不给。
//   - GET /ssl、POST /ssl/verify（证书订单）：渠道原始订单数据 raw 不给（前端只用 raw_status）。
// 管理端（WithAdminOps）照旧全给。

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

const fuSSLFakeName = "fusslfake"

type fuSSLFake struct{}

func (*fuSSLFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fuSSLFakeName, Type: plugin.TypeProvisioner, Title: "上游证书渠道（内部名）", Version: "0"}
}
func (*fuSSLFake) WithConfig(map[string]string) plugin.Plugin { return &fuSSLFake{} }
func (*fuSSLFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*fuSSLFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*fuSSLFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*fuSSLFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fuSSLFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*fuSSLFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func fuSSLOrder() *plugin.SSLOrder {
	return &plugin.SSLOrder{OrderID: "PC1001", Status: plugin.SSLStatusPending, RawStatus: "pending", Domains: []string{"www.example.com"},
		Raw: map[string]any{"order_id": "PC1001", "price": "99.00", "remark": "上游订单备注 SSLRAW-SECRET"}}
}
func (*fuSSLFake) SSLOrder(context.Context, plugin.ResourceRef) (*plugin.SSLOrder, error) {
	return fuSSLOrder(), nil
}
func (*fuSSLFake) SSLChallenge(context.Context, plugin.ResourceRef) (map[string]any, error) {
	return map[string]any{"type": "dns"}, nil
}
func (*fuSSLFake) SSLVerify(context.Context, plugin.ResourceRef) (*plugin.SSLOrder, error) {
	return fuSSLOrder(), nil
}
func (*fuSSLFake) SSLCertificate(context.Context, plugin.ResourceRef) (*plugin.SSLCertificate, error) {
	return &plugin.SSLCertificate{}, nil
}
func (*fuSSLFake) SSLDownload(context.Context, plugin.ResourceRef) ([]byte, error) { return nil, nil }

func init() { plugin.Register(&fuSSLFake{}) }

func TestUpstreamRawHiddenFromCustomer(t *testing.T) {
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
	if err := globals.PluginManager.SetEnabled(ctx, fuSSLFakeName, true); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), fuSSLFakeName, false) })
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "fu_raw_u_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	tid := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'fu_raw', 1, 1) RETURNING id`, uid)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	ep := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{}'::jsonb, true) RETURNING id`,
		fuSSLFakeName, "国内主控-内部接入点-"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM provisioner_endpoints WHERE id = $1`, ep) })
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "fu_raw_c_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, $2, 1) RETURNING id`, "fu_raw_rt_"+sfx, fuSSLFakeName)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "fu_raw_p_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	sid := id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tid, pid)
	steps = append(steps, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM vm_action_logs WHERE service_instance_id = $1`, sid)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, sid)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, main_ip, os_name,
		power_status, provision_status, provision_error, last_synced_at, raw)
		VALUES ($1, $2, $3, 'ext-1', '203.0.113.24', 'Debian 12', 'running', 'active', $4, NOW(), $5::jsonb)`,
		sid, fuSSLFakeName, ep, `Post "http://10.0.0.8:8080/v1/clouds": HOSTERR-SECRET`,
		`{"specs": {"cpu": 2, "memory": 4}, "cpu": 2, "memory_mb": 4096, "disk_gb": 40,
		  "amount": "88.00", "firstpaymentamount": "88.00", "notes": "上游主机备注 HOSTRAW-SECRET", "node": "hk-node-07", "productid": 233}`); err != nil {
		t.Fatal(err)
	}

	call := func(admin bool, h func(context.Context, *app.RequestContext)) map[string]any {
		t.Helper()
		c := app.NewContext(0)
		c.Params = param.Params{{Key: "id", Value: fmt.Sprint(sid)}}
		cctx := ctx
		if admin {
			cctx = service_instance_service.WithAdminOps(ctx)
		} else {
			c.Set("tenant_id", tid)
		}
		h(cctx, c)
		var r struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		}
		if err := sonic.Unmarshal(c.Response.Body(), &r); err != nil || r.Data == nil {
			t.Fatalf("响应解析失败: %s %v", c.Response.Body(), err)
		}
		return r.Data
	}
	noSecret := func(what string, data map[string]any) {
		t.Helper()
		raw, _ := sonic.MarshalString(data)
		if strings.Contains(raw, "SECRET") || strings.Contains(raw, "10.0.0.8") || strings.Contains(raw, "88.00") ||
			strings.Contains(raw, "99.00") || strings.Contains(raw, "内部") || strings.Contains(raw, "hk-node-07") {
			t.Errorf("%s：客户看到了上游原始数据或内部信息：%s", what, raw)
		}
	}

	// 主机信息
	host := call(false, Host)
	t.Logf("客户 /host：%v", host)
	noSecret("客户 /host", host)
	if r, _ := host["raw"].(map[string]any); r == nil || r["specs"] == nil || r["memory_mb"] == nil || len(r) != 4 {
		t.Errorf("客户 /host 的 raw 应只剩规格和 CPU / 内存 / 硬盘，得到 %v", host["raw"])
	}
	if host["main_ip"] != "203.0.113.24" || host["os_name"] != "Debian 12" || host["power_status"] != "running" {
		t.Errorf("客户 /host 的 IP、系统、电源照旧，得到 %v", host)
	}
	ahost := call(true, Host)
	if r, _ := ahost["raw"].(map[string]any); r["notes"] == nil || ahost["endpoint_title"] == "" || ahost["provision_error"] == "" {
		t.Errorf("管理端 /host 应照旧全给，得到 %v", ahost)
	}

	// 证书订单、触发校验
	for _, v := range []struct {
		name string
		h    func(context.Context, *app.RequestContext)
	}{{"/ssl", SSLOrder}, {"/ssl/verify", SSLVerify}} {
		o := call(false, v.h)
		noSecret("客户 "+v.name, o)
		if o["raw_status"] != "pending" || o["order_id"] != "PC1001" {
			t.Errorf("客户 %s 的订单号、状态照旧，得到 %v", v.name, o)
		}
		if r, _ := call(true, v.h)["raw"].(map[string]any); r["price"] == nil {
			t.Errorf("管理端 %s 应照旧带 raw", v.name)
		}
	}
}
