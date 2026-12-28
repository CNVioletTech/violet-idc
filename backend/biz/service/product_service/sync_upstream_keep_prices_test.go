package product_service

// 自定价商品同步上游规格（单个「从上游同步规格」和批量「更新已导入」同一套规则）：
//   - 已有档位、已有数量段的售价一个不动；
//   - 上游新增的档位、放大的上限按成本价补上，结果里点名是哪几档；
//   - 有方案定不了价（上游停卖了它的周期）时先不放开，点名是哪个方案；
//   - 站长停用的规格、档位同步以后还是停用，上游新增的照常启用。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

// keepPlugin 假上游：fakeBatchUpstream 的商品 + 一个数量型规格「独立IP」（1 到 max 个，每个 5 元，价格有上界，
// 和老财务的数量型配置项一样）。extraCPU 多出来的 CPU 档位，dropYear 不再卖年付。
type keepPlugin struct {
	specSyncFakePlugin
	max      int
	dropYear bool
	noYear4  bool                             // CPU 4 核没有年付价
	mod      func(up *plugin.UpstreamProduct) // 再改一层
	catErr   error                            // 全貌读不到（配置项照样读得到）
	barrier  *sync.WaitGroup                  // 读完全貌先等齐：两次同步同时点
}

func (p *keepPlugin) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	if p.catErr != nil {
		return nil, p.catErr
	}
	up, err := p.build(ctx, params)
	if p.barrier != nil {
		p.barrier.Done()
		p.barrier.Wait()
	}
	return up, err
}

func (p *keepPlugin) build(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	up, err := p.specSyncFakePlugin.GetUpstreamProduct(ctx, params)
	if err != nil {
		return nil, err
	}
	cp := *up
	cp.Specs = append(append([]plugin.ProductSpec{}, up.Specs...), plugin.ProductSpec{Code: "ipn", Name: "独立IP", Type: "number", Input: "slider",
		Unit: "个", Min: 1, Max: float64(p.max), Step: 1, Default: "1"})
	t := []plugin.UpstreamTier{{Start: "1", End: fmt.Sprint(p.max + 1), Unit: "5", Flat: "0.00"}}
	cp.Prices = append(append([]plugin.UpstreamPrice{}, up.Prices...), plugin.UpstreamPrice{SpecCode: "ipn", Tiers: map[string][]plugin.UpstreamTier{"37": t, "40": t}})
	if p.noYear4 {
		for i := range cp.Prices {
			if cp.Prices[i].SpecCode == "cpu" && cp.Prices[i].Value == "4" {
				delete(cp.Prices[i].Prices, "40")
			}
		}
	}
	if p.dropYear {
		cp.Cycles = nil
		for _, c := range up.Cycles {
			if c.Months != 12 {
				cp.Cycles = append(cp.Cycles, c)
			}
		}
	}
	if p.mod != nil {
		p.mod(&cp)
	}
	return &cp, nil
}

func (p *keepPlugin) ListProductSpecs(ctx context.Context, params map[string]any) ([]plugin.ProductSpec, error) {
	up, err := p.build(ctx, params)
	if err != nil {
		return nil, err
	}
	return up.Specs, nil
}

type keepEnv struct {
	*batchTestEnv
	t   *testing.T
	ctx context.Context
	up  *keepPlugin
	pid int64
}

