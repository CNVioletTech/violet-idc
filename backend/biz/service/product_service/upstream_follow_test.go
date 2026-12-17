package product_service

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/shopspring/decimal"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

// fakeCatalog 一个假上游：月付/年付两个周期，CPU 1/2 核、内存 1G、带宽按量、区域无价。
// 按插件契约给：周期价 = 默认配置（1 核 1G 1M）整机价 18+18+0.10 = 36.10，档位价是相对默认档的差价，
// 必填按量的带宽是 [1,∞) 的差价阶梯（默认 1M 已含在整机价里），可选数据盘是绝对价阶梯。
type fakeCatalog struct {
	cpu2Month string // 让测试改上游价（2 核相对 1 核的月付差价）
	// std 上游还给了官网标准价：标准价 = 成本价 × stdRatio（真机上是"成本价 = 标准价打了等级折扣"）
	std bool
}

// stdRatio 假上游的标准价与成本价之比（成本价 = 标准价五折）。取整数倍好让两位小数精确。
var stdRatio = decimal.NewFromInt(2)

func (f *fakeCatalog) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	up := f.costOnly()
	if !f.std {
		return up, nil
	}
	// 标准价那套字段与成本价同口径，逐个乘上去
	up.StdPriceSupported = true
	x := func(v string) string { return money.Format(money.Parse(v).Mul(stdRatio)) }
	for i := range up.Cycles {
		up.Cycles[i].StdPrice = x(up.Cycles[i].Price)
	}
	for i := range up.Prices {
		pr := &up.Prices[i]
		if len(pr.Prices) > 0 {
			pr.StdPrices = map[string]string{}
			for k, v := range pr.Prices {
				pr.StdPrices[k] = x(v)
			}
		}
		if len(pr.Tiers) > 0 {
			pr.StdTiers = map[string][]plugin.UpstreamTier{}
			for k, ts := range pr.Tiers {
				for _, t := range ts {
					pr.StdTiers[k] = append(pr.StdTiers[k], plugin.UpstreamTier{Start: t.Start, End: t.End,
						Unit: money.Format4(money.Parse(t.Unit).Mul(stdRatio)), Flat: x(t.Flat)})
				}
			}
		}
	}
	return up, nil
}

func (f *fakeCatalog) costOnly() *plugin.UpstreamProduct {
	return &plugin.UpstreamProduct{
		ID: "4", Name: "魔方云-示例", Description: "上游描述",
		Cycles: []plugin.UpstreamCycle{
			{ID: "37", Name: "月", Months: 1, Price: "36.10", DefaultConfig: "1核·1GB·1Mbps"},
			{ID: "40", Name: "年", Months: 12, Price: "361.00", DefaultConfig: "1核·1GB·1Mbps"},
			{ID: "99", Name: "两年", Months: 24, Price: "722.00"}, // 本地没有两年付
		},
		Specs: []plugin.ProductSpec{
			{Code: "data_center_id", Name: "区域", Type: "select", Options: []plugin.ProductSpecOption{{Label: "上海", Value: "1"}}, Default: "1"},
			{Code: "cpu", Name: "CPU", Unit: "核", Type: "select", Options: []plugin.ProductSpecOption{{Label: "1核", Value: "1"}, {Label: "2核", Value: "2"}}, Default: "1"},
			{Code: "memory", Name: "内存", Unit: "GB", Type: "select", Options: []plugin.ProductSpecOption{{Label: "1GB", Value: "1"}}, Default: "1"},
			{Code: "bw", Name: "带宽", Unit: "Mbps", Type: "number", Min: 1, Max: 100, Default: "1"},
			// 区间型可选数据盘：上游分段累加（10-500GB 每 GB 30，从 10 起算），换算成阶梯 unit=30 flat=-270
			{Code: "data_disk_size", UpstreamKey: "data_disk.0.size", Name: "数据盘", Unit: "GB", Type: "number", Min: 0, Max: 500, Step: 10, Default: "0",
				Segments: []plugin.SpecSegment{{Min: 10, Max: 500, Step: 10}}},
		},
		Prices: []plugin.UpstreamPrice{
			{SpecCode: "cpu", Value: "1", Prices: map[string]string{"37": "0.00", "40": "0.00"}},
			{SpecCode: "cpu", Value: "2", Prices: map[string]string{"37": f.cpu2Month, "40": "180.00"}},
			{SpecCode: "memory", Value: "1", Prices: map[string]string{"37": "0.00", "40": "0.00"}},
			{SpecCode: "bw", Prices: map[string]string{}, Tiers: map[string][]plugin.UpstreamTier{
				"37": {{Start: "1", Unit: "0.1000", Flat: "-0.10"}},
				"40": {{Start: "1", Unit: "1.0000", Flat: "-1.00"}},
			}},
			{SpecCode: "data_disk_size", Prices: map[string]string{}, Tiers: map[string][]plugin.UpstreamTier{
				"37": {{Start: "10", Unit: "30.0000", Flat: "-270.00"}},
				"40": {{Start: "10", Unit: "300.0000", Flat: "-2700.00"}},
			}},
		},
	}
}

