// Package routefix 线路相关集成测试的公共夹具（只给 *_test.go 用，不被业务代码引用）。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）且已迁移线路的表，连不上或表没建就跳过。
// 每个夹具建的数据带随机后缀，测试结束按相反顺序删干净。
package routefix

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzjwt "github.com/hertz-contrib/jwt"
)

// Fix 一次测试的夹具。
type Fix struct {
	T       testing.TB
	Ctx     context.Context
	Sfx     string
	cleanup []string
}

// New 连库、确认线路的表已建；不满足就跳过。
func New(t testing.TB) *Fix {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	var one int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM routes LIMIT 1`).Scan(&one); err != nil && !strings.Contains(err.Error(), "no rows") {
		t.Skipf("skip: 线路的表还没迁移: %v", err)
	}
	f := &Fix{T: t, Ctx: ctx, Sfx: fmt.Sprintf("%d", time.Now().UnixNano()%1e10)}
	t.Cleanup(func() {
		// 按登记的相反顺序删；有外键先后对不上的（订单引用商品等）多跑几遍，直到删不动为止
		pending := make([]string, 0, len(f.cleanup))
		for i := len(f.cleanup) - 1; i >= 0; i-- {
			pending = append(pending, f.cleanup[i])
		}
		for pass := 0; pass < 4 && len(pending) > 0; pass++ {
			var failed []string
			for _, q := range pending {
				if _, err := globals.DB.Pool.Exec(ctx, q); err != nil {
					failed = append(failed, q)
				}
			}
			pending = failed
		}
		for _, q := range pending {
			t.Logf("清理失败（忽略）: %s", q)
		}
	})
	return f
}

// Exec 执行一句 SQL，失败即终止测试。
func (f *Fix) Exec(sql string, args ...any) {
	f.T.Helper()
	if _, err := globals.DB.Pool.Exec(f.Ctx, sql, args...); err != nil {
		f.T.Fatalf("%s: %v", sql, err)
	}
}

// ID 执行一句返回 id 的 SQL。
func (f *Fix) ID(sql string, args ...any) int64 {
	f.T.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.Ctx, sql, args...).Scan(&id); err != nil {
		f.T.Fatalf("%s: %v", sql, err)
	}
	return id
}

// Later 测试结束时执行的清理 SQL（按登记的相反顺序）。
func (f *Fix) Later(sql string) { f.cleanup = append(f.cleanup, sql) }

// Tenant 一个用户 + 租户（已实名，免得被可用区实名检查干扰）。
func (f *Fix) Tenant(name string) (userID, tenantID int64) {
	userID = f.ID(`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`, "rt_"+name+"_"+f.Sfx)
	tenantID = f.ID(`INSERT INTO tenants (user_id, name, type, status, real_name_status) VALUES ($1, $2, 1, 1, 1) RETURNING id`,
		userID, "线路测试-"+name+"-"+f.Sfx)
	f.Later(fmt.Sprintf(`DELETE FROM users WHERE id = %d`, userID))
	f.Later(fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tenantID))
	// 租户名下的订单、实例、续费单一并清掉（后登记先执行）
	f.Later(fmt.Sprintf(`DELETE FROM orders WHERE tenant_id = %d`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM service_instances WHERE tenant_id = %d`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM service_instance_routes WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM provision_tasks WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM cart_items WHERE tenant_id = %d`, tenantID))
	return
}

// Reseller 把租户设成已审核的代理商（resellers.status = 2）。
func (f *Fix) Reseller(tenantID int64) {
	level := f.ID(`INSERT INTO reseller_levels (name, discount, status) VALUES ($1, 1, 1) RETURNING id`, "线路测试等级-"+f.Sfx)
	f.Exec(`INSERT INTO resellers (reseller_no, tenant_id, level_id, status) VALUES ($1, $2, $3, 2)`,
		fmt.Sprintf("RT%s%d", f.Sfx, tenantID), tenantID, level)
	f.Later(fmt.Sprintf(`DELETE FROM reseller_levels WHERE id = %d`, level))
	f.Later(fmt.Sprintf(`DELETE FROM resellers WHERE tenant_id = %d`, tenantID))
}

// Product 一个上架商品：资源类型插件 = provisioner（"manual" = 手工交付），开通参数 = params（可含 endpoint_id），
// 月付 prepaid 方案基础价 price。
func (f *Fix) Product(provisioner string, params map[string]any, price string) int64 {
	cat := f.ID(`INSERT INTO product_categories (name, code, sort_order, status) VALUES ('线路测试', $1, 0, 1) RETURNING id`, "rtcat-"+f.Sfx+fmt.Sprint(len(f.cleanup)))
	crt := f.ID(`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1, '线路测试渠道', $2, 0, 1) RETURNING id`,
		"rtcrt-"+f.Sfx+fmt.Sprint(len(f.cleanup)), provisioner)
	if params == nil {
		params = map[string]any{}
	}
	raw, _ := sonic.MarshalString(params)
	pid := f.ID(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity,
		max_purchase_quantity, auto_provision, sort_order, status, provision_params)
		VALUES ($1, $2, '线路测试商品', $3, '["prepaid"]'::jsonb, '0', 1, 999, true, 0, 1, $4::jsonb) RETURNING id`,
		cat, crt, "rtp-"+f.Sfx+fmt.Sprint(len(f.cleanup)), raw)
	f.ID(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '月付', 'prepaid', 'monthly', $2, 'CNY', 10, 1) RETURNING id`, pid, price)
	f.Later(fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id = %d`, crt))
	f.Later(fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat))
	f.Later(fmt.Sprintf(`DELETE FROM products WHERE id = %d`, pid))
	f.Later(fmt.Sprintf(`DELETE FROM pricing_plans WHERE product_id = %d`, pid))
	f.Later(fmt.Sprintf(`DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = %d)`, pid))
	f.Later(fmt.Sprintf(`DELETE FROM spec_templates WHERE product_id = %d`, pid))
	f.Later(fmt.Sprintf(`DELETE FROM product_routes WHERE product_id = %d`, pid))
	return pid
}

