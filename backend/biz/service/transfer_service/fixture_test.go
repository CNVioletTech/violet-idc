package transfer_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// trFixture A（所有者 ua + 只读子账号 ra）、B（所有者 ub，带邮箱手机）、
// C（所有者 uc + 子账号 mc，用来测"对方是别家子账号"）。
// 一个商品，实例由 inst() 按需创建在 A 名下（默认：运行中、包年包月、正常计费）。
type trFixture struct {
	ua, ra, ub, uc, mc int64
	ta, tb, tc         int64
	product            int64
	bName, bEmail      string
	bPhone             string
	cleanup            func()
	undo               []func()
	t                  *testing.T
	ts                 int64
}

func setupTR(t *testing.T) *trFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	fx := &trFixture{t: t, ts: time.Now().UnixNano()}
	fx.cleanup = func() {
		for i := len(fx.undo) - 1; i >= 0; i-- {
			fx.undo[i]()
		}
	}
	// 测试期间站点开关强制打开，结束还原
	prevOn := Enabled(ctx)
	_ = SetEnabled(ctx, true)
	fx.undo = append(fx.undo, func() { _ = SetEnabled(ctx, prevOn) })

	user := func(tag, email, phone string) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (username, password, status, permission, email, phone) VALUES ($1, 'hash:disabled', 1, 2, NULLIF($2, ''), NULLIF($3, '')) RETURNING id`,
			fmt.Sprintf("tr_t_%s_%d", tag, fx.ts), email, phone).Scan(&id); err != nil {
			fx.cleanup()
			t.Skipf("setup user: %v", err)
		}
		fx.undo = append(fx.undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id) })
		return id
	}
	tenant := func(owner int64, tag string) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
			owner, fmt.Sprintf("测试客户%s%d", tag, fx.ts%100000)).Scan(&id); err != nil {
			fx.cleanup()
			t.Fatalf("setup tenant: %v", err)
		}
		fx.undo = append(fx.undo, func() {
			for _, q := range []string{
				`DELETE FROM instance_transfers WHERE from_tenant_id = $1 OR to_tenant_id = $1`,
				`DELETE FROM tenant_messages WHERE tenant_id = $1`,
				`DELETE FROM notification_logs WHERE tenant_id = $1`,
				`DELETE FROM instance_action_logs WHERE tenant_id = $1`,
				`DELETE FROM invoice_items WHERE invoice_id IN (SELECT id FROM invoices WHERE tenant_id = $1)`,
				`DELETE FROM invoices WHERE tenant_id = $1`,
				`DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE tenant_id = $1)`,
				`DELETE FROM orders WHERE tenant_id = $1`,
				`DELETE FROM provision_tasks WHERE tenant_id = $1`,
				`DELETE FROM service_instances WHERE tenant_id = $1`,
				`DELETE FROM resellers WHERE tenant_id = $1`,
				`DELETE FROM tenant_members WHERE tenant_id = $1`,
				`DELETE FROM tenants WHERE id = $1`,
			} {
				_, _ = pool.Exec(ctx, q, id)
			}
		})
		return id
	}
	fx.bName = fmt.Sprintf("tr_t_b_%d", fx.ts)
	fx.bEmail = fmt.Sprintf("tr.b.%d@Example.com", fx.ts)
	fx.bPhone = fmt.Sprintf("199%08d", fx.ts%100000000)
	fx.ua, fx.ra = user("a", "", ""), user("ra", "", "")
	fx.ub = user("b", fx.bEmail, fx.bPhone)
	fx.uc, fx.mc = user("c", "", ""), user("mc", "", "")
	fx.ta, fx.tb, fx.tc = tenant(fx.ua, "A"), tenant(fx.ub, "B"), tenant(fx.uc, "C")
	for _, m := range []struct{ tenant, user int64 }{{fx.ta, fx.ra}, {fx.tc, fx.mc}} {
		if _, err := pool.Exec(ctx, `INSERT INTO tenant_members (tenant_id, user_id, role, created_by) VALUES ($1, $2, 'readonly', 0)`, m.tenant, m.user); err != nil {
			fx.cleanup()
			t.Fatalf("member: %v", err)
		}
	}

	var cat, rt int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`,
		fmt.Sprintf("tr_t_cat_%d", fx.ts)).Scan(&cat); err != nil {
		fx.cleanup()
		t.Fatalf("cat: %v", err)
	}
	fx.undo = append(fx.undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'noop', 1) RETURNING id`,
		fmt.Sprintf("tr_t_rt_%d", fx.ts)).Scan(&rt); err != nil {
		fx.cleanup()
		t.Fatalf("rt: %v", err)
	}
	fx.undo = append(fx.undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	if err := pool.QueryRow(ctx, `
		INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles, setup_fee,
		                      min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		VALUES ($1, $2, '过户测试机', $3, '["prepaid"]'::jsonb, '["monthly"]'::jsonb, 0, 1, 999, true, 1) RETURNING id`,
		cat, rt, fmt.Sprintf("tr_t_p_%d", fx.ts)).Scan(&fx.product); err != nil {
		fx.cleanup()
		t.Fatalf("product: %v", err)
	}
	fx.undo = append(fx.undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, fx.product) })
	return fx
}

// inst 在 A 名下建一台实例；mutate 用 SQL 片段改默认值（如 "status = 2"）。
func (fx *trFixture) inst(mutate string) int64 {
	fx.t.Helper()
	ctx := context.Background()
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type, billing_cycle,
		                               current_price, auto_renew, purchased_at, expires_at, next_billing_at)
		VALUES ($1, $2, $3, $4, '{"cpu":2}'::jsonb, 1, 'prepaid', 'monthly', '59.90', true, NOW(), NOW() + INTERVAL '20 days', NOW() + INTERVAL '20 days')
		RETURNING id`, fx.ta, fx.product, fmt.Sprintf("过户机-%d", time.Now().UnixNano()%100000),
		fmt.Sprintf("INS%d", time.Now().UnixNano())).Scan(&id); err != nil {
		fx.t.Fatalf("instance: %v", err)
	}
	if mutate != "" {
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE service_instances SET `+mutate+` WHERE id = $1`, id); err != nil {
			fx.t.Fatalf("mutate instance: %v", err)
		}
	}
	return id
}

// order 给实例挂一张订单（status / extra 可定制）。
func (fx *trFixture) order(si int64, status int, extra string) int64 {
	fx.t.Helper()
	ctx := context.Background()
	var oid int64
	if extra == "" {
		extra = "{}"
	}
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, paid_amount, extra)
		VALUES ($1, $2, 'renew', $3, 59.90, 59.90, 0, $4::jsonb) RETURNING id`,
		fx.ta, fmt.Sprintf("TRT%d", time.Now().UnixNano()), status, extra).Scan(&oid); err != nil {
		fx.t.Fatalf("order: %v", err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot,
		                         quantity, unit_price, amount, type, billing_type, billing_cycle)
		VALUES ($1, $2, $3, 'x', '{}'::jsonb, '{}'::jsonb, 1, 59.90, 59.90, 'renew', 'prepaid', 'monthly')`,
		oid, si, fx.product); err != nil {
		fx.t.Fatalf("order item: %v", err)
	}
	return oid
}

// refund 给这张订单建一张付清的支付单和一张退款单（status：0 待审 3 已完成 4 已驳回），payExtra 是支付单的 extra。
func (fx *trFixture) refund(oid int64, status int, payExtra string) {
	fx.t.Helper()
	ctx := context.Background()
	no := fmt.Sprintf("TRTP%d", time.Now().UnixNano())
	var pid int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO payments (tenant_id, payment_no, type, amount, payment_method, related_type, related_id, status, extra)
		VALUES ($1, $2, 'pay', 59.90, 'balance', 'order', $3, 1, $4::jsonb) RETURNING id`, fx.ta, no, oid, payExtra).Scan(&pid); err != nil {
		fx.t.Fatalf("payment: %v", err)
	}
	fx.undo = append(fx.undo, func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM refunds WHERE payment_id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM payments WHERE id = $1`, pid)
	})
	if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO refunds (tenant_id, refund_no, payment_id, amount, reason, status) VALUES ($1, $2, $3, 59.90, 'x', $4)`,
		fx.ta, "RF"+no, pid, status); err != nil {
		fx.t.Fatalf("refund: %v", err)
	}
}