func TestBuildFollowPlan(t *testing.T) {
	fc := &fakeCatalog{cpu2Month: "18.00"}
	up, _ := fc.GetUpstreamProduct(context.Background(), nil)
	fp := BuildFollowPlan(up, Markup{Type: "percent", Value: "50", Rounding: "cent"}, nil)
	if len(fp.Cycles) != 2 || fp.Cycles[0].Cycle != 1 || fp.Cycles[1].Cycle != 4 {
		t.Fatalf("cycles = %+v", fp.Cycles)
	}
	// 整机价 36.10 / 361.00 按比例加价；默认配置描述透传
	if fp.Cycles[0].Price != "54.15" || fp.Cycles[1].Price != "541.50" || fp.Cycles[0].UpstreamPrice != "36.10" || fp.Cycles[0].DefaultConfig != "1核·1GB·1Mbps" {
		t.Errorf("整机价加价错：%+v", fp.Cycles)
	}
	if len(fp.Warnings) != 1 {
		t.Errorf("两年付对不上应有一条提醒：%v", fp.Warnings)
	}
	var cpu, bw, dc *FollowSpec
	for i := range fp.Specs {
		switch fp.Specs[i].Code {
		case "cpu":
			cpu = &fp.Specs[i]
		case "bw":
			bw = &fp.Specs[i]
		case "data_center_id":
			dc = &fp.Specs[i]
		}
	}
	// 差价同比例加价：默认档 0 还是 0，2 核 18 → 27
	if cpu == nil || !cpu.Priced || len(cpu.Options) != 2 || cpu.Options[0].Prices["1"] != "0.00" || cpu.Options[1].Prices["1"] != "27.00" || cpu.Options[1].UpstreamPrices["4"] != "180.00" {
		t.Errorf("cpu 档位价错：%+v", cpu)
	}
	// 带宽差价阶梯：单价与负的固定费一起等比（1M 时仍是 0）
	if bw == nil || !bw.Tiered || bw.PerUnit || len(bw.Tiers["1"]) != 1 || bw.Tiers["1"][0] != (FollowTier{Start: "1", Unit: "0.1500", Flat: "-0.15"}) {
		t.Errorf("带宽阶梯错：%+v", bw)
	}
	if dc == nil || dc.Priced {
		t.Errorf("区域不该有价：%+v", dc)
	}
	// 阶梯：单价与固定费一起按比例加价（负的固定费也等比，总价才等比）
	var dd *FollowSpec
	for i := range fp.Specs {
		if fp.Specs[i].Code == "data_disk_size" {
			dd = &fp.Specs[i]
		}
	}
	if dd == nil || !dd.Priced || !dd.Tiered || dd.PerUnit || len(dd.Tiers["1"]) != 1 || len(dd.Tiers["4"]) != 1 {
		t.Fatalf("数据盘应是阶梯定价：%+v", dd)
	}
	if tr := dd.Tiers["1"][0]; tr.Start != "10" || tr.End != "" || tr.Unit != "45.0000" || tr.Flat != "-405.00" {
		t.Errorf("数据盘月付阶梯加价 50%% 后应为 unit 45 flat -405：%+v", tr)
	}
	if ut := dd.UpstreamTiers["4"][0]; ut.Unit != "300.0000" || ut.Flat != "-2700.00" {
		t.Errorf("数据盘年付上游阶梯：%+v", ut)
	}
	// 上游按人民币标价、本站本位币美元：先折算再加价（1 CNY = 0.14 USD）
	conv := func(s string) string { return currency.ConvertAt(s, "0.14") }
	fp = BuildFollowPlan(up, Markup{Type: "percent", Value: "0", Rounding: "cent"}, conv)
	if fp.Cycles[0].Price != "5.05" || fp.Cycles[0].UpstreamPrice != "36.10" || fp.Specs[1].Options[1].Prices["1"] != "2.52" {
		t.Errorf("折算：%+v / %+v", fp.Cycles[0], fp.Specs[1].Options[1])
	}
	// 固定加价只加整机价，差价不动（不然四个部件各加一次）
	fp = BuildFollowPlan(up, Markup{Type: "fixed", Value: "5", Rounding: "cent"}, nil)
	if fp.Cycles[0].Price != "41.10" || fp.Specs[1].Options[1].Prices["1"] != "18.00" || fp.Specs[3].Tiers["1"][0].Flat != "-0.10" {
		t.Errorf("固定加价：%+v / %+v / %+v", fp.Cycles[0], fp.Specs[1].Options[1], fp.Specs[3])
	}
}

