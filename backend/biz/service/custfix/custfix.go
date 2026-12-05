// Package custfix 「客户端 / 开放接口不返回管理员和内部字段」几条集成测试的公共夹具（只给 *_test.go 用，不被业务代码引用）。
//
// 2.5.0.3 热修摘这几条测试时用：main 上它们用的是第三步才有的 route_policy/routefix（要求库里有线路的表，
// 2.5.0.x 没有，会整条跳过）。这里只留它们用到的那几样：建用户 + 租户、建上架商品、拼带身份的请求上下文，
// 不碰任何线路的表。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL），连不上就跳过。每个夹具建的数据带随机后缀，测试结束按相反顺序删干净。
package custfix

import (
	"context"
	"fmt"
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

// New 连库；连不上就跳过。
func New(t testing.TB) *Fix {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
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

// Tenant 一个用户 + 租户（实名已认证）。
func (f *Fix) Tenant(name string) (userID, tenantID int64) {
	userID = f.ID(`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`, "cf_"+name+"_"+f.Sfx)
	tenantID = f.ID(`INSERT INTO tenants (user_id, name, type, status, real_name_status) VALUES ($1, $2, 1, 1, 1) RETURNING id`,
		userID, "客户字段测试-"+name+"-"+f.Sfx)
	f.Later(fmt.Sprintf(`DELETE FROM users WHERE id = %d`, userID))
	f.Later(fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tenantID))
	// 租户名下的订单、实例一并清掉（后登记先执行）
	f.Later(fmt.Sprintf(`DELETE FROM orders WHERE tenant_id = %d`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM service_instances WHERE tenant_id = %d`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM provision_tasks WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = %d)`, tenantID))
	f.Later(fmt.Sprintf(`DELETE FROM cart_items WHERE tenant_id = %d`, tenantID))
	return
}

// Product 一个上架商品：资源类型插件 = provisioner（"manual" = 手工交付），开通参数 = params，
// 月付 prepaid 方案基础价 price。
func (f *Fix) Product(provisioner string, params map[string]any, price string) int64 {
	cat := f.ID(`INSERT INTO product_categories (name, code, sort_order, status) VALUES ('客户字段测试', $1, 0, 1) RETURNING id`, "cfcat-"+f.Sfx+fmt.Sprint(len(f.cleanup)))
	crt := f.ID(`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1, '客户字段测试渠道', $2, 0, 1) RETURNING id`,
		"cfcrt-"+f.Sfx+fmt.Sprint(len(f.cleanup)), provisioner)
	if params == nil {
		params = map[string]any{}
	}
	raw, _ := sonic.MarshalString(params)
	pid := f.ID(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity,
		max_purchase_quantity, auto_provision, sort_order, status, provision_params)
		VALUES ($1, $2, '客户字段测试商品', $3, '["prepaid"]'::jsonb, '0', 1, 999, true, 0, 1, $4::jsonb) RETURNING id`,
		cat, crt, "cfp-"+f.Sfx+fmt.Sprint(len(f.cleanup)), raw)
	f.ID(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '月付', 'prepaid', 'monthly', $2, 'CNY', 10, 1) RETURNING id`, pid, price)
	f.Later(fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id = %d`, crt))
	f.Later(fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat))
	f.Later(fmt.Sprintf(`DELETE FROM products WHERE id = %d`, pid))
	f.Later(fmt.Sprintf(`DELETE FROM pricing_plans WHERE product_id = %d`, pid))
	return pid
}

// Req 一个带用户身份和租户的请求上下文（等同经过 JWT + TenantResolver 中间件）。
func (f *Fix) Req(userID, tenantID int64) *app.RequestContext {
	c := app.NewContext(0)
	c.Set("JWT_PAYLOAD", hzjwt.MapClaims{middleware.IdentityKeyUserID: float64(userID), middleware.IdentityKeyUsername: "cf"})
	c.Set("tenant_id", tenantID)
	return c
}
