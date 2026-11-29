package pricing_service

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

// pricingTestEnv 一次性写入产品 + plan + items + tiers，返回 ID 和清理函数。
type pricingTestEnv struct {
	productID int64
	planID    int64
	cleanup   func()
}

func setupPricingTestEnv(t *testing.T) *pricingTestEnv {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db pool unavailable")
	}

	ctx := context.Background()
	pool := globals.DB.Pool
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// 准备依赖：category + crt + product
	var catID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, sort_order, status) VALUES ($1,$2,0,1) RETURNING id`,
		"px-cat-"+suffix, "px_cat_"+suffix,
	).Scan(&catID); err != nil {
		t.Skipf("skip: insert category failed: %v", err)
	}

	var crtID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1,$2,$3,0,1) RETURNING id`,
		"px_crt_"+suffix, "px-crt-"+suffix, "self",
	).Scan(&crtID); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)
		t.Skipf("skip: insert crt failed: %v", err)
	}

	var productID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, status)
		 VALUES ($1,$2,$3,$4,'["monthly"]'::jsonb,'0',1) RETURNING id`,
		catID, crtID, "px-prod-"+suffix, "px_prod_"+suffix,
	).Scan(&productID); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, crtID)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)
		t.Skipf("skip: insert product failed: %v", err)
	}

	cleanup := func() {
		// 阶梯/计价项随方案级联，pricing_plans 软删
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_tiers WHERE pricing_item_id IN (SELECT id FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id=$1))`, productID)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id=$1)`, productID)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id=$1`, productID)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, productID)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, crtID)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)
	}

	return &pricingTestEnv{productID: productID, cleanup: cleanup}
}

// TestPricingService_PlanCRUD 创建 → 列表 → 更新 → 删除 → 列表
func TestPricingService_PlanCRUD(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer env.cleanup()
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	// 创建
	createResp, codeRet := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId:   env.productID,
		Name:        "标准方案",
		BillingType: 1, // prepaid
		BasePrice:   "10.00",
		Status:      ptrInt32(1),
		Priority:    ptrInt32(100),
	})
	if codeRet != code.PricingSuccess {
		t.Fatalf("CreatePricingPlan code=%d resp=%+v", codeRet, createResp)
	}

	// 列表
	listResp, codeRet := s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	if codeRet != code.PricingSuccess {
		t.Fatalf("ListPricingPlan code=%d", codeRet)
	}
	if listResp.Count != 1 || len(listResp.List) != 1 {
		t.Fatalf("expected 1 plan, got count=%d list=%d", listResp.Count, len(listResp.List))
	}
	planID := listResp.List[0].Id
	env.planID = planID

	// 更新
	newName := "高级方案"
	newBase := "12.50"
	upResp, codeRet := s.UpdatePricingPlan(ctx, c, &pricing.UpdatePricingPlanReq{
		Id:        planID,
		Name:      &newName,
		BasePrice: &newBase,
	})
	if codeRet != code.PricingSuccess {
		t.Fatalf("UpdatePricingPlan code=%d resp=%+v", codeRet, upResp)
	}
	listResp, _ = s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	if len(listResp.List) != 1 || listResp.List[0].Name != newName || listResp.List[0].BasePrice != newBase {
		t.Fatalf("after update unexpected plan: %+v", listResp.List)
	}

	// 删除
	delResp, codeRet := s.DeletePricingPlan(ctx, c, &pricing.DeletePricingPlanReq{Id: planID})
	if codeRet != code.PricingSuccess {
		t.Fatalf("DeletePricingPlan code=%d resp=%+v", codeRet, delResp)
	}
	listResp, _ = s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	if listResp.Count != 0 {
		t.Fatalf("expected 0 plans after delete, got %d", listResp.Count)
	}
}