func TestImportAndResyncUpstreamProduct(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)

	fc := &fakeCatalog{cpu2Month: "18.00"}
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return fc, nil
	}
	defer func() { resolveCatalog = old }()

	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "跟随上游测试", CategoryID: tc.childID, ResourceTypeID: tc.crtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_product_id": "4"},
		Markup:          map[string]any{"type": "percent", "value": "50"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	pid := res.ID
	defer func() {
		pool := globals.DB.Pool
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
	}()
	if res.Cycles != 2 || res.Specs != 5 {
		t.Errorf("导入结果：%+v", res)
	}

	// 商品状态：跟随上游、规则、快照都在
	prod := s.productRepo.FindByID(ctx, pid)
	st, ok := loadFollowState(prod)
	if !ok || st.Mode != "follow" || st.Markup.Value != "50" || st.Snapshot == nil || len(st.Snapshot.Prices) != 5 {
		t.Fatalf("follow state = %+v (ok=%v)", st, ok)
	}
	if string(prod.Description) != "上游描述" {
		t.Errorf("没填描述时应用上游的：%q", string(prod.Description))
	}
	// spec_map 也写回了（下单翻译要用）
	if m, _ := any(prod.ProvisionParams).(map[string]any); m["spec_map"] == nil || m["upstream_product_id"] != "4" {
		t.Errorf("provision_params = %v", m)
	}

	// 方案基础价 = 加价后的整机价 36.10 × 1.5 = 54.15
	var basePrice string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly' AND status = 1`, pid).Scan(&basePrice)
	if basePrice != "54.15" {
		t.Errorf("月付方案基础价应为整机价加价后的 54.15：%q", basePrice)
	}
	// 真算一次价。默认配置（1 核 1G 1M）：差价全为 0，成交价就是基础价 54.15
	ps := pricing_service.Get()
	cycle := int32(1)
	qty := int32(1)
	specsDef, _ := structpb.NewStruct(map[string]any{"cpu": "1", "memory": "1", "bw": "1", "data_center_id": "1"})
	calc, rc := ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specsDef, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if rc != code.PricingSuccess || calc.FinalPrice != "54.15" {
		t.Errorf("默认配置月付算价 = %s (code %d), want 54.15 (%+v)", calc.FinalPrice, rc, calc.Details)
	}
	// 高配：月付 2 核 1G 10M → 基础 54.15 + cpu 27 + 内存 0 + 带宽 10×0.15−0.15=1.35 = 82.50
	// = 上游绝对价 (36.10+18+0.90=55.00) × 1.5
	specs, _ := structpb.NewStruct(map[string]any{"cpu": "2", "memory": "1", "bw": "10", "data_center_id": "1"})
	calc, rc = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if rc != code.PricingSuccess {
		t.Fatalf("calc code=%d", rc)
	}
	if calc.FinalPrice != "82.50" {
		t.Errorf("月付算价 = %s, want 82.50 (%+v)", calc.FinalPrice, calc.Details)
	}
	// 阶梯落库后经真计价引擎：加 20G 数据盘 → 阶梯 [10,∞) 45×20-405 = 495（= 魔方 (20-10+1)×30=330 的 1.5 倍）→ 577.50
	specsDD, _ := structpb.NewStruct(map[string]any{"cpu": "2", "memory": "1", "bw": "10", "data_center_id": "1", "data_disk_size": "20"})
	calc, rc = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specsDD, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if rc != code.PricingSuccess || calc.FinalPrice != "577.50" {
		t.Errorf("加 20G 数据盘月付算价 = %s (code %d), want 577.50 (%+v)", calc.FinalPrice, rc, calc.Details)
	}
	// 不加数据盘（0）：落不进阶梯，0 元
	specsDD0, _ := structpb.NewStruct(map[string]any{"cpu": "2", "memory": "1", "bw": "10", "data_center_id": "1", "data_disk_size": "0"})
	calc, _ = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specsDD0, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if calc.FinalPrice != "82.50" {
		t.Errorf("不加数据盘应仍是 82.50：%s (%+v)", calc.FinalPrice, calc.Details)
	}
	var tierRows int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM pricing_tiers pt JOIN pricing_items pi ON pi.id = pt.pricing_item_id
		JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'data_disk_size' AND pi.price_type = 'tiered' AND pt.unit_price = 45 AND pt.flat_fee = -405`, pid).Scan(&tierRows)
	if tierRows != 1 {
		t.Errorf("月付方案应有一条 unit 45 / flat -405 的数据盘阶梯，得到 %d", tierRows)
	}
	cycle = 4
	calc, _ = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	// 年付：541.50 + 270 + 0 + (10×1.5−1.5=13.5) = 825.00 = (361+180+9) × 1.5
	if calc.FinalPrice != "825.00" {
		t.Errorf("年付算价 = %s, want 825.00", calc.FinalPrice)
	}

	// 上游把 2 核月付差价从 18 涨到 22：只看差异不写
	fc.cpu2Month = "22.00"
	rs, err := ResyncUpstreamProduct(ctx, pid, false)
	if err != nil {
		t.Fatalf("resync preview: %v", err)
	}
	if rs.Applied || len(rs.Changes) != 1 || rs.Changes[0].Kind != "option" || rs.Changes[0].Old != "27.00" || rs.Changes[0].New != "33.00" {
		t.Fatalf("差异应只有 2 核月付一条：%+v", rs.Changes)
	}
	cycle = 1
	calc, _ = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if calc.FinalPrice != "82.50" {
		t.Errorf("没确认前售价不该变：%s", calc.FinalPrice)
	}
	// 确认写入
	rs, err = ResyncUpstreamProduct(ctx, pid, true)
	if err != nil || !rs.Applied {
		t.Fatalf("resync apply: %v %+v", err, rs)
	}
	calc, _ = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	if calc.FinalPrice != "88.50" {
		t.Errorf("确认后月付应为 88.50：%s", calc.FinalPrice)
	}
	// 方案 id 没换（历史订单指着它）
	var plans int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL AND status = 1`, pid).Scan(&plans)
	if plans != 2 {
		t.Errorf("应仍是 2 个方案，得到 %d", plans)
	}

	// 改加价规则：不打上游，用快照重算
	rs, err = SetFollowMarkup(ctx, pid, map[string]any{"type": "fixed", "value": "3"})
	if err != nil {
		t.Fatalf("set markup: %v", err)
	}
	calc, _ = ps.CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: pid, Specs: specs, BillingType: 1, BillingCycle: &cycle, Quantity: &qty})
	// 固定 +3 只加整机价：基础 39.10 + cpu 差价 22 + 内存 0 + 带宽 10×0.10−0.10=0.90 = 62.00
	if calc.FinalPrice != "62.00" {
		t.Errorf("固定加价后月付应为 62.00：%s", calc.FinalPrice)
	}

	// 转自定价：以后重同步拒绝
	if err := SwitchFollowOff(ctx, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err == nil {
		t.Error("转自定价后不该还能重同步")
	}
	_ = app.NewContext
}

