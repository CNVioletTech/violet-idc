package product_service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"

	_ "Printf/backend_template/plugins/provisioner"

	"github.com/bytedance/sonic"
	"google.golang.org/protobuf/types/known/structpb"
)

// financeFixtureCatalog 真 mofang_finance 插件（注册表里那个），上游换成按
// plugins/provisioner/testdata/mofang_finance_cn2_hk.json 回 set_config 的测试桩。
func financeFixtureCatalog(t *testing.T) plugin.ProductCatalogSource {
	t.Helper()
	raw, err := os.ReadFile("../../../plugins/provisioner/testdata/mofang_finance_cn2_hk.json")
	if err != nil {
		t.Fatal(err)
	}
	setConfig := func(cycle string) map[string]any {
		var doc map[string]any
		_ = sonic.Unmarshal(raw, &doc)
		sc := doc["set_config"].(map[string]any)
		if cycle == "" {
			cycle = "monthly"
		}
		pm, _ := doc["cycle_pricing"].(map[string]any)[cycle].(map[string]any)
		fill := func(s map[string]any) { s["pricing"] = pm[mfapi.ToString(s["id"])] }
		for _, oAny := range sc["option"].([]any) {
			switch subs := oAny.(map[string]any)["sub"].(type) {
			case []any:
				for _, s := range subs {
					fill(s.(map[string]any))
				}
			case map[string]any:
				for _, g := range subs {
					for _, ch := range g.(map[string]any)["child"].([]any) {
						fill(ch.(map[string]any))
					}
				}
			}
		}
		return sc
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		var v any = map[string]any{"status": 404, "msg": r.URL.Path}
		switch r.URL.Path {
		case "/zjmf_api_login":
			v = map[string]any{"status": 200, "jwt": "J1"}
		case "/cart/set_config":
			v = setConfig(r.Form.Get("billingcycle"))
		}
		b, _ := sonic.Marshal(v)
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	base, ok := plugin.Get("mofang_finance")
	if !ok {
		t.Fatal("mofang_finance 插件没注册")
	}
	p := base.(interface {
		WithConfig(map[string]string) plugin.Plugin
	}).WithConfig(map[string]string{"base_url": srv.URL, "username": "u", "api_password": "pw"})
	return p.(plugin.ProductCatalogSource)
}

func cleanupFollowProduct(ctx context.Context, pid int64) {
	pool := globals.DB.Pool
	_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, pid)
	_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
	_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, pid)
	_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, pid)
	_, _ = pool.Exec(ctx, `DELETE FROM spec_rules WHERE product_id = $1`, pid)
	_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
}