// TestPricingService_BatchSaveAndCalculate 完整链路：plan → items → tiers → calculate
func TestPricingService_BatchSaveAndCalculate(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer env.cleanup()
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	// 创建方案
	if _, ok := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId:   env.productID,
		Name:        "计算方案",
		BillingType: 1,
		BasePrice:   "0.00",
		Status:      ptrInt32(1),
		Priority:    ptrInt32(50),
	}); ok != code.PricingSuccess {
		t.Fatalf("create plan failed: %d", ok)
	}
	listResp, _ := s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	if len(listResp.List) == 0 {
		t.Fatalf("plan not created")
	}
	planID := listResp.List[0].Id

	// 批量保存计价项
	cpuPrice := "5.00"
	memPrice := "2.00"
	bwPrice := "0.50"
	if _, ok := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{
		PlanId: planID,
		Items: []*pricing.PricingItemInput{
			{SpecCode: "cpu", Name: "CPU 核数", PriceType: "per_unit", UnitPrice: &cpuPrice},
			{SpecCode: "memory", Name: "内存 GB", PriceType: "per_unit", UnitPrice: &memPrice},
			{SpecCode: "bandwidth", Name: "带宽 GB", PriceType: "tiered", UnitPrice: &bwPrice},
		},
	}); ok != code.PricingSuccess {
		t.Fatalf("BatchSavePricingItem failed: %d", ok)
	}

	// 列表确认 items
	itemsResp, _ := s.ListPricingItem(ctx, c, &pricing.ListPricingItemReq{PlanId: planID})
	if itemsResp.Count != 3 {
		t.Fatalf("expected 3 items, got %d", itemsResp.Count)
	}

	// 找到 bandwidth item，写阶梯
	var bwItemID int64
	for _, it := range itemsResp.List {
		if it.SpecCode == "bandwidth" {
			bwItemID = it.Id
			break
		}
	}
	if bwItemID == 0 {
		t.Fatalf("bandwidth item missing")
	}

	end100 := "100"
	end500 := "500"
	t1Unit := "0.50"
	t2Unit := "0.30"
	t3Unit := "0.20"
	if _, ok := s.BatchSavePricingTier(ctx, c, &pricing.BatchSavePricingTierReq{
		ItemId: bwItemID,
		Tiers: []*pricing.PricingTierInput{
			{StartQuantity: "0", EndQuantity: &end100, UnitPrice: t1Unit},
			{StartQuantity: "100", EndQuantity: &end500, UnitPrice: t2Unit},
			{StartQuantity: "500", UnitPrice: t3Unit},
		},
	}); ok != code.PricingSuccess {
		t.Fatalf("BatchSavePricingTier failed: %d", ok)
	}

	// 列表阶梯
	tiersResp, _ := s.ListPricingTier(ctx, c, &pricing.ListPricingTierReq{ItemId: bwItemID})
	if tiersResp.Count != 3 {
		t.Fatalf("expected 3 tiers, got %d", tiersResp.Count)
	}

	// 价格计算 1：cpu=2, memory=4, bandwidth=50（落入第一阶梯 0.5 × 50）
	specs1, _ := structpb.NewStruct(map[string]any{"cpu": "2", "memory": "4", "bandwidth": "50"})
	calcResp, codeRet := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    env.productID,
		Specs:        specs1,
		BillingType:  1,
		BillingCycle: ptrInt32(1), // monthly
		Quantity:     ptrInt32(1),
	})
	if codeRet != code.PricingSuccess {
		t.Fatalf("CalculatePrice code=%d", codeRet)
	}
	// 期望：cpu 5*2=10, mem 2*4=8, bw tier1 0.5*50=25 → 总 43.00（cycle=1, discount=1）
	wantOriginal := 43.0
	got, _ := strconv.ParseFloat(calcResp.OriginalPrice, 64)
	if absDiff(got, wantOriginal) > 0.01 {
		t.Errorf("monthly calc: want original=%.2f got=%s details=%+v", wantOriginal, calcResp.OriginalPrice, calcResp.Details)
	}
	if calcResp.FinalPrice != calcResp.OriginalPrice {
		t.Errorf("monthly final should equal original, got final=%s original=%s", calcResp.FinalPrice, calcResp.OriginalPrice)
	}

	// 价格计算 2a：上面那张方案没声明 billing_cycle = **隐式月付**，
	// 商品并不卖年付。CalculatePrice 现在与下单共用 ResolvePlan，
	// 于是年付试算直接被拒（InvalidBillingCycle），不再拿月价配 0.85 的年付折扣。
	// 这正是要修的口径：试算给出 43×0.85，下单按 ResolvePlan 走则根本下不了单。
	if _, c2 := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    env.productID,
		Specs:        specs1,
		BillingType:  1,
		BillingCycle: ptrInt32(4), // annually
		Quantity:     ptrInt32(1),
	}); c2 != code.InvalidBillingCycle {
		t.Errorf("隐式月付方案上试算年付应回 InvalidBillingCycle(%d)，got %d", code.InvalidBillingCycle, c2)
	}

	// 价格计算 2b：给商品补一张真正的年付方案（无 pricing_items，走基础价分支）。
	// base_price 是**每周期价**：既不额外乘 12，也不再叠加「年付 0.85」的周期折扣
	// （P-01 方案 A：运营填的 1200 就是整年成交价）。
	if _, ok := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId:    env.productID,
		Name:         "年付方案",
		BillingType:  1,
		BillingCycle: ptrInt32(4),
		BasePrice:    "1200.00",
		Status:       ptrInt32(1),
		Priority:     ptrInt32(10),
	}); ok != code.PricingSuccess {
		t.Fatalf("create annual plan failed: %d", ok)
	}
	calcResp2, c2 := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    env.productID,
		Specs:        specs1,
		BillingType:  1,
		BillingCycle: ptrInt32(4), // annually
		Quantity:     ptrInt32(1),
	})
	if c2 != code.PricingSuccess {
		t.Fatalf("annually calc code=%d", c2)
	}
	finalGot, _ := strconv.ParseFloat(calcResp2.FinalPrice, 64)
	finalWant := 1200.0
	if absDiff(finalGot, finalWant) > 0.01 {
		t.Errorf("annually calc: want final=%.2f got=%s", finalWant, calcResp2.FinalPrice)
	}

	// 价格计算 3：bandwidth=200 落入第二阶梯 0.3 × 200=60，cpu=1*5, mem=1*2 → 67
	specs3, _ := structpb.NewStruct(map[string]any{"cpu": "1", "memory": "1", "bandwidth": "200"})
	calcResp3, _ := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    env.productID,
		Specs:        specs3,
		BillingType:  1,
		BillingCycle: ptrInt32(1),
		Quantity:     ptrInt32(1),
	})
	got3, _ := strconv.ParseFloat(calcResp3.OriginalPrice, 64)
	if absDiff(got3, 67.0) > 0.01 {
		t.Errorf("tier2 calc: want=67.00 got=%s details=%+v", calcResp3.OriginalPrice, calcResp3.Details)
	}

	// 价格计算 4：cycle quantity=12（包月数量），月度
	calcResp4, _ := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:    env.productID,
		Specs:        specs1,
		BillingType:  1,
		BillingCycle: ptrInt32(1),
		Quantity:     ptrInt32(12),
	})
	got4, _ := strconv.ParseFloat(calcResp4.OriginalPrice, 64)
	if absDiff(got4, 43.0*12) > 0.01 {
		t.Errorf("monthly*12 calc: want=%.2f got=%s", 43.0*12, calcResp4.OriginalPrice)
	}

	// 删除 item（测试级联）
	if _, ok := s.DeletePricingItem(ctx, c, &pricing.DeletePricingItemReq{Id: bwItemID}); ok != code.PricingSuccess {
		t.Fatalf("DeletePricingItem failed: %d", ok)
	}
}

