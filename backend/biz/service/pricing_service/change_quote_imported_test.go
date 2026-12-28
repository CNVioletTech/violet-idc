package pricing_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/internal/globals"
)

// 迁移来的历史续费单只是留底，不算这台机器在本平台买过的期数；本平台自己的续费单照算。
func TestPrepaidStretches_SkipsImportedOrders(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx, pool := context.Background(), globals.DB.Pool
	tag := fmt.Sprintf("pst_%d", time.Now().UnixNano())
	insert := func(table, sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, "INSERT INTO "+table+" "+sql+" RETURNING id", args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM "+table+" WHERE id = $1", id) })
		return id
	}
	cat := insert("product_categories", `(name, code, status, sort_order) VALUES ($1, $1, 1, 0)`, tag)
	rt := insert("cloud_resource_types", `(name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1)`, tag)
	pid := insert("products", `(category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 1)`, cat, rt, tag)
	uid := insert("users", `(username, password, status, permission) VALUES ($1, 'x', 1, 2)`, tag)
	tid := insert("tenants", `(user_id, name, type, status) VALUES ($1, $2, 1, 1)`, uid, tag)
	si := insert("service_instances", `(tenant_id, product_id, name, specs, billing_type, billing_cycle, status) VALUES ($1, $2, $3, '{}'::jsonb, 'prepaid', 'monthly', 1)`, tid, pid, tag)
	renew := func(no, extra, snapshot string, qty int) {
		oid := insert("orders", `(tenant_id, order_no, type, status, paid_at, extra) VALUES ($1, $2, 'renew', 1, NOW(), $3::jsonb)`, tid, tag+no, extra)
		insert("order_items", `(order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot, quantity, unit_price, amount, type, billing_type)
			VALUES ($1, $2, $3, 'x', '{}'::jsonb, $4::jsonb, $5, 100, 100, 'renew', 'prepaid')`, oid, si, pid, snapshot, qty)
	}
	renew("a", `{"imported": true}`, `{}`, 1)
	renew("b", `{}`, `{"discount": "0.85"}`, 12)
	got, err := prepaidStretches(ctx, globals.DB.Pool, &entity.ServiceInstance{Id: si, ProductId: pid}, renewal_policy.Pending{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].periods != 12 || !got[0].rate.Equal(dec("0.85")) {
		t.Errorf("只应当算本平台自己的那一单，得到 %+v", got)
	}
}