// 按小时周期跳过（本地小时计费只收基础价，档位价永远收不到）；
// 折算保留 4 位小数（按量单价 0.0042/Mbps/h 之前会被截成 0）。
func TestBuildFollowPlan_HourlySkippedAndPrecision(t *testing.T) {
	up := &plugin.UpstreamProduct{
		ID: "9", Name: "x", Currency: "CNY",
		Cycles: []plugin.UpstreamCycle{
			{ID: "1", Name: "月", Months: 1, Price: "0.00"},
			{ID: "2", Name: "小时", Months: 0, Seconds: 3600, Price: "0.00"},
		},
		Specs:  []plugin.ProductSpec{{Code: "bw", Name: "带宽", Unit: "Mbps", Type: "number", Min: 1, Max: 100, Default: "1"}},
		Prices: []plugin.UpstreamPrice{{SpecCode: "bw", PerUnit: true, Prices: map[string]string{"1": "0.3333", "2": "0.0042"}}},
	}
	fp := BuildFollowPlan(up, Markup{Type: "percent", Value: "0", Rounding: "cent"}, nil)
	if len(fp.Cycles) != 1 || fp.Cycles[0].Cycle != 1 {
		t.Fatalf("小时周期应被跳过：%+v", fp.Cycles)
	}
	if len(fp.Warnings) != 1 {
		t.Errorf("应有一条「按小时已跳过」提醒：%v", fp.Warnings)
	}
	if got := fp.Specs[0].UnitPrices["1"]; got != "0.3333" {
		t.Errorf("按量单价应保留 4 位：got %s", got)
	}
}