// TestPricingService_CalculateNoPlan 商品没有任何 plan 时返回 PricingPlanInactive
func TestPricingService_CalculateNoPlan(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer env.cleanup()
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	specs, _ := structpb.NewStruct(map[string]any{"cpu": "1"})
	_, codeRet := s.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId:   env.productID,
		Specs:       specs,
		BillingType: 1,
	})
	// 方案定位统一交给 ResolvePlan，"商品下一张启用方案都没有"回 PricingPlanNotFound，
	// 与 CreateOrder 走同一个码（此前试算回 PricingPlanInactive、下单回 PricingPlanNotFound，
	// 同一种情况两个码）。
	if codeRet != code.PricingPlanNotFound {
		t.Errorf("expected PricingPlanNotFound(%d), got %d", code.PricingPlanNotFound, codeRet)
	}
}

func ptrInt32(v int32) *int32 { return &v }

func absDiff(a, b float64) float64 {
	if a > b {
		return a - b
	}
	return b - a
}

// 内测客户反馈「加了档位价的 CPU/带宽改不了」：批量保存计价项原先是整表
// 先删后插，pricing_tiers 级联删除，管理员在「计价项」对话框里随便改一下
// 单价点保存，所有阶梯就没了；重开对话框又因为 id 全换过，「阶梯」按钮灰掉。
// 这里锁住：带 id 的项原地更新（阶梯保留），没带 id 的新增，没出现的删掉，
// 单位/排序这些字段也要真的落库。
func TestPricingService_BatchSaveKeepsTiersAndUnit(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer env.cleanup()
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	if _, ok := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId: env.productID, Name: "保留阶梯", BillingType: 1, BasePrice: "0.00",
		Status: ptrInt32(1), Priority: ptrInt32(50),
	}); ok != code.PricingSuccess {
		t.Fatalf("create plan failed: %d", ok)
	}
	listResp, _ := s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	planID := listResp.List[0].Id

	cpuPrice, bwPrice, gb := "5.00", "0", "GB"
	if _, ok := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{
		PlanId: planID,
		Items: []*pricing.PricingItemInput{
			{SpecCode: "cpu", Name: "CPU", PriceType: "per_unit", UnitPrice: &cpuPrice},
			{SpecCode: "memory", Name: "内存", PriceType: "per_unit", UnitPrice: &cpuPrice},
			{SpecCode: "bandwidth", Name: "带宽", PriceType: "tiered", UnitPrice: &bwPrice, Unit: &gb},
		},
	}); ok != code.PricingSuccess {
		t.Fatalf("first save failed: %d", ok)
	}
	items, _ := s.ListPricingItem(ctx, c, &pricing.ListPricingItemReq{PlanId: planID})
	var bw, cpu, mem *pricing.PricingItemInfo
	for _, it := range items.List {
		switch it.SpecCode {
		case "bandwidth":
			bw = it
		case "cpu":
			cpu = it
		case "memory":
			mem = it
		}
	}
	if bw == nil || cpu == nil || mem == nil {
		t.Fatalf("items missing: %+v", items.List)
	}
	if bw.Unit != "GB" {
		t.Errorf("unit 没落库: got %q", bw.Unit)
	}

	end100 := "100"
	if _, ok := s.BatchSavePricingTier(ctx, c, &pricing.BatchSavePricingTierReq{
		ItemId: bw.Id,
		Tiers: []*pricing.PricingTierInput{
			{StartQuantity: "0", EndQuantity: &end100, UnitPrice: "0.50"},
			{StartQuantity: "100", UnitPrice: "0.30"},
		},
	}); ok != code.PricingSuccess {
		t.Fatalf("save tiers failed: %d", ok)
	}

	// 管理员打开「计价项」：改 CPU 单价、去掉内存、新增磁盘，带宽原样带 id 回传
	newCPU, disk := "8.00", "1.00"
	if _, ok := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{
		PlanId: planID,
		Items: []*pricing.PricingItemInput{
			{Id: &cpu.Id, SpecCode: "cpu", Name: "CPU", PriceType: "per_unit", UnitPrice: &newCPU},
			{Id: &bw.Id, SpecCode: "bandwidth", Name: "带宽", PriceType: "tiered", UnitPrice: &bwPrice, Unit: &gb},
			{SpecCode: "disk", Name: "磁盘", PriceType: "per_unit", UnitPrice: &disk},
		},
	}); ok != code.PricingSuccess {
		t.Fatalf("second save failed: %d", ok)
	}

	tiers, _ := s.ListPricingTier(ctx, c, &pricing.ListPricingTierReq{ItemId: bw.Id})
	if tiers.Count != 2 {
		t.Errorf("重新保存计价项后阶梯丢了: want 2, got %d", tiers.Count)
	}
	items, _ = s.ListPricingItem(ctx, c, &pricing.ListPricingItemReq{PlanId: planID})
	got := map[string]*pricing.PricingItemInfo{}
	for _, it := range items.List {
		got[it.SpecCode] = it
	}
	if len(got) != 3 || got["memory"] != nil || got["disk"] == nil {
		t.Errorf("应为 cpu/bandwidth/disk 三项: %v", keysOf(got))
	}
	if got["cpu"] != nil && (got["cpu"].Id != cpu.Id || got["cpu"].UnitPrice != "8.0000") {
		t.Errorf("cpu 应原地更新: %+v", got["cpu"])
	}
	if got["bandwidth"] != nil && got["bandwidth"].Id != bw.Id {
		t.Errorf("bandwidth id 变了: %d -> %d", bw.Id, got["bandwidth"].Id)
	}
}