// setupKeep 一个自定价的转售商品（u5），每个周期一张基础价 50 的方案，还没同步过规格。
func setupKeep(t *testing.T, cycles ...string) *keepEnv {
	t.Helper()
	e, ctx := setupBatchTest(t)
	p := &keepPlugin{specSyncFakePlugin: specSyncFakePlugin{name: e.plug, f: e.fake}, max: 100}
	plugin.Register(p)
	if globals.PluginManager == nil {
		if err := globals.InitPluginManager(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := globals.PluginManager.SetEnabled(ctx, e.plug, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = globals.PluginManager.SetEnabled(context.Background(), e.plug, false)
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM plugins WHERE name = $1`, e.plug)
	})
	k := &keepEnv{batchTestEnv: e, t: t, ctx: ctx, up: p, pid: e.products[0]}
	for _, cy := range cycles {
		k.addPlan(cy)
	}
	return k
}

func (k *keepEnv) addPlan(cycle string) {
	k.t.Helper()
	k.exec(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status, created_at, updated_at)
		VALUES ($1, $3, 'prepaid', $3, '50.00', $2, 1, 1, NOW(), NOW())`, k.pid, currency.Base(), cycle)
}

func (k *keepEnv) exec(sql string, args ...any) {
	k.t.Helper()
	if _, err := globals.DB.Pool.Exec(k.ctx, sql, args...); err != nil {
		k.t.Fatal(err)
	}
}

// change 改一下上游，并清掉目录缓存。
func (k *keepEnv) change(f func(p *keepPlugin)) {
	f(k.up)
	catalogCache.Range(func(key, _ any) bool { catalogCache.Delete(key); return true })
}

// syncers 两条入口。返回值是结果的 JSON（结构化点名和提示都在里面）。
var keepSyncers = []struct {
	name string
	run  func(k *keepEnv) string
}{
	{"单个同步", func(k *keepEnv) string {
		k.t.Helper()
		r, err := SyncUpstreamSpecs(k.ctx, k.pid)
		if err != nil {
			k.t.Fatalf("单个同步：%v", err)
		}
		s, _ := sonic.MarshalString(r)
		return s
	}},
	{"批量更新", func(k *keepEnv) string {
		k.t.Helper()
		_, res := batchUpdateOne(k.t, k.ctx, k.batchTestEnv, "u5")
		if res == nil || res.Action != "updated" {
			k.t.Errorf("批量更新应成功：%+v", res)
			return ""
		}
		for i := range res.Updates {
			res.Updates[i].Note = "" // 预览里的固定说明，不算点名
		}
		s, _ := sonic.MarshalString(res.Updates)
		return s
	}},
}

func (k *keepEnv) first() {
	k.t.Helper()
	if _, err := SyncUpstreamSpecs(k.ctx, k.pid); err != nil {
		k.t.Fatal(err)
	}
}

// buy 客户新购（cycle 1 月付 / 4 年付）：先过下单校验再询价；买不了回「买不了」。
func (k *keepEnv) buy(cycle int32, specs map[string]any) string {
	k.t.Helper()
	cp := map[string]any{}
	for key, v := range specs {
		cp[key] = v
	}
	if rc := specrules.PreparePurchase(k.ctx, k.pid, 0, cp); rc != code.Success {
		return "买不了"
	}
	if rc := specrules.CheckPurchase(k.ctx, k.pid, cp); rc != code.Success {
		return "买不了"
	}
	st, err := structpb.NewStruct(cp)
	if err != nil {
		k.t.Fatal(err)
	}
	q := int32(1)
	resp, rc := pricing_service.Get().PurchaseQuote(k.ctx, app.NewContext(0), &pricing.CalculatePriceReq{ProductId: k.pid, Specs: st, BillingType: 1, BillingCycle: &cycle, Quantity: &q})
	if rc != code.PricingSuccess {
		return "买不了"
	}
	return resp.FinalPrice
}

func (k *keepEnv) want(what, got, want string) {
	k.t.Helper()
	if got != want {
		k.t.Errorf("%s：应 %s，得到 %s", what, want, got)
	}
}

// setTier 站长在计价页改一档的价。
func (k *keepEnv) setTier(cycle, spec, start, unit, flat string) {
	k.t.Helper()
	tag, err := globals.DB.Pool.Exec(k.ctx, `UPDATE pricing_tiers pt SET unit_price = $4::numeric, flat_fee = $5::numeric
		FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pi.id = pt.pricing_item_id AND pp.product_id = $1 AND pp.billing_cycle = $2 AND pi.spec_code = $3 AND pt.tier_start = $6::numeric`,
		k.pid, cycle, spec, unit, flat, start)
	if err != nil || tag.RowsAffected() != 1 {
		k.t.Fatalf("改 %s %s 起点 %s：%v，改到 %d 行", cycle, spec, start, err, tag.RowsAffected())
	}
}

// addTier 站长在计价页给一项加一档。
func (k *keepEnv) addTier(cycle, spec, start string, end any, unit, flat string) {
	k.t.Helper()
	tag, err := globals.DB.Pool.Exec(k.ctx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
		SELECT pi.id, $4::numeric, $5::numeric, $6::numeric, $7::numeric FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		 WHERE pp.product_id = $1 AND pp.billing_cycle = $2 AND pi.spec_code = $3`, k.pid, cycle, spec, start, end, unit, flat)
	if err != nil || tag.RowsAffected() != 1 {
		k.t.Fatalf("给 %s %s 加一档：%v", cycle, spec, err)
	}
}

func (k *keepEnv) mustMention(entry, out string, subs ...string) {
	k.t.Helper()
	for _, s := range subs {
		if !strings.Contains(out, s) {
			k.t.Errorf("%s：结果里应点名「%s」：%s", entry, s, out)
		}
	}
}

func (k *keepEnv) option(spec, value string) (status int, ok bool) {
	err := globals.DB.Pool.QueryRow(k.ctx, `SELECT so.status FROM spec_options so JOIN spec_templates st ON st.id = so.template_id
		WHERE st.product_id = $1 AND st.deleted_at IS NULL AND st.code = $2 AND so.value = $3`, k.pid, spec, value).Scan(&status)
	return status, err == nil
}

func (k *keepEnv) maxOf(spec string) string {
	var s string
	_ = globals.DB.Pool.QueryRow(k.ctx, `SELECT trim_scale(max_value)::text FROM spec_templates WHERE product_id = $1 AND deleted_at IS NULL AND code = $2`, k.pid, spec).Scan(&s)
	return s
}

func ip(n string) map[string]any  { return map[string]any{"cpu": "1", "ipn": n} }
func cpu(n string) map[string]any { return map[string]any{"cpu": n, "ipn": "1"} }

// 上游什么都没变：站长改过的价一个不动，也没有可点名的。
func TestSyncKeepsEditedPrices(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.first()
			k.want("第一次同步按成本价，10 个 IP", k.buy(1, ip("10")), "100.00")
			k.setTier("monthly", "ipn", "1", "9", "0")
			k.setTier("monthly", "cpu", "2", "0", "25")
			out := s.run(k)
			k.want("10 个 IP（站长改成每个 9 元）", k.buy(1, ip("10")), "140.00")
			k.want("2 核（站长改成 25 元）", k.buy(1, cpu("2")), "84.00")
			k.want("年付 10 个 IP（没改过）", k.buy(4, ip("10")), "100.00")
			if strings.Contains(out, "成本价") || strings.Contains(out, "cost_priced") || strings.Contains(out, "held") {
				t.Errorf("没有新增的档位，不该点名：%s", out)
			}
		})
	}
}

// 上游放大上限：老的数量段还是站长的价，多出来的那段按成本价补上并点名。
func TestSyncPricesGrownRange(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.first()
			k.setTier("monthly", "ipn", "1", "9", "0")
			k.change(func(p *keepPlugin) { p.max = 200 })
			out := s.run(k)
			k.want("上限", k.maxOf("ipn"), "200")
			k.want("100 个 IP 还是站长的价", k.buy(1, ip("100")), "950.00")
			k.want("101 个 IP 按成本价", k.buy(1, ip("101")), "555.00")
			k.want("150 个 IP 按成本价", k.buy(1, ip("150")), "800.00")
			k.want("200 个 IP 按成本价", k.buy(1, ip("200")), "1050.00")
			k.want("201 个 IP 超出上限", k.buy(1, ip("201")), "买不了")
			k.want("年付 150 个 IP 按成本价", k.buy(4, ip("150")), "800.00")
			k.mustMention(s.name, out, "独立IP", "101-200个", "成本价", "monthly", "annually", "cost_priced")

			// 再同步一次：不重复补，站长改过的新价也留着
			k.setTier("monthly", "ipn", "101", "8", "0")
			s.run(k)
			k.want("再同步一次，150 个 IP 是站长改过的价", k.buy(1, ip("150")), "1250.00")
			k.want("再同步一次，100 个 IP", k.buy(1, ip("100")), "950.00")
		})
	}
}

// 以前的版本放大过上限、没补价的老商品：下次同步把那一段补上。
func TestSyncFillsRangeLeftByOldVersion(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.first()
			k.setTier("monthly", "ipn", "1", "9", "0")
			k.exec(`UPDATE spec_templates SET max_value = 200 WHERE product_id = $1 AND code = 'ipn'`, k.pid)
			k.change(func(p *keepPlugin) { p.max = 200 })
			out := s.run(k)
			k.want("150 个 IP", k.buy(1, ip("150")), "800.00")
			k.want("100 个 IP", k.buy(1, ip("100")), "950.00")
			k.mustMention(s.name, out, "独立IP", "101-200个")
		})
	}
}

// 上游新增档位：夹在中间的、排在最后的都按成本价补上，原有档位（含比它大的）价不动。
func TestSyncPricesNewOptions(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.change(func(p *keepPlugin) { p.extraCPU = map[string][2]string{"8": {"90.00", "900.00"}} })
			k.first()
			k.setTier("monthly", "cpu", "2", "0", "25")
			k.setTier("monthly", "cpu", "8", "0", "120")
			k.change(func(p *keepPlugin) {
				p.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}, "8": {"90.00", "900.00"}, "16": {"200.00", "2000.00"}}
			})
			out := s.run(k)
			k.want("1 核", k.buy(1, cpu("1")), "55.00")
			k.want("2 核还是站长的价", k.buy(1, cpu("2")), "80.00")
			k.want("4 核按成本价", k.buy(1, cpu("4")), "115.00")
			k.want("8 核还是站长的价", k.buy(1, cpu("8")), "175.00")
			k.want("16 核按成本价", k.buy(1, cpu("16")), "255.00")
			k.want("年付 4 核按成本价", k.buy(4, cpu("4")), "655.00")
			k.mustMention(s.name, out, "CPU", "4核", "16核", "成本价")
			if strings.Contains(out, "8核") {
				t.Errorf("8 核不是新增的，不该点名：%s", out)
			}
		})
	}
}

// 站长按量定价（单价 × 数量，不封顶）的计价项本来就盖住新档位、新上限：不动它。
func TestSyncKeepsOwnerFormula(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.first()
			k.exec(`UPDATE pricing_items pi SET price_type = 'per_unit', unit_price = 7 FROM pricing_plans pp
				WHERE pp.id = pi.plan_id AND pp.product_id = $1 AND pi.spec_code IN ('cpu', 'ipn')`, k.pid)
			k.change(func(p *keepPlugin) { p.max = 200; p.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}} })
			s.run(k)
			k.want("4 核 × 7 + 150 个 IP × 7", k.buy(1, map[string]any{"cpu": "4", "ipn": "150"}), "1128.00")
		})
	}
}

// 上游新增整个规格：按成本价写成新的计价项，原有的价不动。
func TestSyncPricesNewSpec(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.first()
			k.setTier("monthly", "cpu", "2", "0", "25")
			// 装成第一次同步时上游还没有「独立IP」
			k.exec(`DELETE FROM pricing_items USING pricing_plans pp WHERE pp.id = plan_id AND pp.product_id = $1 AND spec_code = 'ipn'`, k.pid)
			k.exec(`DELETE FROM spec_templates WHERE product_id = $1 AND code = 'ipn'`, k.pid)
			out := s.run(k)
			k.want("10 个 IP 按成本价", k.buy(1, ip("10")), "100.00")
			k.want("2 核还是站长的价", k.buy(1, cpu("2")), "80.00")
			k.mustMention(s.name, out, "独立IP", "成本价")
		})
	}
}

// 上游停卖年付又放大了上限、加了档位：年付方案定不了价，先不放开并点名；站长补上价（或停用方案）再同步就放开。
func TestSyncHoldsWhatAPlanCannotPrice(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.first()
			k.change(func(p *keepPlugin) {
				p.max, p.dropYear, p.extraCPU = 200, true, map[string][2]string{"4": {"60.00", "600.00"}}
			})
			out := s.run(k)
			k.want("上限先不放大", k.maxOf("ipn"), "100")
			k.want("年付 150 个 IP", k.buy(4, ip("150")), "买不了")
			k.want("月付 150 个 IP", k.buy(1, ip("150")), "买不了")
			k.want("年付 100 个 IP 照旧", k.buy(4, ip("100")), "550.00")
			if _, ok := k.option("cpu", "4"); ok {
				t.Errorf("4 核在年付方案里没有价，应先不加")
			}
			k.mustMention(s.name, out, "独立IP", "101-200个", "4核", "annually", "held", "上游没有这个计费周期的价")

			// 站长照提示给年付补上价
			k.addTier("annually", "ipn", "101", "201", "40", "0")
			k.exec(`UPDATE pricing_tiers pt SET tier_end = 4 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
				WHERE pi.id = pt.pricing_item_id AND pp.product_id = $1 AND pp.billing_cycle = 'annually' AND pi.spec_code = 'cpu' AND pt.tier_start = 2`, k.pid)
			k.addTier("annually", "cpu", "4", nil, "0", "700")
			s.run(k)
			k.want("补价后上限放开", k.maxOf("ipn"), "200")
			k.want("年付 150 个 IP 按站长补的价", k.buy(4, ip("150")), "6050.00")
			k.want("月付 150 个 IP 按成本价", k.buy(1, ip("150")), "800.00")
			k.want("年付 4 核按站长补的价", k.buy(4, cpu("4")), "755.00")
			k.want("月付 4 核按成本价", k.buy(1, cpu("4")), "115.00")
		})
	}
}

// 同上，换成停用那张方案：再同步就放开。
func TestSyncReleasesHoldWhenPlanDisabled(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.first()
			k.change(func(p *keepPlugin) { p.max, p.dropYear = 200, true })
			k.exec(`UPDATE pricing_plans SET status = 2 WHERE product_id = $1 AND billing_cycle = 'annually'`, k.pid)
			out := s.run(k)
			k.want("上限", k.maxOf("ipn"), "200")
			k.want("月付 150 个 IP", k.buy(1, ip("150")), "800.00")
			k.mustMention(s.name, out, "annually", "停用") // 重新启用前要先补价，得说一声
		})
	}
}

// 上游这个周期还在，只是新档位没给年付价：同样先不加这一档。
func TestSyncHoldsOptionWithoutCyclePrice(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.first()
			k.change(func(p *keepPlugin) { p.noYear4, p.extraCPU = true, map[string][2]string{"4": {"60.00", "600.00"}} })
			out := s.run(k)
			if _, ok := k.option("cpu", "4"); ok {
				t.Errorf("4 核没有年付价，应先不加")
			}
			k.want("年付 2 核照旧", k.buy(4, cpu("2")), "235.00")
			k.mustMention(s.name, out, "4核", "annually")
		})
	}
}

// 一口价方案（一条计价项都没有）批量更新：老档位还是不另收钱，只有新档位按成本价。
func TestBatchUpdateFlatPricePlan(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.exec(`DELETE FROM pricing_items USING pricing_plans pp WHERE pp.id = plan_id AND pp.product_id = $1`, k.pid)
	k.want("前提：一口价", k.buy(1, map[string]any{"cpu": "2", "ipn": "100"}), "50.00")
	k.change(func(p *keepPlugin) { p.max, p.extraCPU = 200, map[string][2]string{"4": {"60.00", "600.00"}} })
	out := keepSyncers[1].run(k)
	k.want("老档位还是一口价", k.buy(1, map[string]any{"cpu": "2", "ipn": "100"}), "50.00")
	k.want("新档位 4 核", k.buy(1, map[string]any{"cpu": "4", "ipn": "1"}), "110.00")
	k.want("新上限里的 150 个 IP", k.buy(1, map[string]any{"cpu": "1", "ipn": "150"}), "800.00")
	k.mustMention("批量更新", out, "4核", "101-200个")
}

// 新建的方案还没有计价项：单个同步一次就整套按成本价写好（一直以来的用法）。
func TestSingleSyncFillsNewPlan(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.setTier("monthly", "ipn", "1", "9", "0")
	k.addPlan("annually")
	k.want("前提：新方案没有计价项", k.buy(4, ip("10")), "50.00")
	k.first()
	k.want("年付 10 个 IP", k.buy(4, ip("10")), "100.00")
	k.want("年付 2 核", k.buy(4, cpu("2")), "235.00")
	k.want("月付还是站长的价", k.buy(1, ip("10")), "140.00")
}

// 站长停用的规格、档位，同步以后还是停用；上游新增的照常启用；默认档被停用时换成一个能选的。
func TestSyncKeepsDisabledSpecsAndOptions(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.first()
			k.exec(`UPDATE spec_options so SET status = 0 FROM spec_templates st WHERE st.id = so.template_id AND st.product_id = $1 AND st.code = 'cpu' AND so.value = '1'`, k.pid)
			k.exec(`UPDATE spec_templates SET status = 0 WHERE product_id = $1 AND code = 'bw'`, k.pid)
			k.change(func(p *keepPlugin) { p.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}} })
			s.run(k)
			if st, ok := k.option("cpu", "1"); !ok || st == 1 {
				t.Errorf("站长停用的 1 核同步后又能买了：status=%d", st)
			}
			if st, _ := k.option("cpu", "2"); st != 1 {
				t.Errorf("没停用的 2 核应照旧启用：status=%d", st)
			}
			if st, _ := k.option("cpu", "4"); st != 1 {
				t.Errorf("上游新增的 4 核应启用：status=%d", st)
			}
			var bw int
			var def string
			_ = globals.DB.Pool.QueryRow(k.ctx, `SELECT status FROM spec_templates WHERE product_id = $1 AND code = 'bw' AND deleted_at IS NULL`, k.pid).Scan(&bw)
			_ = globals.DB.Pool.QueryRow(k.ctx, `SELECT default_value FROM spec_templates WHERE product_id = $1 AND code = 'cpu' AND deleted_at IS NULL`, k.pid).Scan(&def)
			if bw == 1 {
				t.Errorf("站长停用的带宽规格同步后又启用了")
			}
			if def != "2" {
				t.Errorf("默认档 1 核已停用，默认值应换成能选的 2 核：%q", def)
			}
			k.want("不带 CPU 下单按默认档 2 核", k.buy(1, map[string]any{"ipn": "1"}), "73.00")
		})
	}
}

// 跟随上游的商品走另一条同步，停用的同样保留。
func TestFollowResyncKeepsDisabledSpecsAndOptions(t *testing.T) {
	e, ctx := setupBatchTest(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return e.fake, nil
	}
	t.Cleanup(func() { resolveCatalog = old })
	k := &keepEnv{batchTestEnv: e, t: t, ctx: ctx, pid: batchImportOne(t, ctx, e, "u1", nil, 2)}
	k.exec(`UPDATE spec_options so SET status = 2 FROM spec_templates st WHERE st.id = so.template_id AND st.product_id = $1 AND st.code = 'cpu' AND so.value = '2'`, k.pid)
	k.exec(`UPDATE spec_templates SET status = 0 WHERE product_id = $1 AND code = 'data_disk_size'`, k.pid)
	if _, err := ResyncUpstreamProduct(ctx, k.pid, true); err != nil {
		t.Fatal(err)
	}
	if st, _ := k.option("cpu", "2"); st != 2 {
		t.Errorf("停用的 2 核应原样保留：status=%d", st)
	}
	if st, _ := k.option("cpu", "1"); st != 1 {
		t.Errorf("1 核应照旧启用：status=%d", st)
	}
	var disk int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM spec_templates WHERE product_id = $1 AND code = 'data_disk_size' AND deleted_at IS NULL`, k.pid).Scan(&disk)
	if disk != 0 {
		t.Errorf("停用的数据盘规格应原样保留：status=%d", disk)
	}
}

// 新档位和一个没单独配价的老档位落在同一段里：切开以后老档位还是原来的价，几个新档位各按各的成本价。
func TestSyncSplitsSharedTier(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.change(func(p *keepPlugin) { p.extraCPU = map[string][2]string{"8": {"90.00", "900.00"}} })
			k.first()
			// 站长把 2 核、8 核合成一档 25 元
			k.exec(`DELETE FROM pricing_tiers pt USING pricing_items pi, pricing_plans pp WHERE pi.id = pt.pricing_item_id AND pp.id = pi.plan_id
				AND pp.product_id = $1 AND pi.spec_code = 'cpu' AND pt.tier_start = 8`, k.pid)
			k.exec(`UPDATE pricing_tiers pt SET tier_end = NULL, flat_fee = 25 FROM pricing_items pi, pricing_plans pp WHERE pi.id = pt.pricing_item_id AND pp.id = pi.plan_id
				AND pp.product_id = $1 AND pi.spec_code = 'cpu' AND pt.tier_start = 2`, k.pid)
			k.change(func(p *keepPlugin) {
				p.extraCPU = map[string][2]string{"4": {"40.00", ""}, "6": {"60.00", ""}, "8": {"90.00", ""}, "16": {"200.00", ""}, "32": {"400.00", ""}}
			})
			s.run(k)
			for v, want := range map[string]string{"1": "55.00", "2": "80.00", "4": "95.00", "6": "115.00", "8": "80.00", "16": "255.00", "32": "455.00"} {
				k.want(v+" 核", k.buy(1, cpu(v)), want)
			}
			// 每个数量只落在一段里，没有重叠
			var overlap int
			_ = globals.DB.Pool.QueryRow(k.ctx, `SELECT COUNT(*) FROM pricing_tiers a JOIN pricing_tiers b ON b.pricing_item_id = a.pricing_item_id AND b.id > a.id
				JOIN pricing_items pi ON pi.id = a.pricing_item_id JOIN pricing_plans pp ON pp.id = pi.plan_id
				WHERE pp.product_id = $1 AND a.tier_start < COALESCE(b.tier_end, 1e9) AND b.tier_start < COALESCE(a.tier_end, 1e9)`, k.pid).Scan(&overlap)
			if overlap != 0 {
				t.Errorf("有 %d 对阶梯重叠", overlap)
			}
		})
	}
}

