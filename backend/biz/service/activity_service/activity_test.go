package activity_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestGroupOf(t *testing.T) {
	cases := map[string]string{
		"power.start": "power", "reinstall": "reinstall", "reset-password": "password", "credentials.read": "password",
		"snapshots.rollback": "snapshot", "transfer.in": "transfer", "transfer": "transfer", "webhook:instance.ready": "upstream",
		"actions.reboot_bmc": "plugin", "something": "other",
	}
	for a, want := range cases {
		if got := GroupOf(a); got != want {
			t.Fatalf("GroupOf(%s)=%s want %s", a, got, want)
		}
	}
}

func TestActivityListFiltersAndIsolation(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var undo []func()
	defer func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}()
	must := func(err error) {
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	tenant := func(tag string) int64 {
		var uid, tid int64
		must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("act_t_%s_%d", tag, ts)).Scan(&uid))
		must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'act', 1, 1) RETURNING id`, uid).Scan(&tid))
		undo = append(undo, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE tenant_id = $1`, tid)
			_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tid)
			_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
			_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
		})
		return tid
	}
	ta, tb := tenant("a"), tenant("b")
	var cat int64
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, fmt.Sprintf("act_c_%d", ts)).Scan(&cat))
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	line := func(tag string) (rt, prod int64) {
		must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`, fmt.Sprintf("act_rt_%s_%d", tag, ts)).Scan(&rt))
		must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, rt, fmt.Sprintf("act_p_%s_%d", tag, ts)).Scan(&prod))
		undo = append(undo, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, prod)
			_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
		})
		return
	}
	rtVM, pVM := line("vm")
	rtSSL, pSSL := line("ssl")
	inst := func(tid, prod int64, name string) int64 {
		var id int64
		must(pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid') RETURNING id`, tid, prod, name).Scan(&id))
		return id
	}
	vm := inst(ta, pVM, "web-01")
	cert := inst(ta, pSSL, "证书-01")
	moved := inst(tb, pVM, "B 现在的名字") // 曾经是 A 的，已过户给 B
	other := inst(tb, pVM, "b-01")
	log := func(si, tid int64, actor, name, ip, action string, at time.Time) {
		_, err := pool.Exec(ctx, `INSERT INTO instance_action_logs (service_instance_id, tenant_id, actor_type, actor_id, actor_name, ip, action, params, result, created_at)
			VALUES ($1, $2, $3, 7, $4, $5, $6, '{"action":"start"}'::jsonb, 'ok', $7)`, si, tid, actor, name, ip, action, at)
		must(err)
	}
	now := time.Now()
	log(vm, ta, "user", "alice", "198.51.100.5", "power.start", now.Add(-1*time.Hour))
	log(vm, ta, "admin", "ops-zhang", "203.0.113.9", "reinstall", now.Add(-2*time.Hour))
	log(cert, ta, "user", "alice", "198.51.100.5", "ssl.verify", now.Add(-48*time.Hour))
	log(moved, ta, "system", "", "", "transfer.out", now.Add(-3*time.Hour))
	log(other, tb, "user", "bob", "198.51.100.6", "power.stop", now)

	list, total, ret := List(ctx, Query{TenantID: ta})
	if ret != code.Success || total != 4 {
		t.Fatalf("all: ret=%d total=%d", ret, total)
	}
	for _, it := range list {
		if it.Instance.Id == other {
			t.Fatal("other tenant's log leaked")
		}
		if it.Actor.Type == "admin" && (it.Actor.Name != "平台管理员" || it.Ip != "") {
			t.Fatalf("admin actor must be masked: %+v", it.Actor)
		}
		if it.Instance.Id == moved && (it.Instance.Owned || it.Instance.Name != "") {
			t.Fatalf("transferred instance must hide current name: %+v", it.Instance)
		}
		if it.Instance.Id == vm && (it.Instance.Name != "web-01" || it.Instance.ProductLine == "") {
			t.Fatalf("own instance ref: %+v", it.Instance)
		}
	}
	if _, total, _ := List(ctx, Query{TenantID: ta, ResourceTypeID: rtSSL}); total != 1 {
		t.Fatalf("by product line ssl: %d", total)
	}
	if _, total, _ := List(ctx, Query{TenantID: ta, ResourceTypeID: rtVM}); total != 3 {
		t.Fatalf("by product line vm: %d", total)
	}
	if _, total, _ := List(ctx, Query{TenantID: ta, InstanceID: vm}); total != 2 {
		t.Fatalf("by instance: %d", total)
	}
	if _, total, _ := List(ctx, Query{TenantID: ta, InstanceID: other}); total != 0 {
		t.Fatalf("other tenant's instance id must give nothing: %d", total)
	}
	if l, total, _ := List(ctx, Query{TenantID: ta, Group: "power"}); total != 1 || l[0].ActionLabel != "开机" {
		t.Fatalf("by group power: %d", total)
	}
	if _, total, _ := List(ctx, Query{TenantID: ta, Group: "transfer"}); total != 1 {
		t.Fatalf("by group transfer: %d", total)
	}
	day := now.Format("2006-01-02")
	if _, total, _ := List(ctx, Query{TenantID: ta, Start: now.Add(-24 * time.Hour).Format("2006-01-02 15:04:05"), End: day}); total != 3 {
		t.Fatalf("by time: %d", total)
	}
	if _, _, ret := List(ctx, Query{TenantID: ta, Start: "yesterday"}); ret != code.ActivityTimeRangeInvalid {
		t.Fatalf("bad time: %d", ret)
	}
	if _, _, ret := List(ctx, Query{TenantID: ta, Start: day, End: "2000-01-01"}); ret != code.ActivityTimeRangeInvalid {
		t.Fatalf("end before start: %d", ret)
	}
}
