package product_service

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// 商品已有实例时，不许换到对接模块不同的资源类型（换了开通、续费会走错插件）；同模块之间换照旧放行。
func TestUpdateProduct_ResourceTypeLockedByInstances(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)
	pool := globals.DB.Pool

	var prov string
	if err := pool.QueryRow(ctx, `SELECT provisioner_type FROM cloud_resource_types WHERE id = $1`, tc.crtID).Scan(&prov); err != nil {
		t.Fatal(err)
	}
	mkRT := func(tag, p string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, $2, 1) RETURNING id`,
			fmt.Sprintf("svc_crt_%s_%d", tag, tc.ts), p).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, id) }) // 商品已在 teardown 换回原类型
		return id
	}
	same := mkRT("same", prov)                 // 同对接模块（如两个魔方云接入点）
	diff := mkRT("diff", prov+"_other_module") // 不同对接模块（如老财务）
	move := func(rt int64) int {
		_, ret := s.UpdateProduct(ctx, c, &product.UpdateProductReq{Id: tc.prodID, ResourceTypeId: &rt})
		return ret
	}

	// 没有实例：随便换
	if ret := move(diff); ret != code.ProductSuccess {
		t.Fatalf("no instances, move to other module: %d", ret)
	}
	if ret := move(tc.crtID); ret != code.ProductSuccess {
		t.Fatalf("move back: %d", ret)
	}

	var uid, tid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
		fmt.Sprintf("svc_u_%d", tc.ts)).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'svc', 1, 1) RETURNING id`, uid).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	// defer 而不是 t.Cleanup：要赶在 teardownProductTest（删商品）之前删掉实例，否则外键挡住
	defer func() {
		pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tid)
		pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()
	if _, err := pool.Exec(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid')`,
		tid, tc.prodID); err != nil {
		t.Fatal(err)
	}

	// 有实例：换到不同模块拦下，资源类型不变；同模块照旧能换
	if ret := move(diff); ret != code.ProductResourceLocked {
		t.Fatalf("with instances, move to other module must be refused: %d", ret)
	}
	var now int64
	_ = pool.QueryRow(ctx, `SELECT resource_type_id FROM products WHERE id = $1`, tc.prodID).Scan(&now)
	if now != tc.crtID {
		t.Fatalf("resource type changed despite refusal: %d", now)
	}
	if ret := move(same); ret != code.ProductSuccess {
		t.Fatalf("same module move: %d", ret)
	}
	if ret := move(tc.crtID); ret != code.ProductSuccess {
		t.Fatalf("move back: %d", ret)
	}
}
