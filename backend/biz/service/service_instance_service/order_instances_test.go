package service_instance_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// 开通结果页：一张订单（购物车一次买两台）开出来的实例，按明细顺序；规格去掉密码；别人的单 = 订单不存在；
// 还没建出实例的明细不返回。
func TestOrderInstances(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()

	var domain, si2, order, other int64
	if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (code, name, type, status, sort_order) VALUES ($1, '美国 洛杉矶', 'region', 1, 0) RETURNING id`,
		fmt.Sprintf("oi_t_d_%d", ts)).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM resource_domains WHERE id = $1`, domain)
	if _, err := pool.Exec(ctx, `UPDATE service_instances SET domain_id = $2 WHERE id = $1`, fx.instanceId, domain); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `UPDATE service_instances SET domain_id = NULL WHERE id = $1`, fx.instanceId)
	// 第二台：刚开通、还是待开通（status 0）
	if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle)
		VALUES ($1, $2, 'second', '{}'::jsonb, 0, 'prepaid', 'monthly') RETURNING id`, fx.tenantId, fx.productId).Scan(&si2); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, si2)
	if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, main_ip, os_name) VALUES ($1, '192.0.2.10', 'AlmaLinux-8.8-x64')`, fx.instanceId); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, fx.instanceId)

	mkOrder := func(tenant int64, tag string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'new', 1) RETURNING id`,
			tenant, fmt.Sprintf("OI%s%d", tag, ts)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	var otherUser, otherTenant int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
		fmt.Sprintf("oi_t_u_%d", ts)).Scan(&otherUser); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'oi_other', 1, 1) RETURNING id`, otherUser).Scan(&otherTenant); err != nil {
		t.Fatal(err)
	}
	order = mkOrder(fx.tenantId, "A")
	other = mkOrder(otherTenant, "B")
	defer func() { // 先明细、再订单、再租户：外键顺序
		pool.Exec(ctx, `DELETE FROM order_items WHERE order_id = ANY($1)`, []int64{order, other})
		pool.Exec(ctx, `DELETE FROM orders WHERE id = ANY($1)`, []int64{order, other})
		pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, otherTenant)
		pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, otherUser)
	}()
	item := func(orderID int64, si any, specs string) {
		if _, err := pool.Exec(ctx, `INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot,
			unit_price, amount, type, billing_type, billing_cycle) VALUES ($1, $2, $3, '美国双ISP住宅大带宽 - B', $4::jsonb, '{}'::jsonb, 10, 10, 'new', 'prepaid', 'monthly')`,
			orderID, si, fx.productId, specs); err != nil {
			t.Fatal(err)
		}
	}
	item(order, fx.instanceId, `{"cpu":"2","memory":"4096","root_password":"secret-x","login":{"password":"y","user":"root"}}`)
	item(order, si2, `{"cpu":"4"}`)
	item(order, nil, `{"cpu":"8"}`) // 还没建出实例
	item(other, fx.instanceId, `{}`)
	if _, ret := productline_service.AssignChannel(ctx, fx.resourceTypeId, productline_service.KindVM); ret != code.Success {
		t.Fatalf("assign: %d", ret)
	}
	defer pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, fmt.Sprintf("rt-%d", fx.resourceTypeId))

	list, ret := OrderInstances(ctx, fx.tenantId, order)
	if ret != code.Success || len(list) != 2 {
		t.Fatalf("order instances: %d %+v", ret, list)
	}
	a, b := list[0], list[1]
	if a.Id != fx.instanceId || b.Id != si2 || b.Status != 0 {
		t.Fatalf("order / status: %+v %+v", a, b)
	}
	if a.ProductLine != productline_service.KindVM || a.DomainName != "美国 洛杉矶" || a.MainIp != "192.0.2.10" || a.OsName != "AlmaLinux-8.8-x64" ||
		a.ProductName != "美国双ISP住宅大带宽 - B" || a.BillingType != 1 || a.InstanceNo == "" {
		t.Fatalf("fields: %+v", a)
	}
	if _, has := a.Specs["root_password"]; has || a.Specs["cpu"] != "2" {
		t.Fatalf("specs must drop passwords: %v", a.Specs)
	}
	if login, _ := a.Specs["login"].(map[string]any); login == nil || login["password"] != nil || login["user"] != "root" {
		t.Fatalf("nested password must be dropped: %v", a.Specs["login"])
	}
	if b.BillingCycle != 1 {
		t.Fatalf("billing cycle code: %+v", b)
	}
	// 别人的订单：订单不存在
	if _, ret := OrderInstances(ctx, fx.tenantId, other); ret != code.OrderNotFound {
		t.Fatalf("other tenant order: %d", ret)
	}
	if _, ret := OrderInstances(ctx, fx.tenantId, 999999999); ret != code.OrderNotFound {
		t.Fatalf("missing order: %d", ret)
	}
}