// 上游各周期各报一遍同一句告警：预览里只剩一条；整机价与默认配置描述透传。
func TestBuildFollowPlan_DedupeWarningsAndDefaultConfig(t *testing.T) {
	up := &plugin.UpstreamProduct{
		ID: "9", Currency: "CNY",
		Cycles:   []plugin.UpstreamCycle{{ID: "1", Name: "月", Months: 1, Price: "486.00", DefaultConfig: "2核·4GB·40GB·5Mbps"}},
		Warnings: []string{"「带宽（独享带宽 线路）」需手填", "「带宽（独享带宽 线路）」需手填", "「带宽（峰值带宽 线路）」需手填"},
	}
	fp := BuildFollowPlan(up, Markup{Type: "fixed", Value: "0", Rounding: "cent"}, nil)
	if len(fp.Warnings) != 2 {
		t.Errorf("告警应去重成 2 条：%v", fp.Warnings)
	}
	if len(fp.Cycles) != 1 || fp.Cycles[0].UpstreamPrice != "486.00" || fp.Cycles[0].DefaultConfig != "2核·4GB·40GB·5Mbps" || fp.Cycles[0].Price != "486.00" {
		t.Errorf("整机价 486、默认配置透传：%+v", fp.Cycles)
	}
}

func TestUpstreamPriceIncomplete(t *testing.T) {
	if err := upstreamPriceIncomplete(&plugin.UpstreamProduct{Warnings: []string{"付费镜像需手填"}}); err != nil {
		t.Fatalf("只有 warnings 不该拦：%v", err)
	}
	err := upstreamPriceIncomplete(&plugin.UpstreamProduct{PriceErrors: []string{"周期「月」第 2 档算价失败：timeout"}})
	if err == nil || !strings.Contains(err.Error(), "稍后") && !strings.Contains(err.Error(), "再试") {
		t.Fatalf("应拦下并提示重试：%v", err)
	}
}

