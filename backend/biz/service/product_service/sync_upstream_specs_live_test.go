//go:build zjmflive

package product_service

import (
	"context"
	"os"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	_ "Printf/backend_template/plugins/provisioner"

	"google.golang.org/protobuf/types/known/structpb"
)

// 自定价商品点「同步上游规格」：规格建好的同时，上游档位价要写进已有的计价方案；
// 运营手工配过的计价项不覆盖；再同步一次不产生重复项。
// 真上游 + 真库：ZJMF_BASE_URL / ZJMF_USERNAME / ZJMF_TOKEN / ZJMF_PRODUCT
func TestSyncUpstreamSpecs_WritesPrices_Live(t *testing.T) {
	base, user, tok, pid := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_PRODUCT")
	if base == "" || user == "" || tok == "" || pid == "" {
		t.Skip("需要 ZJMF_* 环境变量")
	}
	tc, _, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)
	if globals.PluginManager == nil {
		if err := globals.InitPluginManager(ctx); err != nil {
			t.Fatal(err)
		}
	}
	pm := globals.PluginManager
	oldCfg, oldEnabled := pm.Config("zjmf"), pm.IsEnabled("zjmf")
	if err := pm.SetConfig(ctx, "zjmf", map[string]string{"base_url": base, "username": user, "api_token": tok}); err != nil {
		t.Fatal(err)
	}
	_ = pm.SetEnabled(ctx, "zjmf", true)
	defer func() {
		_ = pm.SetConfig(context.Background(), "zjmf", oldCfg)
		_ = pm.SetEnabled(context.Background(), "zjmf", oldEnabled)
	}()
	pool := globals.DB.Pool
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status, sort_order, created_at, updated_at)
		VALUES ('live-zjmf', $1, 'zjmf', 1, 0, NOW(), NOW()) RETURNING id`, "live_zjmf_sync_"+time.Now().Format("150405")).Scan(&rtID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM cloud_resource_types WHERE id = $1`, rtID)

	// 自定价商品：运营自己建的，只有一张月付方案 3.99，没有任何计价项
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO products
		(category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status, provision_params)
		VALUES ($1, $2, 'live 自定价同步规格', $3, '{"billing_type":1}'::jsonb, 0, 1, 10, true, 0, 1, $4::jsonb) RETURNING id`,
		tc.childID, rtID, "live_sync_"+time.Now().Format("150405"), `{"upstream_product_id":"`+pid+`"}`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM pricing_plans WHERE product_id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM spec_templates WHERE product_id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM products WHERE id = $1`, id)
	}()
	var planID int64
	if err := pool.QueryRow(ctx, `INSERT INTO pricing_plans
		(product_id, name, billing_type, billing_cycle, base_price, priority, status, created_at, updated_at)
		VALUES ($1, '月付', 'prepaid', 'monthly', '3.99', 1, 1, NOW(), NOW()) RETURNING id`, id).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	// 运营手工配过 cpu：每核 5 元，同步后必须原样保留
	if _, err := pool.Exec(ctx, `INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, free_quota, sort_order)
		VALUES ($1, 'cpu', 'CPU', 'per_unit', '5.0000', '0', 1, '0', 0)`, planID); err != nil {
		t.Fatal(err)
	}

	calc := func(label string) string {
		specs, _ := structpb.NewStruct(map[string]any{"cpu": "1", "memory": "1", "system_disk_size": "30", "bw": "100", "ip_num": "1", "data_disk_size": "0",
			"data_center_id": "1", "line_id": "1", "image_id": "262"})
		cycle, qty := int32(1), int32(1)
		r, rc := pricing_service.Get().CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: id, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
		if rc != code.PricingSuccess {
			t.Fatalf("%s: calc code=%d", label, rc)
		}
		t.Logf("%s：月付 1核1G30G 100M 1IP 售价 %s（明细 %d 条）", label, r.FinalPrice, len(r.Details))
		return r.FinalPrice
	}
	before := calc("同步前")

	for round := 1; round <= 2; round++ {
		res, err := SyncUpstreamSpecs(ctx, id)
		if err != nil {
			t.Fatalf("sync #%d: %v", round, err)
		}
		t.Logf("第 %d 次同步：%+v", round, res)
		if res.Specs == 0 || res.Priced == 0 {
			t.Fatalf("第 %d 次同步没写档位价：%+v", round, res)
		}
		var items, upstreamItems int
		_ = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE metadata->>'source'='upstream') FROM pricing_items WHERE plan_id = $1`, planID).Scan(&items, &upstreamItems)
		var cpuPrice string
		_ = pool.QueryRow(ctx, `SELECT unit_price FROM pricing_items WHERE plan_id = $1 AND spec_code = 'cpu'`, planID).Scan(&cpuPrice)
		t.Logf("  计价项 %d 条（自动生成 %d）；cpu 单价 %s", items, upstreamItems, cpuPrice)
		if items != upstreamItems+1 {
			t.Fatalf("手工项被覆盖或产生了重复：总 %d 自动 %d", items, upstreamItems)
		}
		if cpuPrice != "5.0000" {
			t.Fatalf("手工配的 cpu 单价被改成了 %s", cpuPrice)
		}
		after := calc("同步后")
		if after == before {
			t.Fatalf("同步后价格没变：%s", after)
		}
	}
}
