package product_service

// 「跟随上游」商品重新同步（批量「更新已导入」、单个「同步上游」、改加价规则、对它点「从上游同步规格」）
// 只覆盖上次自动生成的计价项（metadata.source=upstream），不动运营的手工设置：
//   - 运营照「要手填价格」的提示在计价页加的计价项留着（之前整条删掉，Windows 付费镜像变白送）；
//   - 运营停用的周期方案不重新启用；
//   - 规格页给选项设的价格系数不重置成 1；
//   - 预览里如实写出这些保留的东西；
//   - 复制出来的商品计价项带着「自动生成」的标记，以后照样跟着上游变。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// batchImportOne 批量导入一个上游商品（新建），返回本地商品 id。
func batchImportOne(t *testing.T, ctx context.Context, e *batchTestEnv, key string, markup map[string]any, status int32) int64 {
	t.Helper()
	pv, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id(key)}},
		ResourceTypes: map[string]BatchKindReq{"dedicated": {Action: "existing", ResourceTypeID: e.rtID}, "vm": {Action: "existing", ResourceTypeID: e.rtID}},
		Markup:        markup, Status: status}, 1)
	if err != nil {
		t.Fatal(err)
	}
	pv = waitBatchJob(t, pv.ID)
	if it := jobItem(pv, e.id(key)); it == nil || it.Action != "create" {
		t.Fatalf("预览 %s：%+v", key, it)
	}
	im, err := StartBatchImport(ctx, pv.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	im = waitBatchJob(t, im.ID)
	it := jobItem(im, e.id(key))
	if it == nil || it.Action != "created" || it.ProductID == 0 {
		t.Fatalf("导入 %s：%+v", key, it)
	}
	return it.ProductID
}

// batchUpdateOne 批量「更新已导入」一个上游商品，返回预览里那条 update 和导入结果。
func batchUpdateOne(t *testing.T, ctx context.Context, e *batchTestEnv, key string) (BatchUpdate, *BatchPlanItem) {
	t.Helper()
	pv, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id(key)}}, OnExisting: "update"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	pv = waitBatchJob(t, pv.ID)
	u := jobItem(pv, e.id(key))
	if u == nil || u.Action != "update" || len(u.Updates) != 1 {
		t.Fatalf("预览 update %s：%+v", key, u)
	}
	im, err := StartBatchImport(ctx, pv.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	im = waitBatchJob(t, im.ID)
	return u.Updates[0], jobItem(im, e.id(key))
}

// plansOf 商品的计价方案：周期 → 方案 id。
func plansOf(t *testing.T, ctx context.Context, pid int64) map[string]int64 {
	t.Helper()
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, COALESCE(billing_cycle,'') FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL ORDER BY id`, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var cyc string
		_ = rows.Scan(&id, &cyc)
		out[cyc] = id
	}
	return out
}

// addManualImagePrice 运营照「要手填价格」的提示，在计价页给每个启用方案加一条 image_id 计价项并配阶梯
// （Windows 263 +30）：和计价页一样，把方案下现有的计价项原样带 id 回传、再加一条没 id 的新项
// （repo.BatchSavePricingItem），然后给新项存阶梯（repo.BatchSavePricingTier）。返回方案数。
func addManualImagePrice(t *testing.T, ctx context.Context, pid int64) int {
	t.Helper()
	pr := repo.NewPricingRepo()
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL AND status = 1 ORDER BY id`, pid)
	if err != nil {
		t.Fatal(err)
	}
	var plans []int64
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		plans = append(plans, id)
	}
	rows.Close()
	for _, planID := range plans {
		cur := pr.ListPricingItem(ctx, &repo.ListPricingItemReq{PlanId: planID})
		var items []*entity.PricingItem
		for i := range cur.List {
			it := cur.List[i]
			items = append(items, &it)
		}
		items = append(items, &entity.PricingItem{PlanId: planID, SpecCode: "image_id", SpecValue: "镜像", PriceType: "tiered",
			UnitPrice: "0", SetupFee: "0", MinQuantity: 1, SortOrder: 99})
		if !pr.BatchSavePricingItem(ctx, planID, items) {
			t.Fatal("BatchSavePricingItem")
		}
		var itemID int64
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM pricing_items WHERE plan_id = $1 AND spec_code = 'image_id'`, planID).Scan(&itemID); err != nil {
			t.Fatal(err)
		}
		end := "263"
		if !pr.BatchSavePricingTier(ctx, itemID, []*entity.PricingTier{
			{PricingItemId: itemID, TierStart: "262", TierEnd: &end, UnitPrice: "0", FlatFee: "0"},
			{PricingItemId: itemID, TierStart: "263", UnitPrice: "0", FlatFee: "30.00"},
		}) {
			t.Fatal("BatchSavePricingTier")
		}
	}
	return len(plans)
}

// manualImageWindows 手填的 Windows 档还在、还是 +30 的方案个数。
func manualImageWindows(ctx context.Context, pid int64) int {
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pricing_items pi
		JOIN pricing_plans pp ON pp.id = pi.plan_id
		JOIN pricing_tiers pt ON pt.pricing_item_id = pi.id
		WHERE pp.product_id = $1 AND pp.deleted_at IS NULL AND pi.spec_code = 'image_id'
		  AND pt.tier_start = 263 AND pt.flat_fee = 30`, pid).Scan(&n)
	return n
}

