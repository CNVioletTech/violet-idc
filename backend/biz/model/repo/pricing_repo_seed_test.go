package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// TestPricingRepo_Seed 写入 1 个 product → 1 个 plan → 3 个 items → 6 个 tiers
// 验证仓储读写一致性，最后清理。需要 DB 可达。
func TestPricingRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db pool unavailable")
	}

	ctx := context.Background()
	pool := globals.DB.Pool
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// 依赖：category + crt + product
	var catID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, sort_order, status) VALUES ($1,$2,0,1) RETURNING id`,
		"price-cat-"+suffix, "price_cat_"+suffix,
	).Scan(&catID); err != nil {
		t.Skipf("skip: insert category failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)

	var crtID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1,$2,$3,0,1) RETURNING id`,
		"price_crt_"+suffix, "price-crt-"+suffix, "self",
	).Scan(&crtID); err != nil {
		t.Skipf("skip: insert crt failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, crtID)

	var productID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, status)
		 VALUES ($1,$2,$3,$4,'["monthly"]'::jsonb,'0',1) RETURNING id`,
		catID, crtID, "price-prod-"+suffix, "price_prod_"+suffix,
	).Scan(&productID); err != nil {
		t.Skipf("skip: insert product failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, productID)

	r := NewPricingRepo()

	// 1) 创建一个 plan
	plan := &entity.PricingPlan{
		ProductId:    productID,
		Name:         "Seed Plan",
		BillingType:  "prepaid",
		BillingCycle: zeronull.Text("monthly"),
		BasePrice:    "0.00",
		Currency:     "CNY",
		Priority:     100,
		Status:       1,
	}
	if !r.CreatePricingPlan(ctx, plan) {
		t.Fatalf("CreatePricingPlan failed")
	}
	if plan.Id == 0 {
		t.Fatalf("CreatePricingPlan did not populate Id")
	}
	defer pool.Exec(ctx, `DELETE FROM pricing_plans WHERE id=$1`, plan.Id)
	defer pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id=$1`, plan.Id)

	// 校验列表
	listResp := r.ListPricingPlan(ctx, &ListPricingPlanReq{ProductId: productID})
	if listResp == nil || listResp.Count != 1 {
		t.Fatalf("expected 1 plan, got count=%d", listResp.Count)
	}
	// FindActivePlanByProduct
	active := r.FindActivePlanByProduct(ctx, productID)
	if active == nil || active.Id != plan.Id {
		t.Fatalf("FindActivePlanByProduct mismatch: %+v", active)
	}

	// 2) 批量保存 3 个计价项
	items := []*entity.PricingItem{
		{SpecCode: "cpu", SpecValue: "CPU 核数", PriceType: "per_unit", UnitPrice: "5.0000", MinQuantity: 1},
		{SpecCode: "memory", SpecValue: "内存 GB", PriceType: "per_unit", UnitPrice: "2.0000", MinQuantity: 1},
		{SpecCode: "bandwidth", SpecValue: "带宽 GB", PriceType: "tiered", UnitPrice: "0.5000", MinQuantity: 0},
	}
	if !r.BatchSavePricingItem(ctx, plan.Id, items) {
		t.Fatalf("BatchSavePricingItem failed")
	}
	itemsResp := r.ListPricingItem(ctx, &ListPricingItemReq{PlanId: plan.Id})
	if itemsResp == nil || itemsResp.Count != 3 {
		t.Fatalf("expected 3 items, got count=%d", itemsResp.Count)
	}

	// 用 ListItemsByPlan 取最新 IDs
	persisted := r.ListItemsByPlan(ctx, plan.Id)
	if len(persisted) != 3 {
		t.Fatalf("expected 3 persisted items, got %d", len(persisted))
	}
	itemByCode := map[string]*entity.PricingItem{}
	for i := range persisted {
		itemByCode[persisted[i].SpecCode] = &persisted[i]
	}
	bwItem := itemByCode["bandwidth"]
	cpuItem := itemByCode["cpu"]
	if bwItem == nil || cpuItem == nil {
		t.Fatalf("expected items missing: %+v", itemByCode)
	}

	// 3) 写 6 个 tier：bandwidth 3 个 + cpu 3 个
	end100 := "100"
	end500 := "500"
	endCpu4 := "4"
	endCpu8 := "8"
	bwTiers := []*entity.PricingTier{
		{TierStart: "0", TierEnd: &end100, UnitPrice: "0.5000", FlatFee: "0"},
		{TierStart: "100", TierEnd: &end500, UnitPrice: "0.3000", FlatFee: "0"},
		{TierStart: "500", UnitPrice: "0.2000", FlatFee: "0"},
	}
	cpuTiers := []*entity.PricingTier{
		{TierStart: "0", TierEnd: &endCpu4, UnitPrice: "5.0000", FlatFee: "0"},
		{TierStart: "4", TierEnd: &endCpu8, UnitPrice: "4.5000", FlatFee: "0"},
		{TierStart: "8", UnitPrice: "4.0000", FlatFee: "0"},
	}
	if !r.BatchSavePricingTier(ctx, bwItem.Id, bwTiers) {
		t.Fatalf("BatchSavePricingTier(bandwidth) failed")
	}
	if !r.BatchSavePricingTier(ctx, cpuItem.Id, cpuTiers) {
		t.Fatalf("BatchSavePricingTier(cpu) failed")
	}

	// 校验阶梯
	bwResp := r.ListPricingTier(ctx, &ListPricingTierReq{ItemId: bwItem.Id})
	cpuResp := r.ListPricingTier(ctx, &ListPricingTierReq{ItemId: cpuItem.Id})
	if bwResp.Count != 3 || cpuResp.Count != 3 {
		t.Fatalf("expected 3+3 tiers, got bw=%d cpu=%d", bwResp.Count, cpuResp.Count)
	}

	// ListTiersByItems 批量
	tiersMap := r.ListTiersByItems(ctx, []int64{bwItem.Id, cpuItem.Id, itemByCode["memory"].Id})
	if len(tiersMap[bwItem.Id]) != 3 || len(tiersMap[cpuItem.Id]) != 3 {
		t.Fatalf("ListTiersByItems unexpected: %+v", tiersMap)
	}
	if len(tiersMap[itemByCode["memory"].Id]) != 0 {
		t.Fatalf("memory should have no tiers, got %d", len(tiersMap[itemByCode["memory"].Id]))
	}

	// 4) 验证 BatchSave 替换语义：用 1 项替换 cpu 阶梯
	replacement := []*entity.PricingTier{
		{TierStart: "0", UnitPrice: "3.0000", FlatFee: "0"},
	}
	if !r.BatchSavePricingTier(ctx, cpuItem.Id, replacement) {
		t.Fatalf("BatchSavePricingTier replace failed")
	}
	cpuResp2 := r.ListPricingTier(ctx, &ListPricingTierReq{ItemId: cpuItem.Id})
	if cpuResp2.Count != 1 {
		t.Fatalf("after replace expected 1 tier, got %d", cpuResp2.Count)
	}
}
