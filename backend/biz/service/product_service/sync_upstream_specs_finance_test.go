package product_service

// 自定价的老财务商品「同步上游规格」（2026-10-28 审查 finance-1 / finance-2 / finance-3 的回归）。
// 走真 mofang_finance 插件：商品挂一个接入点（provisioner_endpoints），接入点配置指向测试桩。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/plugins/provisioner/mfapi"

	_ "Printf/backend_template/plugins/provisioner"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

// customFinance 一个 2.2.x（mofang_finance 1.0.2）时「同步上游规格」过的自定价老财务商品。
type customFinance struct {
	t          *testing.T
	ctx        context.Context
	c          *app.RequestContext
	id         int64
	rtID       int64
	endpointID int64
	failAnnual *atomic.Bool // true：年付的 set_config 回失败（上游限流 / 超时）
}

// seedLegacyCustomFinance IP数量 21046 还是下拉、取值子项 id 87529；1.0.2 生成的计价项是 tiered、
// 阶梯 [87529, ∞) flat=10（年付 100）；运营自己定的方案基础价：月付 10、年付 100（= 上游 product_price）。
func seedLegacyCustomFinance(t *testing.T, ctx context.Context, c *app.RequestContext, categoryID int64) *customFinance {
	t.Helper()
	pool := globals.DB.Pool
	if globals.PluginManager == nil {
		if err := globals.InitPluginManager(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// 渠道要启用才取得到接入点；测完还原，别改了开发库原来的开关
	if was := globals.PluginManager.IsEnabled("mofang_finance"); !was {
		if err := globals.PluginManager.SetEnabled(ctx, "mofang_finance", true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), "mofang_finance", false) })
	}
	raw, err := os.ReadFile("../../../plugins/provisioner/testdata/mofang_finance_cn2_hk.json")
	if err != nil {
		t.Fatal(err)
	}
	p := &customFinance{t: t, ctx: ctx, c: c, failAnnual: &atomic.Bool{}}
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
			if r.Form.Get("billingcycle") == "annually" && p.failAnnual.Load() {
				v = map[string]any{"status": 400, "msg": "请求过于频繁"}
			} else {
				v = setConfig(r.Form.Get("billingcycle"))
			}
		}
		b, _ := sonic.Marshal(v)
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	cfg, _ := sonic.MarshalString(map[string]string{"base_url": srv.URL, "username": "u", "api_password": "pw"})
	if err := pool.QueryRow(ctx, `INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled)
		VALUES ('mofang_finance', 'cr-fin', $1::jsonb, true) RETURNING id`, cfg).Scan(&p.endpointID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status, sort_order, created_at, updated_at)
		VALUES ('cr-fin', $1, 'mofang_finance', 1, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("cr_fin_%d", time.Now().UnixNano())).Scan(&p.rtID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO products
		(category_id, resource_type_id, name, code, billing_types, setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status, provision_params)
		VALUES ($1, $2, 'cr 老财务自定价', $3, '{"billing_type":1}'::jsonb, 0, 1, 10, true, 0, 1,
		        jsonb_build_object('upstream_pid','1203','spec_map','{"21046":"21046"}','endpoint_id',$4::bigint))
		RETURNING id`, categoryID, p.rtID, fmt.Sprintf("cr_fin_p_%d", time.Now().UnixNano()), p.endpointID).Scan(&p.id); err != nil {
		t.Fatal(err)
	}
	var tplID int64
	if err := pool.QueryRow(ctx, `INSERT INTO spec_templates (product_id, name, code, input_type, required, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, 'IP数量', '21046', 'select', false, '87529', 0, 1, NOW(), NOW()) RETURNING id`, p.id).Scan(&tplID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status, created_at, updated_at)
		VALUES ($1, 'IP数量', '87529', 1, 0, 1, NOW(), NOW())`, tplID); err != nil {
		t.Fatal(err)
	}
	p.plan("monthly", "10.00", "10.00")
	p.plan("annually", "100.00", "100.00")
	// 先于 teardownProductTest 跑（商品挂在测试分类上）
	t.Cleanup(func() {
		bg := context.Background()
		cleanupFollowProduct(bg, p.id)
		_, _ = pool.Exec(bg, `DELETE FROM cloud_resource_types WHERE id = $1`, p.rtID)
		_, _ = pool.Exec(bg, `DELETE FROM provisioner_endpoints WHERE id = $1`, p.endpointID)
	})
	return p
}