// upstreamItems 每个方案里按上游生成的某个规格的计价项条数（不该重复、也不该没了）。
func upstreamItems(ctx context.Context, pid int64, code string) (plans, items int) {
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(DISTINCT pi.plan_id), COUNT(*) FROM pricing_items pi
		JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pp.product_id = $1 AND pp.deleted_at IS NULL AND pp.status = 1 AND pi.spec_code = $2 AND pi.metadata->>'source' = 'upstream'`,
		pid, code).Scan(&plans, &items)
	return
}

func basePrice(ctx context.Context, pid int64, cycle string) string {
	var p string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = $2 AND deleted_at IS NULL`, pid, cycle).Scan(&p)
	return p
}

func mentions(list []string, subs ...string) bool {
	for _, s := range list {
		ok := true
		for _, sub := range subs {
			if !strings.Contains(s, sub) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestFollowResyncKeepsManualPricing(t *testing.T) {
	e, ctx := setupBatchTest(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return e.fake, nil
	}
	t.Cleanup(func() { resolveCatalog = old })

	// 导入 u3（上游有付费镜像，image_id 要手填），运营照提示去计价页手填
	pid := batchImportOne(t, ctx, e, "u3", nil, 1)
	n := addManualImagePrice(t, ctx, pid)
	if n == 0 || manualImageWindows(ctx, pid) != n {
		t.Fatalf("手填的计价项没写上：方案 %d 个，手填 %d 条", n, manualImageWindows(ctx, pid))
	}
	check := func(entry string) {
		t.Helper()
		if got := manualImageWindows(ctx, pid); got != n {
			t.Errorf("%s：运营手填的 image_id 计价项剩 %d 条（原 %d 条），Windows 镜像变白送", entry, got, n)
		}
		if p, items := upstreamItems(ctx, pid, "cpu"); p != n || items != n {
			t.Errorf("%s：按上游生成的 CPU 计价项应每个方案一条，得到 %d 个方案 %d 条", entry, p, items)
		}
	}

	// 1) 批量「更新已导入」：预览里写明手填的保留
	u, res := batchUpdateOne(t, ctx, e, "u3")
	if res == nil || res.Action != "updated" {
		t.Fatalf("批量更新：%+v", res)
	}
	t.Logf("批量更新预览：changes=%d note=%q", u.Changes, u.Note)
	if !strings.Contains(u.Note, "镜像") || !strings.Contains(u.Note, "保留") {
		t.Errorf("批量更新预览应写明计价页手工加的「镜像」计价项保留：%q", u.Note)
	}
	check("批量「更新已导入」")

	// 2) 改加价规则（商品列表「加价规则」→「保存并重算」）：自动生成的照样按新规则重算
	before := basePrice(ctx, pid, "monthly")
	rs, err := SetFollowMarkup(ctx, pid, map[string]any{"type": "fixed", "value": "5", "rounding": "cent", "basis": "cost"})
	if err != nil {
		t.Fatal(err)
	}
	if after := basePrice(ctx, pid, "monthly"); after == before {
		t.Errorf("改加价规则后月付基础价应按新规则重算，还是 %s", after)
	}
	if !mentions(rs.Warnings, "镜像", "保留") {
		t.Errorf("改加价规则的结果应写明手工加的「镜像」计价项保留：%q", rs.Warnings)
	}
	check("改加价规则")

	// 3) 单个「同步上游」：先预览（前端弹窗就是这份），再写入
	pre, err := ResyncUpstreamProduct(ctx, pid, false)
	if err != nil {
		t.Fatal(err)
	}
	if !mentions(pre.Warnings, "镜像", "保留") {
		t.Errorf("同步上游预览应写明手工加的「镜像」计价项保留：%q", pre.Warnings)
	}
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	check("单个「同步上游」")

	// 4) 对跟随上游的商品点「从上游同步规格」（走整套重同步）
	if _, err := SyncUpstreamSpecs(ctx, pid); err != nil {
		t.Fatal(err)
	}
	check("「从上游同步规格」")
}

// 运营停用的周期方案（status=2）同步后不重新启用，预览不把它当成要上架的周期；
// 上次同步因为上游没有这个周期而停掉的（status=0），上游又有了照旧启用。
func TestFollowResyncKeepsDisabledPlan(t *testing.T) {
	e, ctx := setupBatchTest(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return e.fake, nil
	}
	t.Cleanup(func() { resolveCatalog = old })

	pid := batchImportOne(t, ctx, e, "u1", nil, 2)
	plans := plansOf(t, ctx, pid)
	annual, monthly := plans["annually"], plans["monthly"]
	if annual == 0 || monthly == 0 {
		t.Fatalf("应有月付、年付方案：%v", plans)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE pricing_plans SET status = 2 WHERE id = $1`, annual); err != nil {
		t.Fatal(err)
	}
	e.fake.mu.Lock()
	e.fake.cpu2[e.id("u1")] = "20.00" // 上游调价，让预览里有变化
	e.fake.mu.Unlock()

	pre, err := ResyncUpstreamProduct(ctx, pid, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range pre.Changes {
		if c.Cycle == 4 {
			t.Errorf("停用的年付方案同步后还是停用，预览不该列它的变化：%+v", c)
		}
	}
	if !mentions(pre.Warnings, "年付", "停用") {
		t.Errorf("预览应写明年付方案已停用、同步不会重新启用：%q", pre.Warnings)
	}
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	var st int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM pricing_plans WHERE id = $1`, annual).Scan(&st)
	if st != 2 {
		t.Errorf("运营停用的年付方案被同步重新启用了：status=%d", st)
	}

	// 上次同步时上游没有月付（同步把它停成 0），这次上游又有了：照旧启用
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE pricing_plans SET status = 0 WHERE id = $1`, monthly); err != nil {
		t.Fatal(err)
	}
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM pricing_plans WHERE id = $1`, monthly).Scan(&st)
	if st != 1 {
		t.Errorf("上游重新提供月付后，同步停掉的月付方案应重新启用：status=%d", st)
	}
}

// 规格页给选项设的价格系数（计价引擎拿它给 Windows 授权费加价）同步后保留。
func TestUpstreamSpecSyncKeepsPriceFactor(t *testing.T) {
	e, ctx := setupBatchTest(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return e.fake, nil
	}
	t.Cleanup(func() { resolveCatalog = old })

	pid := batchImportOne(t, ctx, e, "u3", nil, 2)
	factor := func(code, value string) string {
		var f string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT so.price_factor::text FROM spec_options so JOIN spec_templates st ON st.id = so.template_id
			WHERE st.product_id = $1 AND st.deleted_at IS NULL AND st.code = $2 AND so.value = $3`, pid, code, value).Scan(&f)
		return f
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE spec_options so SET price_factor = 3 FROM spec_templates st
		WHERE st.id = so.template_id AND st.product_id = $1 AND st.code = 'image_id' AND so.value = '263'`, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	if f := factor("image_id", "263"); !strings.HasPrefix(f, "3") {
		t.Errorf("Windows 选项的价格系数同步后被重置了：%s", f)
	}
	if f := factor("image_id", "262"); !strings.HasPrefix(f, "1") {
		t.Errorf("没设过的选项系数应为 1：%s", f)
	}
}

// 复制商品带上计价项的「自动生成」标记：复制出来的跟随上游商品以后照样跟着上游变。
// 修之前复制出来的（计价项一条标记都没有），同步时按上游重写带价规格，手工加的照样保留。
func TestFollowCloneKeepsUpstreamSource(t *testing.T) {
	e, ctx := setupBatchTest(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return e.fake, nil
	}
	t.Cleanup(func() { resolveCatalog = old })

	pid := batchImportOne(t, ctx, e, "u3", nil, 2)
	src, _ := upstreamItems(ctx, pid, "cpu")
	cid, rc := Get().CloneProduct(ctx, pid)
	if cid == 0 {
		t.Fatalf("复制失败 rc=%d", rc)
	}
	if p, items := upstreamItems(ctx, cid, "cpu"); p != src || items != src {
		t.Errorf("复制出来的 CPU 计价项应带「自动生成」标记：原商品 %d 个方案，副本 %d 个方案 %d 条", src, p, items)
	}

	// 修之前复制出来的副本：计价项一条标记都没有
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE pricing_items SET metadata = NULL WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, cid); err != nil {
		t.Fatal(err)
	}
	n := addManualImagePrice(t, ctx, cid)
	e.fake.mu.Lock()
	e.fake.cpu2[e.id("u3")] = "25.00"
	e.fake.mu.Unlock()
	if _, err := ResyncUpstreamProduct(ctx, cid, true); err != nil {
		t.Fatal(err)
	}
	if p, items := upstreamItems(ctx, cid, "cpu"); p != n || items != n {
		t.Errorf("老副本同步后 CPU 应按上游重写（每个方案一条带标记的）：%d 个方案 %d 条", p, items)
	}
	var stale int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pp.product_id = $1 AND pi.spec_code = 'cpu' AND pi.metadata IS NULL`, cid).Scan(&stale)
	if stale != 0 {
		t.Errorf("老副本里没标记的 CPU 计价项应被上游重写替换，还剩 %d 条", stale)
	}
	if got := manualImageWindows(ctx, cid); got != n {
		t.Errorf("老副本手工加的 image_id 计价项应保留：剩 %d 条（原 %d 条）", got, n)
	}
}

// stagedUpstream 按阶段换内容的假上游（老财务插件升级前后 / 上游某次缺周期）。
//
//	0 老插件：「IP数量」是下拉，取值是子项 id（5001/5002）；年付没给价（要手填）
//	1 新插件：「IP数量」改成数量型（1~8 个），两个周期都有单价
//	2 上游这次没给年付
//	3 和 1 之前一样的完整报价（没有 IP数量）
type stagedUpstream struct {
	mu    sync.Mutex
	stage int
}

func (s *stagedUpstream) set(st int) { s.mu.Lock(); s.stage = st; s.mu.Unlock() }

func (s *stagedUpstream) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	s.mu.Lock()
	st := s.stage
	s.mu.Unlock()
	up := &plugin.UpstreamProduct{ID: "stg1", Name: "staged", Currency: "CNY",
		Cycles: []plugin.UpstreamCycle{
			{ID: "m", Name: "月", Months: 1, Price: "30.00"},
			{ID: "y", Name: "年", Months: 12, Price: "300.00"},
		},
		Specs: []plugin.ProductSpec{
			{Code: "cpu", Name: "CPU", Type: "select", Default: "1", Options: []plugin.ProductSpecOption{{Label: "1核", Value: "1"}, {Label: "2核", Value: "2"}}},
		},
		Prices: []plugin.UpstreamPrice{
			{SpecCode: "cpu", Value: "1", Prices: map[string]string{"m": "0.00", "y": "0.00"}},
			{SpecCode: "cpu", Value: "2", Prices: map[string]string{"m": "10.00", "y": "100.00"}},
		}}
	switch st {
	case 0:
		up.Specs = append(up.Specs, plugin.ProductSpec{Code: "ipnum", Name: "IP数量", Type: "select", Default: "5001",
			Options: []plugin.ProductSpecOption{{Label: "1个", Value: "5001"}, {Label: "2个", Value: "5002"}}})
		up.Prices = append(up.Prices,
			plugin.UpstreamPrice{SpecCode: "ipnum", Value: "5001", Prices: map[string]string{"m": "0.00"}},
			plugin.UpstreamPrice{SpecCode: "ipnum", Value: "5002", Prices: map[string]string{"m": "10.00"}})
	case 1:
		up.Specs = append(up.Specs, plugin.ProductSpec{Code: "ipnum", Name: "IP数量", Type: "number", Unit: "个", Min: 1, Max: 8, Default: "1"})
		up.Prices = append(up.Prices,
			plugin.UpstreamPrice{SpecCode: "ipnum", PerUnit: true, Prices: map[string]string{"m": "10.00", "y": "100.00"}})
	case 2:
		up.Cycles = up.Cycles[:1]
		for i := range up.Prices {
			delete(up.Prices[i].Prices, "y")
		}
	}
	return up, nil
}

func importStaged(t *testing.T, ctx context.Context, e *batchTestEnv, src *stagedUpstream) int64 {
	t.Helper()
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return src, nil
	}
	t.Cleanup(func() { resolveCatalog = old })
	res, err := Get().ImportUpstreamProduct(ctx, &ImportUpstreamReq{Name: "staged", Code: fmt.Sprintf("staged-%d", e.ts),
		CategoryID: e.topID, ResourceTypeID: e.rtID, BillingType: 1, Status: 3,
		ProvisionParams: map[string]string{"upstream_product_id": "stg1"},
		Markup:          map[string]any{"type": "fixed", "value": "0", "rounding": "cent"}})
	if err != nil {
		t.Fatal(err)
	}
	return res.ID
}

// planItems 方案下某规格的计价项（类型、来源标记、单价、阶梯）。
func planItems(ctx context.Context, planID int64, code string) []string {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT pi.price_type, COALESCE(pi.metadata->>'source',''), pi.unit_price::text,
		COALESCE(string_agg(pt.tier_start::text||'..'||COALESCE(pt.tier_end::text,'')||'='||pt.flat_fee::text, ',' ORDER BY pt.tier_start), '')
		FROM pricing_items pi LEFT JOIN pricing_tiers pt ON pt.pricing_item_id = pi.id
		WHERE pi.plan_id = $1 AND pi.spec_code = $2 GROUP BY pi.id ORDER BY pi.id`, planID, code)
	if err != nil {
		return []string{err.Error()}
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var pt, src, unit, tiers string
		_ = rows.Scan(&pt, &src, &unit, &tiers)
		out = append(out, fmt.Sprintf("%s source=%q unit=%s tiers=[%s]", pt, src, unit, tiers))
	}
	return out
}

// 老财务插件升级（1.0.3）后「IP数量」从下拉（取值是子项 id）改成数量型。运营当初照「要手填」提示在年付方案里
// 手工加的、按子项 id 分档的计价项，规格改成数量后一档都命不中（年付 IP 按 0 元卖、上游照扣）：
// 同步时这种项要删掉按上游重写，并在预览里明确提醒。
func TestFollowResyncRewritesManualItemsOfSpecTurnedQuantity(t *testing.T) {
	e, ctx := setupBatchTest(t)
	src := &stagedUpstream{}
	pid := importStaged(t, ctx, e, src)
	plans := plansOf(t, ctx, pid)
	annual := plans["annually"]
	if annual == 0 {
		t.Fatalf("应有年付方案：%v", plans)
	}
	// 运营照提示在年付方案里加 IP数量（按子项 id 分档：1 个 +0，2 个 +100），走计价页真用的 repo
	pr := repo.NewPricingRepo()
	cur := pr.ListPricingItem(ctx, &repo.ListPricingItemReq{PlanId: annual})
	var items []*entity.PricingItem
	for i := range cur.List {
		it := cur.List[i]
		items = append(items, &it)
	}
	items = append(items, &entity.PricingItem{PlanId: annual, SpecCode: "ipnum", SpecValue: "IP数量", PriceType: "tiered",
		UnitPrice: "0", SetupFee: "0", MinQuantity: 1, SortOrder: 99})
	if !pr.BatchSavePricingItem(ctx, annual, items) {
		t.Fatal("BatchSavePricingItem")
	}
	var itemID int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM pricing_items WHERE plan_id = $1 AND spec_code = 'ipnum'`, annual).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	end := "5002"
	if !pr.BatchSavePricingTier(ctx, itemID, []*entity.PricingTier{
		{PricingItemId: itemID, TierStart: "5001", TierEnd: &end, UnitPrice: "0", FlatFee: "0"},
		{PricingItemId: itemID, TierStart: "5002", UnitPrice: "0", FlatFee: "100.00"},
	}) {
		t.Fatal("BatchSavePricingTier")
	}

	// 插件升级：IP数量 改成数量型，年付也有价了
	src.set(1)
	pre, err := ResyncUpstreamProduct(ctx, pid, false)
	if err != nil {
		t.Fatal(err)
	}
	if !mentions(pre.Warnings, "IP数量", "数量", "重写") {
		t.Errorf("同步预览应明确提醒「IP数量」改成按数量计价、手工项按旧选项值分档会被删掉重写：%q", pre.Warnings)
	}
	if mentions(pre.Warnings, "IP数量", "保留") {
		t.Errorf("「IP数量」的手工项不会保留，预览不该这么写：%q", pre.Warnings)
	}
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	yr := planItems(ctx, annual, "ipnum")
	if len(yr) != 1 || !strings.HasPrefix(yr[0], `per_unit source="upstream" unit=100`) {
		t.Errorf("年付 IP数量 应按上游重写成每个 100 的按量计价，得到 %v", yr)
	}
	if mo := planItems(ctx, plans["monthly"], "ipnum"); len(mo) != 1 || !strings.HasPrefix(mo[0], `per_unit source="upstream" unit=10`) {
		t.Errorf("月付 IP数量 应按上游写成每个 10 的按量计价，得到 %v", mo)
	}
}

// 运营停用年付方案（status=2）→ 上游某次没给年付 → 上游又给了年付：年付还是停用。
func TestFollowResyncKeepsDisabledPlanAcrossGap(t *testing.T) {
	e, ctx := setupBatchTest(t)
	src := &stagedUpstream{stage: 3}
	pid := importStaged(t, ctx, e, src)
	annual := plansOf(t, ctx, pid)["annually"]
	if annual == 0 {
		t.Fatal("应有年付方案")
	}
	status := func() int {
		var st int
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM pricing_plans WHERE id = $1`, annual).Scan(&st)
		return st
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE pricing_plans SET status = 2 WHERE id = $1`, annual); err != nil {
		t.Fatal(err)
	}
	src.set(2)
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	if st := status(); st != 2 {
		t.Errorf("上游这次没给年付，运营停用的年付方案应保持停用（2），得到 %d", st)
	}
	src.set(3)
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	if st := status(); st != 2 {
		t.Errorf("运营停用的年付方案在上游中断一次后被重新启用了：status=%d", st)
	}
}