// 客户案例：老财务「香港云服务器CN2精品十一区 2C2G」基础 10 + IP 每个 10（最少 1）+ 数据盘每 GB 1（可不加），
// 加价 100%。商品卡片起价 40；购物车 / 下单按数量计价，0 GB 数据盘与「否」不收钱。
func TestFinanceQuantityFollow_CustomerCase(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)
	cat := financeFixtureCatalog(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return cat, nil
	}
	defer func() { resolveCatalog = old }()

	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "香港云服务器CN2精品十一区 2C2G", CategoryID: tc.childID, ResourceTypeID: tc.crtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_pid": "1203", "case": "customer"},
		Markup:          map[string]any{"type": "percent", "value": "100"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	pid := res.ID
	defer cleanupFollowProduct(context.Background(), pid)
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "级联") {
		t.Errorf("导入提示应只有级联一条：%v", res.Warnings)
	}
	pool := globals.DB.Pool

	// 状态里记着同步时的插件版本
	st, _ := loadFollowState(s.productRepo.FindByID(ctx, pid))
	if st == nil || st.PluginVersion != "1.0.4" {
		t.Fatalf("应记下插件版本 1.0.4：%+v", st)
	}

	// 规格：数量型落成 slider，范围/步长/默认照上游；是否 0/1；区域取 area id
	type tpl struct{ inputType, min, max, step, def string }
	tpls := map[string]tpl{}
	rows, err := pool.Query(ctx, `SELECT code, input_type, COALESCE(min_value::text,''), COALESCE(max_value::text,''), COALESCE(step::text,''), COALESCE(default_value,'')
		FROM spec_templates WHERE product_id = $1 AND deleted_at IS NULL`, pid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var codeV string
		var x tpl
		_ = rows.Scan(&codeV, &x.inputType, &x.min, &x.max, &x.step, &x.def)
		tpls[codeV] = x
	}
	rows.Close()
	if x := tpls["21046"]; x.inputType != "slider" || !numEq(x.min, "1") || !numEq(x.max, "256") || x.def != "1" {
		t.Errorf("IP数量模板：%+v", x)
	}
	if x := tpls["21047"]; x.inputType != "slider" || !numEq(x.min, "0") || !numEq(x.max, "300") || !numEq(x.step, "10") || x.def != "0" {
		t.Errorf("数据盘模板：%+v", x)
	}
	if x := tpls["21045"]; x.inputType != "select" || x.def != "0" {
		t.Errorf("是否模板：%+v", x)
	}
	var areaVal string
	_ = pool.QueryRow(ctx, `SELECT o.value FROM spec_options o JOIN spec_templates t ON t.id = o.template_id
		WHERE t.product_id = $1 AND t.code = '21040' AND t.deleted_at IS NULL`, pid).Scan(&areaVal)
	if areaVal != "11" {
		t.Errorf("区域选项值应是 area id 11：%q", areaVal)
	}

	// 方案基础价 = (10 + 1 个 IP×10) × 2 = 40；数量型 / 是否 的计价项 min_quantity = 0
	var basePrice string
	_ = pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly' AND status = 1`, pid).Scan(&basePrice)
	if basePrice != "40.00" {
		t.Errorf("月付基础价应为 40.00：%q", basePrice)
	}
	minQty := map[string]int{}
	rows, _ = pool.Query(ctx, `SELECT pi.spec_code, pi.min_quantity FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pp.product_id = $1 AND pp.billing_cycle = 'monthly'`, pid)
	for rows.Next() {
		var codeV string
		var mq int
		_ = rows.Scan(&codeV, &mq)
		minQty[codeV] = mq
	}
	rows.Close()
	for _, k := range []string{"21044", "21045", "21046", "21047"} {
		if mq, ok := minQty[k]; !ok || mq != 0 {
			t.Errorf("%s 的 min_quantity 应为 0：%v", k, minQty)
		}
	}
	if minQty["21042"] != 1 {
		t.Errorf("按子项 id 分档的下拉照旧 min_quantity 1：%v", minQty)
	}

	// 商品卡片起价（口径同 pricing_service.EntryPrices：基础价 + 每个阶梯项最便宜那档）= 40
	var entry string
	_ = pool.QueryRow(ctx, `SELECT (pp.base_price + COALESCE((SELECT SUM(m) FROM (
			SELECT (SELECT MIN(pt.flat_fee + pt.unit_price * pt.tier_start) FROM pricing_tiers pt WHERE pt.pricing_item_id = pi.id) AS m
			FROM pricing_items pi WHERE pi.plan_id = pp.id AND pi.price_type = 'tiered') x), 0))::numeric(12,2)::text
		FROM pricing_plans pp WHERE pp.product_id = $1 AND pp.billing_cycle = 'monthly' AND pp.status = 1`, pid).Scan(&entry)
	if entry != "40.00" {
		t.Errorf("卡片起价应为 40.00：%q", entry)
	}

	ps := pricing_service.Get()
	cycle, qty := int32(1), int32(1)
	quote := func(specs map[string]any) *pricing.CalculatePriceResp {
		t.Helper()
		sp, _ := structpb.NewStruct(specs)
		r, rc := ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: sp, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
		if rc != code.PricingSuccess {
			t.Fatalf("calc %v: code %d", specs, rc)
		}
		return r
	}
	def := map[string]any{"21040": "11", "21041": "87524", "21042": "87526", "21043": "87527", "21044": float64(5), "21045": "0", "21046": float64(1), "21047": float64(0)}
	// 默认配置 = 40；数据盘 0 / 是否「否」都按 0 算（以前 0 被抬成 1：多收 1GB、按「是」收）
	r := quote(def)
	if r.FinalPrice != "40.00" {
		t.Errorf("默认配置 = %s, want 40.00 (%+v)", r.FinalPrice, r.Details)
	}
	for _, d := range r.Details {
		if (d.SpecCode == "21047" || d.SpecCode == "21045" || d.SpecCode == "21046") && d.Subtotal != "0.00" {
			t.Errorf("默认配置下 %s 小计应为 0：%+v", d.SpecCode, d)
		}
	}
	// 3 个 IP + 20G 数据盘 + 10M 带宽 + 备份：上游 115 × 2 = 230；明细里数量就是数量
	cfg := map[string]any{}
	for k, v := range def {
		cfg[k] = v
	}
	cfg["21044"], cfg["21045"], cfg["21046"], cfg["21047"] = float64(10), "1", float64(3), float64(20)
	r = quote(cfg)
	if r.FinalPrice != "230.00" {
		t.Errorf("高配 = %s, want 230.00 (%+v)", r.FinalPrice, r.Details)
	}
	lines := map[string]string{}
	for _, d := range r.Details {
		lines[d.SpecCode] = d.Quantity + "→" + d.Subtotal
	}
	if lines["21046"] != "3→40.00" || lines["21047"] != "20→40.00" || lines["21044"] != "10→100.00" || lines["21045"] != "1→10.00" {
		t.Errorf("明细：%v", lines)
	}

	// 「同步上游规格」对跟随上游的商品也重算价格：把价改乱，同步一次应恢复
	if _, err := pool.Exec(ctx, `UPDATE pricing_plans SET base_price = 1 WHERE product_id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	sr, err := SyncUpstreamSpecs(ctx, pid)
	if err != nil {
		t.Fatalf("sync specs: %v", err)
	}
	if sr.Priced == 0 || sr.Specs != 8 {
		t.Errorf("同步结果：%+v", sr)
	}
	if r := quote(def); r.FinalPrice != "40.00" {
		t.Errorf("同步上游规格后默认配置应回到 40.00：%s", r.FinalPrice)
	}
}

// 升级前同步的商品：列进待同步，一键同步后清掉；之后规格快照还存着旧子项 id 的实例 / 订单被列出来。
func TestPendingUpstreamResync_FinanceLegacy(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	pool := globals.DB.Pool
	var tenantID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&tenantID); err != nil {
		t.Skipf("库里没有租户：%v", err)
	}
	var rtID int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status, sort_order, created_at, updated_at)
		VALUES ('fin-legacy', $1, 'mofang_finance', 1, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("fin_legacy_%d", time.Now().UnixNano())).Scan(&rtID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM cloud_resource_types WHERE id = $1`, rtID)
	cat := financeFixtureCatalog(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return cat, nil
	}
	defer func() { resolveCatalog = old }()

	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "老财务待同步", CategoryID: tc.childID, ResourceTypeID: rtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_pid": "1203", "case": "legacy"},
		Markup:          map[string]any{"type": "percent", "value": "0"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	pid := res.ID
	defer cleanupFollowProduct(context.Background(), pid)

	// 退回升级前的样子：状态里没有插件版本，IP数量还是「下拉选子项 id」
	if _, err := pool.Exec(ctx, `UPDATE products SET extra = extra #- '{upstream_follow,plugin_version}' WHERE id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	var tplID int64
	if err := pool.QueryRow(ctx, `UPDATE spec_templates SET input_type = 'select', min_value = NULL, max_value = NULL
		WHERE product_id = $1 AND code = '21046' AND deleted_at IS NULL RETURNING id`, pid).Scan(&tplID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status, created_at, updated_at)
		VALUES ($1, 'IP数量', '87529', 1, 0, 1, NOW(), NOW())`, tplID); err != nil {
		t.Fatal(err)
	}
	var instID, orderID int64
	if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, current_price, billing_status)
		VALUES ($1, $2, 'legacy-ins', '{"21046":"87529","21047":"0"}'::jsonb, 1, 'prepaid', 20, 'normal') RETURNING id`, tenantID, pid).Scan(&instID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM service_instances WHERE id = $1`, instID)
	if err := pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, order_no, type, status, expires_at)
		VALUES ($1, $2, 'new', 0, NOW() + interval '30 minutes') RETURNING id`, tenantID, fmt.Sprintf("FINLEGACY%d", time.Now().UnixNano())).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM orders WHERE id = $1`, orderID)
	if _, err := pool.Exec(ctx, `INSERT INTO order_items (order_id, product_id, product_name, specs_snapshot, pricing_snapshot, quantity, unit_price, amount, type, billing_type)
		VALUES ($1, $2, 'legacy', '{"21046":"87529","21047":"500"}'::jsonb, '{}'::jsonb, 1, 20, 20, 'new', 'prepaid')`, orderID, pid); err != nil {
		t.Fatal(err)
	}

	// 两个自定价商品：一个是「同步上游规格」建的（spec_map 是 code=上游 id），一个是手写映射
	var customIDs []int64 // 先于 teardownProductTest 删（商品挂在测试分类上）
	defer func() {
		for _, id := range customIDs {
			_, _ = pool.Exec(context.Background(), `DELETE FROM products WHERE id = $1`, id)
		}
	}()
	customID := func(specMap string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, provision_params)
			VALUES ($1, $2, 'fin-custom', $3, '{"billing_type":1}'::jsonb, jsonb_build_object('upstream_pid','1203','spec_map',$4::text)) RETURNING id`,
			tc.childID, rtID, fmt.Sprintf("fin_custom_%d", time.Now().UnixNano()), specMap).Scan(&id); err != nil {
			t.Fatal(err)
		}
		customIDs = append(customIDs, id)
		return id
	}
	syncedCustom, handCustom := customID(`{"21046":"21046","21047":"21047"}`), customID(`{"cpu":"12"}`)

	rep, err := ListPendingUpstreamResync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !pendingHas(rep.Products, pid) {
		t.Fatalf("升级前同步的跟随上游商品应列进待同步：%+v", rep.Products)
	}
	if !pendingHas(rep.CustomProducts, syncedCustom) || pendingHas(rep.CustomProducts, handCustom) || pendingHas(rep.CustomProducts, pid) {
		t.Errorf("自定价：同步来的要列、手写映射的不列：%+v", rep.CustomProducts)
	}
	if legacyInstanceOf(rep, instID) != nil {
		t.Errorf("还没同步（IP数量还是下拉）时不该列实例")
	}

	results, err := RunPendingUpstreamResync(ctx, []int64{pid})
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("一键同步：%v %+v", err, results)
	}
	rep, err = ListPendingUpstreamResync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pendingHas(rep.Products, pid) {
		t.Errorf("同步过的商品不该再列")
	}
	li := legacyInstanceOf(rep, instID)
	if li == nil || len(li.Issues) != 1 || li.Issues[0].SpecCode != "21046" || li.Issues[0].Value != "87529" || li.Issues[0].Expect != "1–256个" {
		t.Fatalf("实例应列出 IP数量 87529：%+v", li)
	}
	var lo *LegacyOrder
	for i := range rep.Orders {
		if rep.Orders[i].OrderID == orderID {
			lo = &rep.Orders[i]
		}
	}
	if lo == nil || len(lo.Issues) != 2 {
		t.Fatalf("待支付订单应列出 IP数量 87529 与数据盘 500：%+v", lo)
	}
	// 旧取值记下了（实例里 IP 恰好写 1 也认得出是不是旧 id，这里是 87529）
	var legacyRaw string
	_ = pool.QueryRow(ctx, `SELECT COALESCE(extra->'upstream_legacy_values','{}')::text FROM products WHERE id = $1`, pid).Scan(&legacyRaw)
	if !strings.Contains(legacyRaw, "87529") {
		t.Errorf("旧选项值应记进 extra：%s", legacyRaw)
	}
}

func pendingHas(list []PendingResyncProduct, id int64) bool {
	for _, p := range list {
		if p.ID == id {
			return true
		}
	}
	return false
}

func legacyInstanceOf(rep *PendingResyncReport, id int64) *LegacyInstance {
	for i := range rep.Instances {
		if rep.Instances[i].ID == id {
			return &rep.Instances[i]
		}
	}
	return nil
}

// numEq 数值列的文本比较（numeric 可能带小数位：1.00 = 1）。
func numEq(a, b string) bool {
	return strings.TrimSpace(a) != "" && money.Parse(a).Equal(money.Parse(b))
}

func TestVersionLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"", "1.0.3", true}, {"1.0.2", "1.0.3", true}, {"1.0.3", "1.0.3", false}, {"1.0.10", "1.0.3", false}, {"1.0.4", "1.0.3", false}, {"v1.0.2", "1.0.3", true}} {
		if got := versionLess(c.a, c.b); got != c.want {
			t.Errorf("versionLess(%q,%q) = %v", c.a, c.b, got)
		}
	}
}