// plan 建一个方案 + 1.0.2 留下的 IP 计价项（按子项 id 分档）。
func (p *customFinance) plan(cycle, base, flat string) int64 {
	p.t.Helper()
	pool := globals.DB.Pool
	var planID, itemID int64
	if err := pool.QueryRow(p.ctx, `INSERT INTO pricing_plans
		(product_id, name, billing_type, billing_cycle, base_price, priority, status, created_at, updated_at)
		VALUES ($1, $2, 'prepaid', $2, $3, 1, 1, NOW(), NOW()) RETURNING id`, p.id, cycle, base).Scan(&planID); err != nil {
		p.t.Fatal(err)
	}
	if err := pool.QueryRow(p.ctx, `INSERT INTO pricing_items
		(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
		VALUES ($1, '21046', 'IP数量', 'tiered', '0', '0', 1, '个', 6, '{"source":"upstream","upstream":{"87529":"10.00"}}'::jsonb) RETURNING id`,
		planID).Scan(&itemID); err != nil {
		p.t.Fatal(err)
	}
	if _, err := pool.Exec(p.ctx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
		VALUES ($1, '87529', NULL, '0', $2)`, itemID, flat); err != nil {
		p.t.Fatal(err)
	}
	return planID
}

// quote 月付（cycle=1）/ 年付（cycle=4）单台报价。
func (p *customFinance) quote(cycle int32, specs map[string]any) string {
	p.t.Helper()
	qty := int32(1)
	sp, _ := structpb.NewStruct(specs)
	r, rc := pricing_service.Get().CalculatePrice(p.ctx, p.c, &pricing.CalculatePriceReq{ProductId: p.id, Specs: sp, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if rc != code.PricingSuccess {
		p.t.Fatalf("calc %v: code %d", specs, rc)
	}
	return r.FinalPrice
}

func (p *customFinance) inputType(code string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(p.ctx, `SELECT input_type FROM spec_templates WHERE product_id = $1 AND code = $2 AND deleted_at IS NULL`, p.id, code).Scan(&s)
	return s
}

func (p *customFinance) pending() bool {
	p.t.Helper()
	rep, err := ListPendingUpstreamResync(p.ctx)
	if err != nil {
		p.t.Fatal(err)
	}
	return pendingHas(rep.CustomProducts, p.id)
}

// 默认配置（IP 1 个、数据盘不加、不备份）与 3 个 IP。
var (
	finDefaultCfg = map[string]any{"21040": "11", "21041": "87524", "21042": "87526", "21043": "87527", "21044": float64(5), "21045": "0", "21046": float64(1), "21047": float64(0)}
	finThreeIPCfg = map[string]any{"21040": "11", "21041": "87524", "21042": "87526", "21043": "87527", "21044": float64(5), "21045": "0", "21046": float64(3), "21047": float64(0)}
)

// finance-1：上游年付报价没拿到时，旧的按子项 id 分档的计价项不能留下（数量型配置会按 0 元卖），
// 整个同步不保存：规格、价格、同步戳都不动，商品留在待同步列表里；上游恢复后再同步即正常。
func TestSyncUpstreamSpecs_FinanceCustom_IncompletePriceKeepsLegacy(t *testing.T) {
	tc, _, ctx, c := setupProductTest(t)
	t.Cleanup(func() { teardownProductTest(tc) }) // 晚于商品的清理（t.Cleanup 后进先出）
	p := seedLegacyCustomFinance(t, ctx, c, tc.childID)
	if got := p.quote(1, map[string]any{"21046": "87529"}); got != "20.00" {
		t.Fatalf("同步前（2.2.x 状态）月付应为 10 + IP 10 = 20.00，实际 %s", got)
	}

	p.failAnnual.Store(true)
	if _, err := SyncUpstreamSpecs(ctx, p.id); err == nil || !strings.Contains(err.Error(), "没有保存") {
		t.Fatalf("年付报价没拿全，同步应报错不保存：%v", err)
	}
	if got := p.inputType("21046"); got != "select" {
		t.Errorf("没保存的同步不该改规格：IP数量 input_type=%s", got)
	}
	if got := p.quote(1, map[string]any{"21046": "87529"}); got != "20.00" {
		t.Errorf("没保存的同步不该动价格：%s", got)
	}
	if !p.pending() {
		t.Errorf("没同步成，商品应继续留在待同步列表里")
	}

	p.failAnnual.Store(false)
	if _, err := SyncUpstreamSpecs(ctx, p.id); err != nil {
		t.Fatalf("上游恢复后同步: %v", err)
	}
	if got := p.quote(1, finThreeIPCfg); got != "40.00" {
		t.Errorf("3 个 IP 月付：上游 10 + 3×10 = 40，本地 %s", got)
	}
	if p.pending() {
		t.Errorf("同步成功后不该再列")
	}
}

// finance-1：某个方案按外币定价但没有汇率，它的旧计价项重写不了，同样不保存。
func TestSyncUpstreamSpecs_FinanceCustom_PlanWithoutRateKeepsLegacy(t *testing.T) {
	tc, _, ctx, c := setupProductTest(t)
	t.Cleanup(func() { teardownProductTest(tc) }) // 晚于商品的清理（t.Cleanup 后进先出）
	p := seedLegacyCustomFinance(t, ctx, c, tc.childID)
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE pricing_plans SET currency = 'XYZ' WHERE product_id = $1 AND billing_cycle = 'annually'`, p.id); err != nil {
		t.Fatal(err)
	}
	_, err := SyncUpstreamSpecs(ctx, p.id)
	if err == nil || !strings.Contains(err.Error(), "annually") || !strings.Contains(err.Error(), "汇率") {
		t.Fatalf("缺汇率的方案重写不了，同步应报错并点名方案：%v", err)
	}
	if got := p.inputType("21046"); got != "select" {
		t.Errorf("没保存的同步不该改规格：%s", got)
	}
}