// 按上游官网标准价定价：售价以标准价为基准（负数 = 折扣），毛利仍按进货价算。
func TestBuildFollowPlan_StandardBasis(t *testing.T) {
	fc := &fakeCatalog{cpu2Month: "18.00", std: true}
	up, _ := fc.GetUpstreamProduct(context.Background(), nil)
	// 标准价 = 成本价 ×2：月付整机 36.10 → 72.20
	if up.Cycles[0].StdPrice != "72.20" || !up.StdPriceSupported {
		t.Fatalf("假上游的标准价不对：%+v", up.Cycles[0])
	}
	mk := Markup{Type: "percent", Value: "-10", Rounding: "cent", Basis: BasisStandard}
	if err := mk.Validate(); err != nil {
		t.Fatalf("标准价基准下负数应合法：%v", err)
	}
	fp := BuildFollowPlan(up, mk, nil)
	// 售价 = 标准价九折 72.20×0.9 = 64.98；毛利 = 售价 − 进货价 36.10 = 28.88
	c := fp.Cycles[0]
	if c.Price != "64.98" || c.UpstreamStdPrice != "72.20" || c.UpstreamPrice != "36.10" || c.Margin != "28.88" {
		t.Errorf("月付：%+v", c)
	}
	if !fp.StdPriceSupported {
		t.Error("方案应标着上游支持标准价")
	}
	var cpu, bw *FollowSpec
	for i := range fp.Specs {
		switch fp.Specs[i].Code {
		case "cpu":
			cpu = &fp.Specs[i]
		case "bw":
			bw = &fp.Specs[i]
		}
	}
	// 档位差价也按标准价口径：2 核标准差价 36.00 → 九折 32.40；上游两份价都回给前端
	if cpu == nil || cpu.Options[1].Prices["1"] != "32.40" ||
		cpu.Options[1].UpstreamPrices["1"] != "18.00" || cpu.Options[1].UpstreamStdPrices["1"] != "36.00" {
		t.Errorf("cpu 档位：%+v", cpu.Options[1])
	}
	// 阶梯同理：标准价 unit 0.2000 flat −0.20 → 九折
	if bw == nil || bw.Tiers["1"][0] != (FollowTier{Start: "1", Unit: "0.1800", Flat: "-0.18"}) ||
		bw.UpstreamStdTiers["1"][0] != (FollowTier{Start: "1", Unit: "0.2000", Flat: "-0.20"}) {
		t.Errorf("带宽阶梯：%+v", bw)
	}
	// 上游按人民币标价、本站本位币美元：标准价先折算再打折 72.20×0.14×0.9 = 9.10
	conv := func(s string) string { return currency.ConvertAt(s, "0.14") }
	fp = BuildFollowPlan(up, mk, conv)
	if fp.Cycles[0].Price != "9.10" {
		t.Errorf("折算后的标准价定价：%+v", fp.Cycles[0])
	}
	// 固定折扣：标准价 72.20 − 5 = 67.20，差价不动（与固定加价同一条规矩）
	fp = BuildFollowPlan(up, Markup{Type: "fixed", Value: "-5", Rounding: "cent", Basis: BasisStandard}, nil)
	if fp.Cycles[0].Price != "67.20" || fp.Specs[1].Options[1].Prices["1"] != "36.00" {
		t.Errorf("固定折扣：%+v / %+v", fp.Cycles[0], fp.Specs[1].Options[1])
	}
	// 折扣打到售价为负：取 0 并告警，不能卖负价
	fp = BuildFollowPlan(up, Markup{Type: "fixed", Value: "-99999", Rounding: "cent", Basis: BasisStandard}, nil)
	if fp.Cycles[0].Price != "0.00" || len(fp.Warnings) == 0 {
		t.Errorf("负售价应取 0 并告警：%+v %v", fp.Cycles[0], fp.Warnings)
	}
	// 成本价基准：毛利就是加价本身，标准价列照样回给前端看
	fp = BuildFollowPlan(up, Markup{Type: "fixed", Value: "10", Rounding: "cent"}, nil)
	if fp.Cycles[0].Price != "46.10" || fp.Cycles[0].Margin != "10.00" || fp.Cycles[0].UpstreamStdPrice != "72.20" {
		t.Errorf("成本价基准：%+v", fp.Cycles[0])
	}
}

// 渠道给不出标准价时，「按标准价定价」要报错拦下，不能悄悄按进货价打折。
func TestCheckMarkupBasis(t *testing.T) {
	std := Markup{Type: "percent", Value: "-10", Rounding: "cent", Basis: BasisStandard}
	noStd, _ := (&fakeCatalog{cpu2Month: "18.00"}).GetUpstreamProduct(context.Background(), nil)
	withStd, _ := (&fakeCatalog{cpu2Month: "18.00", std: true}).GetUpstreamProduct(context.Background(), nil)
	if err := checkMarkupBasis(std, noStd); err == nil {
		t.Error("渠道没有标准价却按标准价定价，应报错")
	} else if !strings.Contains(err.Error(), "标准价") {
		t.Errorf("报错要说清原因：%v", err)
	}
	if err := checkMarkupBasis(std, withStd); err != nil {
		t.Errorf("有标准价不该拦：%v", err)
	}
	// 成本价基准（含老数据里的空基准）永远放行
	if err := checkMarkupBasis(Markup{Type: "fixed", Value: "1", Rounding: "cent"}, noStd); err != nil {
		t.Errorf("成本价基准不该拦：%v", err)
	}
	// 标记支持但一个周期都没拿到标准价：同样拦下
	broken := *withStd
	broken.Cycles = append([]plugin.UpstreamCycle{}, withStd.Cycles...)
	for i := range broken.Cycles {
		broken.Cycles[i].StdPrice = ""
	}
	if err := checkMarkupBasis(std, &broken); err == nil {
		t.Error("标准价全空也该拦下")
	}
}

