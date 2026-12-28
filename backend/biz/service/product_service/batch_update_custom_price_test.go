package product_service

// 批量导入「更新已导入」对自定价商品写的是「已有的售价不动」，就要真的不动：
//   - 本来就是自定价的转售商品：运营在计价页把「从上游同步规格」生成的成本价档位改成带利润的价，批量更新后照旧；
//   - 跟随上游导入后「转为自定价」（确认框写「价格保留」）的商品：加价后的档位价批量更新后照旧。
// 上游新增了带价的档位时，不补价就等于新档位落进低一档按低价卖：按上游成本价补上，结果里点名（更多情形见 sync_upstream_keep_prices_test.go）。
//
// SyncUpstreamSpecs 经 globals.ProvisionerPluginForEndpoint 取插件实例：这里在插件注册表里挂一个和测试资源类型
// 同名的假插件、在测试库 plugins 表里启用，后面整条走真代码（批量预览 → 批量导入 → updateOne → SyncUpstreamSpecs）。

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/plugin"
)

// specSyncFakePlugin 注册表里的假开通插件：读上游全貌转给 fakeBatchUpstream。
type specSyncFakePlugin struct {
	name string
	f    *fakeBatchUpstream
	// extraCPU 非空时上游多一档 CPU（取值 → 月付 / 年付差价）
	extraCPU map[string][2]string
}

func (p *specSyncFakePlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypeProvisioner, Title: "spec sync fake", Version: "9.9.9"}
}
func (p *specSyncFakePlugin) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, fmt.Errorf("not used")
}
func (p *specSyncFakePlugin) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (p *specSyncFakePlugin) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (p *specSyncFakePlugin) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (p *specSyncFakePlugin) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (p *specSyncFakePlugin) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return nil, fmt.Errorf("not used")
}
func (p *specSyncFakePlugin) ListProductSpecs(ctx context.Context, params map[string]any) ([]plugin.ProductSpec, error) {
	up, err := p.GetUpstreamProduct(ctx, params)
	if err != nil {
		return nil, err
	}
	return up.Specs, nil
}
func (p *specSyncFakePlugin) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	up, err := p.f.GetUpstreamProduct(ctx, params)
	if err != nil || len(p.extraCPU) == 0 {
		return up, err
	}
	for i := range up.Specs {
		if up.Specs[i].Code != "cpu" {
			continue
		}
		vals := make([]string, 0, len(p.extraCPU))
		for v := range p.extraCPU {
			vals = append(vals, v)
		}
		sort.Slice(vals, func(a, b int) bool {
			return len(vals[a]) < len(vals[b]) || (len(vals[a]) == len(vals[b]) && vals[a] < vals[b])
		}) // 真上游的档位顺序是固定的
		for _, v := range vals {
			pr := p.extraCPU[v]
			up.Specs[i].Options = append(up.Specs[i].Options, plugin.ProductSpecOption{Label: v + "核", Value: v})
			up.Prices = append(up.Prices, plugin.UpstreamPrice{SpecCode: "cpu", Value: v, Prices: map[string]string{"37": pr[0], "40": pr[1]}})
		}
	}
	return up, nil
}

// enableSpecSyncPlugin 注册并在测试库里启用同名假插件；测完删掉 plugins 表里那一行。
func enableSpecSyncPlugin(t *testing.T, ctx context.Context, e *batchTestEnv) *specSyncFakePlugin {
	t.Helper()
	p := &specSyncFakePlugin{name: e.plug, f: e.fake}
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
	return p
}