// finance-2：自定价商品的基础价是运营照上游 product_price 定的（不含默认 1 个 IP），档位价得按绝对价写。
func TestSyncUpstreamSpecs_FinanceCustom_AbsolutePrices(t *testing.T) {
	tc, _, ctx, c := setupProductTest(t)
	t.Cleanup(func() { teardownProductTest(tc) }) // 晚于商品的清理（t.Cleanup 后进先出）
	p := seedLegacyCustomFinance(t, ctx, c, tc.childID)
	if _, err := SyncUpstreamSpecs(ctx, p.id); err != nil {
		t.Fatalf("sync: %v", err)
	}
	// 上游：基础 10 + IP 每个 10 + 数据盘每 GB 1 + 备份 5；年付 ×10
	for _, cs := range []struct {
		cycle int32
		cfg   map[string]any
		want  string
	}{
		{1, finDefaultCfg, "20.00"},
		{1, finThreeIPCfg, "40.00"},
		{4, finThreeIPCfg, "400.00"},
		{1, map[string]any{"21044": float64(10), "21045": "1", "21046": float64(3), "21047": float64(20)}, "115.00"}, // 10+50+5+30+20
	} {
		if got := p.quote(cs.cycle, cs.cfg); got != cs.want {
			t.Errorf("周期 %d %v：上游 %s，本地 %s", cs.cycle, cs.cfg, cs.want, got)
		}
	}
	var base string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly'`, p.id).Scan(&base)
	if !numEq(base, "10") {
		t.Errorf("运营定的基础价不该被改：%s", base)
	}
}

