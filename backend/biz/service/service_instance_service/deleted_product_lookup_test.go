package service_instance_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
)

// 商品被删了实例照样在跑（2.6.0.0 需求表 #13）：实例侧查商品要含已删除——
// 转售同步上游要的开通参数、渠道解析、自动开通、变配校验认的镜像 / 客户参数、商品名都不能丢。
func TestInstanceSide_DeletedProductStillResolved(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var rt, cat, prod, uid, tid, siID int64
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'zjmf', 1) RETURNING id`,
		fmt.Sprintf("v26p_rt_%d", ts)).Scan(&rt))
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status) VALUES ($1, $1, 1) RETURNING id`,
		fmt.Sprintf("v26p_cat_%d", ts)).Scan(&cat))
	must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity,
			max_purchase_quantity, auto_provision, status, provision_params)
		VALUES ($1, $2, $3, $3, '{"billing_type":1}'::jsonb, '0', 1, 9, true, 2, '{"endpoint_id":"7","upstream_product_id":"88"}'::jsonb) RETURNING id`,
		cat, rt, fmt.Sprintf("v26p_prod_%d", ts)).Scan(&prod))
	must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
		fmt.Sprintf("v26p_siu_%d", ts)).Scan(&uid))
	must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'v26p', 1, 1) RETURNING id`, uid).Scan(&tid))
	must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle)
		VALUES ($1, $2, 'x', '{"cpu":2}'::jsonb, 1, 'prepaid', 'monthly') RETURNING id`, tid, prod).Scan(&siID))
	defer func() {
		pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, siID)
		pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
		pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, prod)
		pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
	}()
	// 2.6 以前删除时不拦：商品被删了，实例还在跑
	must2 := func(_ any, err error) { must(err) }
	must2(pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, prod))

	// 存量实例：identifier 就是上游的机器 id（没有主机行、extra 没记渠道，只能靠商品 → 资源类型认渠道）
	si := &entity.ServiceInstance{Id: siID, TenantId: tid, ProductId: prod, BillingCycle: "monthly", Identifier: "vm-123"}
	si.Specs = map[string]any{"cpu": 2}

	req := provisionRequestOf(ctx, si)
	if req.Extra["upstream_product_id"] != "88" || req.Extra["endpoint_id"] != "7" {
		t.Fatalf("转售同步上游要的开通参数丢了：%v", req.Extra)
	}
	if name, ext, ep, ok := resolveProvisioner(ctx, si); !ok || name != "zjmf" || ep != 7 || ext != "vm-123" {
		t.Fatalf("渠道解析：name=%q ep=%d ok=%v", name, ep, ok)
	}
	if name, params, ep := productProvisioner(ctx, prod); name != "zjmf" || ep != 7 || params == nil {
		t.Fatalf("productProvisioner：%q %d %v", name, ep, params)
	}
	if !productAutoProvision(ctx, prod) {
		t.Fatal("已付款的单照样按商品的自动开通设置走")
	}
	if _, driven := customerParamFields(ctx, prod); !driven {
		t.Fatal("变配校验要认得这是挂了渠道的商品（镜像 os、客户参数放行）")
	}
	infos := []*service_instance.ServiceInstanceInfo{{Id: siID, ProductId: prod}}
	enrichInstanceProducts(ctx, infos)
	if infos[0].ProductName != fmt.Sprintf("v26p_prod_%d", ts) {
		t.Fatalf("实例商品名不该是空 / 「-」：%q", infos[0].ProductName)
	}
}
