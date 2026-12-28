package pricing_service

// 计价项、阶梯是「整份替换」：这次没交上来的就删掉。
// 页面没取到数据时交上来的是空列表，原来配好的不能就这么被清空：没带确认标记的拦下，带了才清。

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ctxWithBody 带请求体的请求上下文（确认标记是从请求体里读的）
func ctxWithBody(body string) *app.RequestContext {
	c := app.NewContext(1)
	c.Request.SetBody([]byte(body))
	return c
}

func countRows(t *testing.T, sql string, id int64) int {
	t.Helper()
	var n int
	if err := globals.DB.Pool.QueryRow(context.Background(), sql, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBatchSavePricingItem_EmptyNeedsConfirm(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer globals.Close()
	defer env.cleanup()
	ctx := context.Background()
	s := Get()
	c := app.NewContext(1)
	if _, rc := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId: env.productID, Name: "月付", BillingType: 1, BasePrice: "10.00", Status: ptrInt32(1), Priority: ptrInt32(50),
	}); rc != code.PricingSuccess {
		t.Fatalf("建方案失败 %d", rc)
	}
	plans, _ := s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	planID := plans.List[0].Id
	const cnt = `SELECT COUNT(*) FROM pricing_items WHERE plan_id = $1`

	// 原来就是空的，再交一份空的：放行（第一次打开还没配过）
	if _, rc := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{PlanId: planID}); rc != code.PricingSuccess {
		t.Fatalf("原来就没有计价项时交空的应当放行，得到 %d", rc)
	}

	price := "5.00"
	two := []*pricing.PricingItemInput{
		{SpecCode: "cpu", Name: "CPU", PriceType: "per_unit", UnitPrice: &price},
		{SpecCode: "memory", Name: "内存", PriceType: "per_unit", UnitPrice: &price},
	}
	if _, rc := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{PlanId: planID, Items: two}); rc != code.PricingSuccess {
		t.Fatalf("对照：正常保存两条失败 %d", rc)
	}

	// 库里有两条，交上来是空的、没带确认：拦下，一条都不能少
	_, rc := s.BatchSavePricingItem(ctx, ctxWithBody(`{"items":[]}`), &pricing.BatchSavePricingItemReq{PlanId: planID})
	if rc != code.ReplaceToEmptyNeedsConfirm || countRows(t, cnt, planID) != 2 {
		t.Fatalf("没带确认就交空列表应当拦下：返回 %d，库里剩 %d 条（原来 2 条）", rc, countRows(t, cnt, planID))
	}

	// 对照：改成一条（不是空的）照常替换
	if _, rc := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{PlanId: planID, Items: two[:1]}); rc != code.PricingSuccess || countRows(t, cnt, planID) != 1 {
		t.Fatalf("对照：替换成一条失败 %d，剩 %d 条", rc, countRows(t, cnt, planID))
	}

	// 带了确认标记：清空
	_, rc = s.BatchSavePricingItem(ctx, ctxWithBody(`{"items":[],"confirm_empty":true}`), &pricing.BatchSavePricingItemReq{PlanId: planID})
	if rc != code.PricingSuccess || countRows(t, cnt, planID) != 0 {
		t.Fatalf("带了确认应当清空：返回 %d，剩 %d 条", rc, countRows(t, cnt, planID))
	}
}

func TestBatchSavePricingTier_EmptyNeedsConfirm(t *testing.T) {
	env := setupPricingTestEnv(t)
	defer globals.Close()
	defer env.cleanup()
	ctx := context.Background()
	s := Get()
	c := app.NewContext(1)
	if _, rc := s.CreatePricingPlan(ctx, c, &pricing.CreatePricingPlanReq{
		ProductId: env.productID, Name: "月付", BillingType: 1, BasePrice: "10.00", Status: ptrInt32(1), Priority: ptrInt32(50),
	}); rc != code.PricingSuccess {
		t.Fatalf("建方案失败 %d", rc)
	}
	plans, _ := s.ListPricingPlan(ctx, c, &pricing.ListPricingPlanReq{ProductId: env.productID})
	planID := plans.List[0].Id
	price := "0.50"
	if _, rc := s.BatchSavePricingItem(ctx, c, &pricing.BatchSavePricingItemReq{PlanId: planID, Items: []*pricing.PricingItemInput{
		{SpecCode: "bandwidth", Name: "带宽", PriceType: "tiered", UnitPrice: &price},
	}}); rc != code.PricingSuccess {
		t.Fatalf("建计价项失败 %d", rc)
	}
	items, _ := s.ListPricingItem(ctx, c, &pricing.ListPricingItemReq{PlanId: planID})
	itemID := items.List[0].Id
	const cnt = `SELECT COUNT(*) FROM pricing_tiers WHERE pricing_item_id = $1`

	if _, rc := s.BatchSavePricingTier(ctx, c, &pricing.BatchSavePricingTierReq{ItemId: itemID}); rc != code.PricingSuccess {
		t.Fatalf("原来就没有阶梯时交空的应当放行，得到 %d", rc)
	}
	end := "100"
	tiers := []*pricing.PricingTierInput{
		{StartQuantity: "0", EndQuantity: &end, UnitPrice: "0.50"},
		{StartQuantity: "100", UnitPrice: "0.30"},
	}
	if _, rc := s.BatchSavePricingTier(ctx, c, &pricing.BatchSavePricingTierReq{ItemId: itemID, Tiers: tiers}); rc != code.PricingSuccess {
		t.Fatalf("对照：正常保存两档失败 %d", rc)
	}
	_, rc := s.BatchSavePricingTier(ctx, ctxWithBody(`{"tiers":[]}`), &pricing.BatchSavePricingTierReq{ItemId: itemID})
	if rc != code.ReplaceToEmptyNeedsConfirm || countRows(t, cnt, itemID) != 2 {
		t.Fatalf("没带确认就交空列表应当拦下：返回 %d，库里剩 %d 档（原来 2 档）", rc, countRows(t, cnt, itemID))
	}
	_, rc = s.BatchSavePricingTier(ctx, ctxWithBody(`{"tiers":[],"confirm_empty":true}`), &pricing.BatchSavePricingTierReq{ItemId: itemID})
	if rc != code.PricingSuccess || countRows(t, cnt, itemID) != 0 {
		t.Fatalf("带了确认应当清空：返回 %d，剩 %d 档", rc, countRows(t, cnt, itemID))
	}
}