// 方案按外币定价：补的成本价也折成外币；没有汇率的定不了价，先不放开。
func TestSyncFillsForeignCurrencyPlan(t *testing.T) {
	k := setupKeep(t, "monthly", "annually")
	k.first()
	k.exec(`INSERT INTO currencies (code, name, symbol, decimals, enabled, sort) VALUES ('XTS', '测试币', 'T', 2, true, 9)
		ON CONFLICT (code) DO UPDATE SET enabled = true`)
	k.exec(`INSERT INTO exchange_rates (code, rate, effective_at) VALUES ('XTS', 8, NOW() - interval '1 minute')`)
	dropRate := func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM exchange_rates WHERE code = 'XTS'`)
		currency.Invalidate()
	}
	t.Cleanup(dropRate)
	currency.Invalidate()
	k.exec(`UPDATE pricing_plans SET currency = 'XTS' WHERE product_id = $1 AND billing_cycle = 'monthly'`, k.pid)
	k.change(func(p *keepPlugin) { p.max = 200; p.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}} })
	out := keepSyncers[0].run(k)
	k.mustMention("单个同步", out, "0.6250/个 XTS", "7.50 XTS")
	flat, _ := tierFlat(k.ctx, k.pid, "monthly", "cpu", "4")
	k.want("4 核（60 ÷ 8）", flat, "7.50")

	dropRate()
	k.change(func(p *keepPlugin) { p.max = 300 })
	out = keepSyncers[0].run(k)
	k.want("缺汇率，上限先不放大", k.maxOf("ipn"), "200")
	k.mustMention("单个同步", out, "201-300个", "XTS 没有可用汇率")
}

// 上游这次的报价没拿全：新增的部分没有价，先不放开；已有的照旧。
func TestSyncHoldsWhenUpstreamPricesIncomplete(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.setTier("monthly", "ipn", "1", "9", "0")
	k.change(func(p *keepPlugin) { p.max = 200; p.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}} })
	k.fake.mu.Lock()
	k.fake.broken[k.id("u5")] = true
	k.fake.mu.Unlock()
	out := keepSyncers[0].run(k)
	k.want("上限", k.maxOf("ipn"), "100")
	k.want("100 个 IP", k.buy(1, ip("100")), "950.00")
	if _, ok := k.option("cpu", "4"); ok {
		t.Errorf("4 核没有价，应先不加")
	}
	k.mustMention("单个同步", out, "4核", "101-200个", "报价没有拿全")
}

// 档位全换了、又有方案定不了新档位的价：整个不保存。只去掉新档位的话这一项一档都不剩，会变成客户随便填。
func TestSyncRefusesWhenAllOptionsReplaced(t *testing.T) {
	k := setupKeep(t, "monthly", "annually")
	k.first()
	k.exec(`UPDATE spec_options so SET value = '9' || so.value FROM spec_templates st WHERE st.id = so.template_id AND st.product_id = $1 AND st.code = 'cpu'`, k.pid)
	k.exec(`UPDATE pricing_tiers pt SET tier_start = 90 + tier_start, tier_end = 90 + tier_end FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pi.id = pt.pricing_item_id AND pp.product_id = $1 AND pi.spec_code = 'cpu'`, k.pid)
	k.change(func(p *keepPlugin) { p.dropYear = true })
	_, err := SyncUpstreamSpecs(k.ctx, k.pid)
	if err == nil || !strings.Contains(err.Error(), "没有保存") || !strings.Contains(err.Error(), "annually") {
		t.Fatalf("应不保存并点名方案：%v", err)
	}
	if _, ok := k.option("cpu", "91"); !ok {
		t.Errorf("没保存的同步不该改规格")
	}
}

// 没同步过规格的商品，批量更新不替站长做第一次（会生成整套成本价），请他单独点。
func TestBatchUpdateRefusesFirstSync(t *testing.T) {
	k := setupKeep(t, "monthly")
	_, res := batchUpdateOne(t, k.ctx, k.batchTestEnv, "u5")
	if res == nil || res.Action != "failed" || !strings.Contains(res.Reason, "从上游同步规格") {
		t.Fatalf("应不做并说明：%+v", res)
	}
	k.want("价格没动", k.buy(1, map[string]any{}), "50.00")
}

// 复制商品：停用的档位在副本里也是停用的。
func TestCloneProductKeepsDisabledOptions(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.exec(`UPDATE spec_options so SET status = 0 FROM spec_templates st WHERE st.id = so.template_id AND st.product_id = $1 AND st.code = 'cpu' AND so.value = '2'`, k.pid)
	cid, rc := Get().CloneProduct(k.ctx, k.pid)
	if cid == 0 {
		t.Fatalf("复制失败：%d", rc)
	}
	k.pid = cid
	if st, ok := k.option("cpu", "2"); !ok || st != 0 {
		t.Errorf("副本里 2 核应还是停用：status=%d", st)
	}
	if st, _ := k.option("cpu", "1"); st != 1 {
		t.Errorf("副本里 1 核应在售：status=%d", st)
	}
}
