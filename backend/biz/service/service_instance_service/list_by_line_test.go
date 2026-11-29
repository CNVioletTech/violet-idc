package service_instance_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// 新控制台每条产品线一页实例列表：resource_type_id 只返回该资源类型商品下的实例，且仍按租户隔离。
func TestListServiceInstanceByProductLine(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()

	var rt2, p2, si2 int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`,
		fmt.Sprintf("si_t_rt2_%d", ts)).Scan(&rt2); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt2)
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		fx.categoryId, rt2, fmt.Sprintf("si_t_p2_%d", ts)).Scan(&p2); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, p2)
	if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'line2', '{}'::jsonb, 4, 'prepaid') RETURNING id`,
		fx.tenantId, p2).Scan(&si2); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, si2)

	c := app.NewContext(1)
	c.Set("tenant_id", fx.tenantId)
	list := func(rt int64, exclude bool) []int64 {
		t.Helper()
		resp, ret := Get().ListServiceInstance(ctx, c, &service_instance.ListServiceInstanceReq{Page: 1, Limit: 50, ResourceTypeId: &rt, ExcludeTerminated: exclude})
		if ret != code.Success {
			t.Fatalf("list: %d", ret)
		}
		ids := []int64{}
		for _, it := range resp.List {
			ids = append(ids, it.Id)
		}
		return ids
	}
	if got := list(fx.resourceTypeId, false); len(got) != 1 || got[0] != fx.instanceId {
		t.Fatalf("line 1: %v", got)
	}
	if got := list(rt2, false); len(got) != 1 || got[0] != si2 {
		t.Fatalf("line 2 (terminated shown by default): %v", got)
	}
	if got := list(rt2, true); len(got) != 0 {
		t.Fatalf("line 2 with exclude_terminated: %v", got)
	}
	// 别的租户同一条线看不到这些实例
	c2 := app.NewContext(1)
	c2.Set("tenant_id", fx.tenantId+1000000)
	rt := fx.resourceTypeId
	resp, _ := Get().ListServiceInstance(ctx, c2, &service_instance.ListServiceInstanceReq{Page: 1, Limit: 50, ResourceTypeId: &rt})
	if resp != nil && len(resp.List) != 0 {
		t.Fatalf("other tenant sees %d instances", len(resp.List))
	}
}