// 存量恢复：2.3.0（插件 1.0.3）同步过的自定价商品——规格已是数量型、计价项是差价（或报价不全时留下的旧阶梯）——
// 重新列进待同步；同步时同样要求旧计价项全部重写。
func TestSyncUpstreamSpecs_FinanceCustom_Resync103(t *testing.T) {
	tc, _, ctx, c := setupProductTest(t)
	t.Cleanup(func() { teardownProductTest(tc) }) // 晚于商品的清理（t.Cleanup 后进先出）
	p := seedLegacyCustomFinance(t, ctx, c, tc.childID)
	pool := globals.DB.Pool
	// 模拟 2.3.0 下报价不全的那次同步：规格改成 slider、旧阶梯留着、同步戳 1.0.3
	if _, err := pool.Exec(ctx, `UPDATE spec_templates SET input_type = 'slider', min_value = 1, max_value = 256, default_value = '1'
		WHERE product_id = $1 AND code = '21046'`, p.id); err != nil {
		t.Fatal(err)
	}
	if err := stampSpecSyncPool(ctx, p.id, "1.0.3"); err != nil {
		t.Fatal(err)
	}
	if got := p.quote(1, map[string]any{"21046": float64(3)}); got != "10.00" {
		t.Fatalf("前提：2.3.0 留下的状态 3 个 IP 应被算成 0 元（整单 10.00），实际 %s", got)
	}
	rep, err := ListPendingUpstreamResync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var item *PendingResyncProduct
	for i := range rep.CustomProducts {
		if rep.CustomProducts[i].ID == p.id {
			item = &rep.CustomProducts[i]
		}
	}
	if item == nil || item.SyncedVersion != "1.0.3" || item.RequiredVersion != "1.0.4" {
		t.Fatalf("1.0.3 同步的自定价商品应重新列进待同步（要求 1.0.4）：%+v", item)
	}

	p.failAnnual.Store(true)
	if _, err := SyncUpstreamSpecs(ctx, p.id); err == nil {
		t.Fatalf("旧阶梯没能重写，同步应报错（这次规格没从下拉改数量，靠版本判断）")
	}
	p.failAnnual.Store(false)
	if _, err := SyncUpstreamSpecs(ctx, p.id); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := p.quote(1, finThreeIPCfg); got != "40.00" {
		t.Errorf("重新同步后 3 个 IP 月付应为 40，本地 %s", got)
	}
	if p.pending() {
		t.Errorf("1.0.4 同步过的不该再列")
	}
}

// finance-3：是否 / 区域从下拉（子项 id）改成 0/1 与 area id 后，实例快照里的旧值要列出来。
func TestPendingUpstreamResync_FinanceCustom_SelectLegacyValues(t *testing.T) {
	tc, _, ctx, c := setupProductTest(t)
	t.Cleanup(func() { teardownProductTest(tc) }) // 晚于商品的清理（t.Cleanup 后进先出）
	pool := globals.DB.Pool
	var tenantID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&tenantID); err != nil {
		t.Skipf("库里没有租户：%v", err)
	}
	p := seedLegacyCustomFinance(t, ctx, c, tc.childID)
	if _, err := SyncUpstreamSpecs(ctx, p.id); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var instID int64
	if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, current_price, billing_status)
		VALUES ($1, $2, 'legacy-ins', '{"21040":"87523","21045":"87532","21046":1,"21041":"87524"}'::jsonb, 1, 'prepaid', 25, 'normal') RETURNING id`,
		tenantID, p.id).Scan(&instID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM service_instances WHERE id = $1`, instID)
	rep, err := ListPendingUpstreamResync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	li := legacyInstanceOf(rep, instID)
	if li == nil {
		t.Fatalf("快照里区域 / 是否还是旧子项 id 的实例应列出来")
	}
	got := map[string]string{}
	for _, is := range li.Issues {
		got[is.SpecCode] = is.Value + "→" + is.Expect
	}
	if len(got) != 2 || !strings.HasPrefix(got["21040"], "87523→") || got["21045"] != "87532→否 / 是" {
		t.Errorf("应只列区域 87523 与是否 87532（操作系统 87524 仍是现行选项）：%v", got)
	}
}

func stampSpecSyncPool(ctx context.Context, productID int64, version string) error {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := stampSpecSync(ctx, tx, productID, "mofang_finance", version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