// TestPricingService_BatchSaveKeepsZeroMinQuantity 跟随上游写入的 min_quantity=0（数据盘可选
// 0 GB、是否型的「否」）经后台「计价项」原样回传重存后仍是 0；没传的才按 1。
func TestPricingService_BatchSaveKeepsZeroMinQuantity(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer env.cleanup()
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	if _, ok := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId: env.productID, Name: "零起量", BillingType: 1, BasePrice: "0.00",
		Status: ptrInt32(1), Priority: ptrInt32(50),
	}); ok != code.PricingSuccess {
		t.Fatalf("create plan failed: %d", ok)
	}
	listResp, _ := s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	planID := listResp.List[0].Id

	price, zero := "0", "0"
	if _, ok := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{
		PlanId: planID,
		Items: []*pricing.PricingItemInput{
			{SpecCode: "data_disk", Name: "数据盘", PriceType: "tiered", UnitPrice: &price, MinQuantity: &zero},
			{SpecCode: "cpu", Name: "CPU", PriceType: "per_unit", UnitPrice: &price},
		},
	}); ok != code.PricingSuccess {
		t.Fatalf("save failed: %d", ok)
	}
	items, _ := s.ListPricingItem(ctx, c, &pricing.ListPricingItemReq{PlanId: planID})
	got := map[string]string{}
	for _, it := range items.List {
		got[it.SpecCode] = it.MinQuantity
	}
	if got["data_disk"] != "0" {
		t.Errorf("显式 0 被改掉了: got %q", got["data_disk"])
	}
	if got["cpu"] != "1" {
		t.Errorf("没传应按 1: got %q", got["cpu"])
	}
}

func keysOf(m map[string]*pricing.PricingItemInfo) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}
