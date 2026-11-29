package admininst

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

// 回归（越权）：用户端 /api/v1/service-instances/:id/{logs,actions,actions/:key} 复用本包 handler，
// instanceOf 曾经不校验归属——任何登录用户改个 id 就能读别人实例的操作日志、执行插件动作。
func TestInstanceOfChecksTenantOutsideAdminOps(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var uid, tid, cat, rt, pid, sid int64
	steps := []func(){}
	defer func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	}()
	must := func(err error) {
		if err != nil {
			t.Skipf("setup: %v", err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("ai_t_%d", ts)).Scan(&uid))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'ai_t', 1, 1) RETURNING id`, uid).Scan(&tid))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid) })
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, fmt.Sprintf("ai_t_c_%d", ts)).Scan(&cat))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`, fmt.Sprintf("ai_t_rt_%d", ts)).Scan(&rt))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, rt, fmt.Sprintf("ai_t_p_%d", ts)).Scan(&pid))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tid, pid).Scan(&sid))
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, sid) })

	req := func(tenant any) *app.RequestContext {
		c := app.NewContext(0)
		c.Params = append(c.Params, param.Param{Key: "id", Value: fmt.Sprint(sid)})
		if tenant != nil {
			c.Set("tenant_id", tenant)
		}
		return c
	}
	if instanceOf(ctx, req(tid)) == nil {
		t.Fatal("owner must get the instance")
	}
	if instanceOf(ctx, req(tid+1000000)) != nil {
		t.Fatal("other tenant must not get the instance")
	}
	if instanceOf(ctx, req(nil)) != nil {
		t.Fatal("no tenant context must not get the instance")
	}
	if instanceOf(service_instance_service.WithAdminOps(ctx), req(nil)) == nil {
		t.Fatal("admin ops must get any instance")
	}
}
