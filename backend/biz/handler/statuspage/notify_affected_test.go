package statuspage

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// 发故障时勾「通知客户」：所有名下有在用机器的客户都要收到，不看填没填联系邮箱，也没有 500 个的上限（#124 cont-11）。

type incSink struct {
	mu sync.Mutex
	to []string
}

func (f *incSink) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "email", Type: plugin.TypeNotification, Title: "假邮件", Version: "1.0.0"}
}
func (f *incSink) Send(_ context.Context, m plugin.NotifyMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.to = append(f.to, m.To)
	return nil
}
func (f *incSink) count(to string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.to {
		if v == to {
			n++
		}
	}
	return n
}

type incStore struct{}

func (incStore) LoadAll(context.Context) (map[string]plugin.State, error) {
	return map[string]plugin.State{}, nil
}
func (incStore) Save(context.Context, plugin.State) error { return nil }

func TestNotifyAffected_EveryCustomerWithMachine(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pm, err := plugin.NewManager(ctx, incStore{})
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = old })
	mail := &incSink{}
	plugin.Register(mail)
	if err := pm.SetEnabled(ctx, "email", true); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := globals.DB.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	id := func(sql string, args ...any) (v int64) {
		t.Helper()
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}

	tag := fmt.Sprintf("incnt%d", time.Now().UnixNano())
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, tag)
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`, tag)
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, $3, $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, rt, tag)
	// 501 个没填任何联系方式的客户，加上三个有代表性的
	exec(`WITH u AS (INSERT INTO users (username, password, status) SELECT $1::text || '_' || g, '', 1 FROM generate_series(1, 501) g RETURNING id),
	           tn AS (INSERT INTO tenants (user_id, name, type, status) SELECT id, $1::text, 1, 1 FROM u RETURNING id)
	      INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) SELECT id, $2, $1::text, '{}'::jsonb, 1, 'prepaid' FROM tn`, tag, pid)
	one := func(name, accountEmail, contactEmail string, machine bool) int64 {
		uid := id(`INSERT INTO users (username, password, status, email) VALUES ($1, '', 1, $2) RETURNING id`, tag+name, accountEmail)
		tid := id(`INSERT INTO tenants (user_id, name, type, status, contact_email) VALUES ($1, $2, 1, 1, NULLIF($3, '')) RETURNING id`, uid, tag, contactEmail)
		if machine {
			exec(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid')`, tid, pid, tag)
		}
		return tid
	}
	registered := one("reg", tag+"reg@example.com", "", true)
	finance := one("fin", tag+"fin@example.com", tag+"finance@example.com", true)
	idle := one("idle", tag+"idle@example.com", tag+"idle@example.com", false)
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM tenant_messages WHERE tenant_id IN (SELECT id FROM tenants WHERE name = $1)`,
			`DELETE FROM notification_logs WHERE tenant_id IN (SELECT id FROM tenants WHERE name = $1)`,
			`DELETE FROM service_instances WHERE name = $1`,
			`DELETE FROM tenants WHERE name = $1`,
			`DELETE FROM users WHERE starts_with(username, $1)`,
			`DELETE FROM products WHERE code = $1`,
			`DELETE FROM cloud_resource_types WHERE code = $1`,
			`DELETE FROM product_categories WHERE code = $1`,
		} {
			if _, err := globals.DB.Pool.Exec(ctx, q, tag); err != nil {
				t.Logf("清理 %s: %v", q, err)
			}
		}
	})

	notifyAffected(ctx, "机房网络故障", "正在处理")

	inbox := func(tid int64) int64 {
		return id(`SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1`, tid)
	}
	if n := id(`SELECT COUNT(*) FROM tenant_messages m JOIN tenants t ON t.id = m.tenant_id WHERE t.name = $1`, tag); n != 503 {
		t.Errorf("503 个有在用机器的客户，站内信写了 %d 条", n)
	}
	if inbox(registered) != 1 || mail.count(tag+"reg@example.com") != 1 {
		t.Errorf("只有注册邮箱的客户：站内信 %d 条、邮件 %d 封，应该各 1", inbox(registered), mail.count(tag+"reg@example.com"))
	}
	if inbox(finance) != 1 || mail.count(tag+"finance@example.com") != 1 || mail.count(tag+"fin@example.com") != 0 {
		t.Errorf("对照：填了联系邮箱的客户应该只发到联系邮箱")
	}
	if inbox(idle) != 0 || mail.count(tag+"idle@example.com") != 0 {
		t.Errorf("对照：没有在用机器的客户不该收到")
	}
}