// tierFlat 某商品某周期某规格从 start 起那一档的固定费和来源标记。
func tierFlat(ctx context.Context, pid int64, cycle, code, start string) (string, string) {
	var flat, src string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT pt.flat_fee::text, COALESCE(pi.metadata->>'source','')
		FROM pricing_tiers pt JOIN pricing_items pi ON pi.id = pt.pricing_item_id
		JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pp.product_id = $1 AND pp.deleted_at IS NULL AND pp.billing_cycle = $2 AND pi.spec_code = $3 AND pt.tier_start = $4::numeric`,
		pid, cycle, code, start).Scan(&flat, &src)
	return flat, src
}

func TestBatchUpdateKeepsCustomPrices(t *testing.T) {
	e, ctx := setupBatchTest(t)
	fake := enableSpecSyncPlugin(t, ctx, e)
	pool := globals.DB.Pool

	// 情形一：本来就是自定价的转售商品（setupBatchTest 里的 u5「老商品」，开通参数指着上游 u5）
	pid := e.products[0]
	if _, err := pool.Exec(ctx, `INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status, created_at, updated_at)
		VALUES ($1, '月付', 'prepaid', 'monthly', '50.00', $2, 1, 1, NOW(), NOW())`, pid, currency.Base()); err != nil {
		t.Fatal(err)
	}
	// 运营点「从上游同步规格」：按上游价写成本价档位（2 核月付差价 18）
	if _, err := SyncUpstreamSpecs(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if flat, _ := tierFlat(ctx, pid, "monthly", "cpu", "2"); flat == "" {
		t.Fatal("同步规格没写出 cpu 档位价")
	}
	// 运营在计价页把 2 核档改成 25（加 7 元利润）
	var itemID int64
	if err := pool.QueryRow(ctx, `SELECT pi.id FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		WHERE pp.product_id = $1 AND pp.billing_cycle = 'monthly' AND pi.spec_code = 'cpu'`, pid).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	two := "2"
	if !repo.NewPricingRepo().BatchSavePricingTier(ctx, itemID, []*entity.PricingTier{
		{PricingItemId: itemID, TierStart: "1", TierEnd: &two, UnitPrice: "0", FlatFee: "0"},
		{PricingItemId: itemID, TierStart: "2", UnitPrice: "0", FlatFee: "25.00"},
	}) {
		t.Fatal("BatchSavePricingTier")
	}
	flat, _ := tierFlat(ctx, pid, "monthly", "cpu", "2")

	u, res := batchUpdateOne(t, ctx, e, "u5")
	if !strings.Contains(u.Note, "不动") {
		t.Errorf("自定价商品的预览说明应写价格不动：%q", u.Note)
	}
	if res == nil || res.Action != "updated" {
		t.Fatalf("情形一 批量更新应成功：%+v", res)
	}
	if flat2, _ := tierFlat(ctx, pid, "monthly", "cpu", "2"); flat2 != flat {
		t.Errorf("情形一：预览写「价格不动」，批量更新后运营改的 2 核档 %s 变成了 %s", flat, flat2)
	}

	// 情形二：跟随上游（比例加价 50%）导入后「转为自定价」，再批量更新
	pid2 := batchImportOne(t, ctx, e, "u1", map[string]any{"type": "percent", "value": "50", "rounding": "cent", "basis": "cost"}, 2)
	f0, _ := tierFlat(ctx, pid2, "monthly", "cpu", "2")
	if err := SwitchFollowOff(ctx, pid2); err != nil {
		t.Fatal(err)
	}
	if _, res2 := batchUpdateOne(t, ctx, e, "u1"); res2 == nil || res2.Action != "updated" {
		t.Fatalf("情形二 批量更新应成功：%+v", res2)
	}
	if f1, _ := tierFlat(ctx, pid2, "monthly", "cpu", "2"); f1 != f0 {
		t.Errorf("情形二：转自定价时说「价格保留」，批量更新写「价格不动」，2 核档从 %s 变成 %s（加价丢了）", f0, f1)
	}

	// 情形三：上游新增 4 核一档。原有的档位价不动，4 核按上游成本价补上，结果里点名
	fake.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}}
	catalogCache.Range(func(k, _ any) bool { catalogCache.Delete(k); return true })
	_, res3 := batchUpdateOne(t, ctx, e, "u1")
	if res3 == nil || res3.Action != "updated" || len(res3.Updates) != 1 {
		t.Fatalf("情形三 批量更新应成功：%+v", res3)
	}
	u3 := res3.Updates[0]
	if len(u3.CostPriced) != 2 || !mentions(u3.Warnings, "4核", "成本价") {
		t.Errorf("情形三：月付、年付各补了一档 4 核，结果里应点名：%+v %q", u3.CostPriced, u3.Warnings)
	}
	if f1, _ := tierFlat(ctx, pid2, "monthly", "cpu", "2"); f1 != f0 {
		t.Errorf("情形三：2 核档从 %s 变成 %s", f0, f1)
	}
	if f4, _ := tierFlat(ctx, pid2, "monthly", "cpu", "4"); f4 != "60.00" {
		t.Errorf("情形三：4 核应按成本价 60 补上，得到 %q", f4)
	}
}
