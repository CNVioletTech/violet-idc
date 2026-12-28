package migration_service

// 魔方里「前几个免费」的数量规格（开头那段 0 元没写、或者写成 [0,0] 被丢掉）迁进来以后，新购还要买得了、还是 0 元。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/interop/migrate"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestMigratedFreeQuantityCanBeBought(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	sub := func(s, e int64, monthly string) migrate.ConfigSubOption {
		return migrate.ConfigSubOption{QtyMin: s, QtyMax: e, Prices: []migrate.Price{{Cycle: "monthly", Price: monthly}}}
	}
	for _, c := range []struct {
		name string
		co   migrate.ConfigOption
		want map[string]string // 数量 → 价（基础价 50）
	}{
		{"写了 0 元首段", migrate.ConfigOption{QtyMin: 1, QtyMax: 254, Options: []migrate.ConfigSubOption{sub(1, 1, "0"), sub(2, 254, "30")}},
			map[string]string{"1": "50.00", "2": "80.00", "254": "7640.00"}},
		{"没写 0 元首段", migrate.ConfigOption{QtyMin: 1, QtyMax: 254, Options: []migrate.ConfigSubOption{sub(2, 254, "30")}},
			map[string]string{"1": "50.00", "2": "80.00", "254": "7640.00"}},
		{"前 10 个免费", migrate.ConfigOption{QtyMin: 0, QtyMax: 100, Options: []migrate.ConfigSubOption{sub(0, 0, "0"), sub(11, 100, "5")}},
			map[string]string{"0": "50.00", "1": "50.00", "10": "50.00", "11": "55.00", "100": "500.00"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, pool, ts := context.Background(), globals.DB.Pool, time.Now().UnixNano()
			var cat, rt, pid, plan int64
			one := func(dst *int64, sql string, args ...any) {
				t.Helper()
				if err := pool.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
					t.Fatal(err)
				}
			}
			tag := fmt.Sprintf("freehead-%d", ts)
			one(&cat, `INSERT INTO product_categories (name, code, status, created_at, updated_at) VALUES ('freehead', $1, 1, NOW(), NOW()) RETURNING id`, tag)
			one(&rt, `INSERT INTO cloud_resource_types (code, name, provisioner_type, status, created_at, updated_at) VALUES ($1, 'freehead', 'manual', 1, NOW(), NOW()) RETURNING id`, tag)
			one(&pid, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
				VALUES ($1, $2, 'freehead', $3, '{"billing_type":1}'::jsonb, 0, 1, 10, true, 0, 1) RETURNING id`, cat, rt, tag)
			one(&plan, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, priority, status, created_at, updated_at)
				VALUES ($1, '月付', 'prepaid', 'monthly', 50, 1, 1, NOW(), NOW()) RETURNING id`, pid)
			t.Cleanup(func() {
				for _, q := range []string{`DELETE FROM pricing_plans WHERE product_id = $1`, `DELETE FROM spec_templates WHERE product_id = $1`, `DELETE FROM products WHERE id = $1`} {
					_, _ = pool.Exec(context.Background(), q, pid)
				}
				_, _ = pool.Exec(context.Background(), `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
				_, _ = pool.Exec(context.Background(), `DELETE FROM product_categories WHERE id = $1`, cat)
			})
			c.co.Name, c.co.Type = "ip_num|IP数量", "quantity"
			w := &writer{ctx: ctx, opt: DefaultOptions(), report: &Report{}}
			w.opt.DryRun = false
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if err := w.writeSpecPlan(tx, pid, buildSpecPlan(&migrate.Product{ConfigOptions: []migrate.ConfigOption{c.co}}, false), 1); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			var spec string
			if err := pool.QueryRow(ctx, `SELECT code FROM spec_templates WHERE product_id = $1`, pid).Scan(&spec); err != nil {
				t.Fatal(err)
			}
			for q, want := range c.want {
				st, _ := structpb.NewStruct(map[string]any{spec: q})
				cycle, n := int32(1), int32(1)
				ec := errdetail.With(ctx)
				resp, rc := pricing_service.Get().PurchaseQuote(ec, app.NewContext(0),
					&pricing.CalculatePriceReq{ProductId: pid, Specs: st, BillingType: 1, BillingCycle: &cycle, Quantity: &n})
				if rc != code.PricingSuccess || resp.GetFinalPrice() != want {
					t.Errorf("%s 个：应 %s，code=%d 价=%s %s", q, want, rc, resp.GetFinalPrice(), errdetail.Get(ec))
				}
			}
		})
	}
}