// invoice 给 A 建一张账单，items 是各明细挂的实例（0 = 不挂实例）。
func (fx *trFixture) invoice(status int, paid string, items ...int64) int64 {
	fx.t.Helper()
	ctx := context.Background()
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, total_amount, paid_amount,
		                      status, due_at)
		VALUES ($1, $2, NOW() - INTERVAL '1 month', NOW(), 59.90, $3::numeric, $4, NOW() + INTERVAL '3 days') RETURNING id`,
		fx.ta, fmt.Sprintf("INVT%d", time.Now().UnixNano()), paid, status).Scan(&id); err != nil {
		fx.t.Fatalf("invoice: %v", err)
	}
	for _, si := range items {
		var sid any
		if si > 0 {
			sid = si
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount, billing_type)
			VALUES ($1, $2, '续费', 59.90, 'prepaid')`, id, sid); err != nil {
			fx.t.Fatalf("invoice item: %v", err)
		}
	}
	return id
}

func (fx *trFixture) actorA() Actor {
	return Actor{TenantID: fx.ta, UserID: fx.ua, Role: "owner", Name: "ua", IP: "198.51.100.10"}
}
func (fx *trFixture) actorRA() Actor {
	return Actor{TenantID: fx.ta, UserID: fx.ra, Role: "readonly", Name: "ra", IP: "198.51.100.11"}
}
func (fx *trFixture) actorB() Actor {
	return Actor{TenantID: fx.tb, UserID: fx.ub, Role: "owner", Name: "ub", IP: "198.51.100.12"}
}
func (fx *trFixture) actorC() Actor {
	return Actor{TenantID: fx.tc, UserID: fx.uc, Role: "owner", Name: "uc", IP: "198.51.100.13"}
}
