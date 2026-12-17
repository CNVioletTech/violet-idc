//go:build zjmflive

package product_service

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	_ "Printf/backend_template/plugins/provisioner"

	"google.golang.org/protobuf/types/known/structpb"
	"os"
)

// 真上游 + 真库 + 真插件注册表：ZJMF_BASE_URL / ZJMF_USERNAME / ZJMF_TOKEN / ZJMF_PRODUCT
func TestImportUpstreamProduct_Live(t *testing.T) {
	base, user, tok, pid := os.Getenv("ZJMF_BASE_URL"), os.Getenv("ZJMF_USERNAME"), os.Getenv("ZJMF_TOKEN"), os.Getenv("ZJMF_PRODUCT")
	if base == "" || user == "" || tok == "" || pid == "" {
		t.Skip("需要 ZJMF_* 环境变量")
	}
	tc, s, ctx, c := setupProductTest(t)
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
		VALUES ('live-zjmf', $1, 'zjmf', 1, 0, NOW(), NOW()) RETURNING id`, "live_zjmf_"+time.Now().Format("150405")).Scan(&rtID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM cloud_resource_types WHERE id = $1`, rtID)

	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "live 跟随上游", CategoryID: tc.childID, ResourceTypeID: rtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_product_id": pid},
		Markup:          map[string]any{"type": "percent", "value": "20"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	id := res.ID
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM pricing_plans WHERE product_id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM spec_templates WHERE product_id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM products WHERE id = $1`, id)
	}()
	t.Logf("导入结果：%+v", res)
	rows, _ := pool.Query(ctx, `SELECT pp.billing_cycle, pp.base_price, pi.spec_code, pi.price_type, pi.unit_price,
		(SELECT string_agg(pt.tier_start::text||':'||pt.flat_fee::text, ',' ORDER BY pt.tier_start) FROM pricing_tiers pt WHERE pt.pricing_item_id = pi.id)
		FROM pricing_plans pp LEFT JOIN pricing_items pi ON pi.plan_id = pp.id WHERE pp.product_id = $1 ORDER BY pp.id, pi.sort_order`, id)
	for rows.Next() {
		var cyc, base, codeS, ptype, unit, tiers *string
		_ = rows.Scan(&cyc, &base, &codeS, &ptype, &unit, &tiers)
		t.Logf("  %s base=%s  %v %v unit=%v tiers=%v", str(cyc), str(base), str(codeS), str(ptype), str(unit), str(tiers))
	}
	rows.Close()
	specs, _ := structpb.NewStruct(map[string]any{"cpu": "1", "memory": "1", "system_disk_size": "30", "data_center_id": "1", "line_id": "1", "image_id": "262"})
	cycle, qty := int32(1), int32(1)
	calc, rc := pricing_service.Get().CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: id, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if rc != code.PricingSuccess {
		t.Fatalf("calc code=%d", rc)
	}
	t.Logf("月付 1核1G30G 售价：%s（上游 66.00 ×1.2 = 79.20）", calc.FinalPrice)
	if calc.FinalPrice != "79.20" {
		t.Errorf("售价不对：%s", calc.FinalPrice)
	}
}

func str(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}