// SelectSpec 给商品加一个下拉规格（code，选项值 values）。
func (f *Fix) SelectSpec(productID int64, code string, values ...string) {
	tid := f.ID(`INSERT INTO spec_templates (product_id, name, code, input_type, required, sort_order, status)
		VALUES ($1, $2, $2, 'select', false, 0, 1) RETURNING id`, productID, code)
	for i, v := range values {
		f.Exec(`INSERT INTO spec_options (template_id, label, value, sort_order, status) VALUES ($1, $2, $3, $4, 1)`,
			tid, code+"-"+v, v, i)
	}
}

// Endpoint 一个接入点。
func (f *Fix) Endpoint(plugin string) int64 {
	id := f.ID(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{}'::jsonb, true) RETURNING id`,
		plugin, fmt.Sprintf("线路测试接入点-%s-%d", f.Sfx, len(f.cleanup)))
	f.Later(fmt.Sprintf(`DELETE FROM provisioner_endpoints WHERE id = %d`, id))
	return id
}

// Region 一个地域。
func (f *Fix) Region(name string) int64 {
	id := f.ID(`INSERT INTO resource_domains (code, name, type, status) VALUES ($1, $2, 'region', 1) RETURNING id`,
		"rtrg-"+f.Sfx+fmt.Sprint(len(f.cleanup)), name)
	f.Later(fmt.Sprintf(`DELETE FROM resource_domains WHERE id = %d`, id))
	return id
}

// Zone 一个可用区，endpointID > 0 时绑定接入点。
func (f *Fix) Zone(region int64, name string, endpointID int64) int64 {
	id := f.ID(`INSERT INTO resource_domains (parent_id, code, name, type, status) VALUES ($1, $2, $3, 'zone', 1) RETURNING id`,
		region, "rtzn-"+f.Sfx+fmt.Sprint(len(f.cleanup)), name)
	f.Exec(`INSERT INTO zone_settings (zone_id, endpoint_id) VALUES ($1, $2)`, id, endpointID)
	f.Later(fmt.Sprintf(`DELETE FROM resource_domains WHERE id = %d`, id))
	f.Later(fmt.Sprintf(`DELETE FROM zone_settings WHERE zone_id = %d`, id))
	return id
}

// Route 一条线路（四个开关全开、不限、启用），params 是上游参数。
func (f *Fix) Route(zone int64, name string, params map[string]string) int64 {
	if params == nil {
		params = map[string]string{}
	}
	raw, _ := sonic.MarshalString(params)
	id := f.ID(`INSERT INTO routes (zone_id, name, code, upstream_params) VALUES ($1, $2, $3, $4::jsonb) RETURNING id`,
		zone, name, "rt-"+f.Sfx+"-"+fmt.Sprint(len(f.cleanup)), raw)
	f.Later(fmt.Sprintf(`DELETE FROM routes WHERE id = %d`, id))
	f.Later(fmt.Sprintf(`DELETE FROM product_routes WHERE route_id = %d`, id))
	return id
}

// Tick 直接把线路勾给商品（绕过限制校验，用来造「事后变化」的场景）。
func (f *Fix) Tick(productID int64, routeIDs ...int64) {
	for i, r := range routeIDs {
		f.Exec(`INSERT INTO product_routes (product_id, route_id, sort_order) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, productID, r, i)
	}
}

// Req 一个带用户身份和租户的请求上下文（等同经过 JWT + TenantResolver 中间件）。
func (f *Fix) Req(userID, tenantID int64) *app.RequestContext {
	c := app.NewContext(0)
	c.Set("JWT_PAYLOAD", hzjwt.MapClaims{middleware.IdentityKeyUserID: float64(userID), middleware.IdentityKeyUsername: "rt"})
	c.Set("tenant_id", tenantID)
	return c
}