// 真库跑一遍「按上游标准价定价」：方案基础价按标准价打折算，extra 里记下标准价与基准；
// 渠道给不出标准价时导入要失败，而不是按进货价打折建出一批亏本商品。
func TestImportUpstreamProduct_StandardBasis(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)

	fc := &fakeCatalog{cpu2Month: "18.00", std: true}
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return fc, nil
	}
	defer func() { resolveCatalog = old }()

	markup := map[string]any{"type": "percent", "value": "-10", "basis": BasisStandard}
	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "跟随上游标准价测试", CategoryID: tc.childID, ResourceTypeID: tc.crtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_product_id": "4", "std": "1"},
		Markup:          markup,
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	pid := res.ID
	defer func() {
		pool := globals.DB.Pool
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
	}()
	// 月付基础价 = 标准价 72.20 × 0.9 = 64.98；extra 里同时记着标准价与定价基准
	var basePrice, extra string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT base_price::text, extra::text FROM pricing_plans
		WHERE product_id = $1 AND billing_cycle = 'monthly' AND status = 1`, pid).Scan(&basePrice, &extra); err != nil {
		t.Fatal(err)
	}
	if basePrice != "64.98" {
		t.Errorf("月付基础价应是标准价 72.20 的九折 64.98：%q", basePrice)
	}
	for _, want := range []string{`"upstream_std_price":"72.20"`, `"markup_basis":"standard"`, `"upstream_price":"36.10"`} {
		if !strings.Contains(strings.ReplaceAll(extra, " ", ""), want) {
			t.Errorf("方案 extra 少了 %s：%s", want, extra)
		}
	}
	// 计价项的 metadata 同样带上标准价口径（档位差价与阶梯）
	rows, err := globals.DB.Pool.Query(ctx, `SELECT pi.spec_code, pi.metadata::text FROM pricing_items pi
		JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pp.billing_cycle = 'monthly'`, pid)
	if err != nil {
		t.Fatal(err)
	}
	meta := map[string]string{}
	for rows.Next() {
		var codeVal, m string
		if err := rows.Scan(&codeVal, &m); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		meta[codeVal] = strings.ReplaceAll(m, " ", "")
	}
	rows.Close()
	if m := meta["cpu"]; !strings.Contains(m, `"upstream_std"`) || !strings.Contains(m, `"2":"36.00"`) {
		t.Errorf("cpu 计价项 metadata 少了标准价：%s", m)
	}
	if m := meta["bw"]; !strings.Contains(m, `"upstream_std_tiers"`) || !strings.Contains(m, `"0.2000"`) {
		t.Errorf("带宽计价项 metadata 少了标准价阶梯：%s", m)
	}
	// 快照记着"上游支持标准价"，改加价规则时不用再打上游也知道能不能按标准价定价
	st, _ := loadFollowState(s.productRepo.FindByID(ctx, pid))
	if st.Markup.Basis != BasisStandard || st.Snapshot == nil || !st.Snapshot.StdPriceSupported {
		t.Errorf("follow state = %+v", st)
	}

	// 同一个渠道换成不给标准价：预览与导入都要报错，不许静默按进货价打折
	fcNoStd := &fakeCatalog{cpu2Month: "18.00"}
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return fcNoStd, nil
	}
	if _, err := PreviewUpstreamProduct(ctx, tc.crtID, map[string]any{"upstream_product_id": "4", "nostd": "1"}, markup); err == nil ||
		!strings.Contains(err.Error(), "标准价") {
		t.Errorf("没有标准价的渠道预览应报错：%v", err)
	}
	if _, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "不该建出来", CategoryID: tc.childID, ResourceTypeID: tc.crtID,
		ProvisionParams: map[string]string{"upstream_product_id": "4", "nostd": "1"},
		Markup:          markup,
	}); err == nil || !strings.Contains(err.Error(), "标准价") {
		t.Errorf("没有标准价的渠道导入应报错：%v", err)
	}
}
