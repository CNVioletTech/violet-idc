package provisioner

// 老财务（魔方财务 3.x）的上游商品全貌，供「跟随上游」定价。
//
// 老财务比 v10 省事：`GET cart/set_config?pid=&billingcycle=` 一次就把该周期下
// 每个配置项子项的价（pricing）都给了，`product.cycle[]` 里是各周期的商品基础价。
// 周期数 = 调用次数，没有 v10 那种逐档算价的事。
//
// 价格语义（上游标价 = product_price + Σ各配置项的价）：
//   - product_price 是**不含任何配置项**的商品基础价；
//   - 下拉类子项的 pricing 是选它要加的钱（多半默认档 0，但不保证）；
//   - 数量型子项的 pricing 是**每单位**的价，一段直接 数量×单价，多段分段累加（见 finUnitTiers）。
//
// 落到插件契约（plugin.UpstreamCycle.Price 是默认配置的整机价，档位价是相对默认的差价）：
// 周期价 = product_price + 必填数量项默认量（qty_minimum）的价 + 各下拉项默认档（第一项）的价；
// 下拉档位价减掉默认档的价，必填数量项的阶梯整体减掉默认量的价（同 zjmf 的 shiftTiers），
// 可选数量项（最小 0，数据盘这类 0=不加）不在默认配置里，保持绝对价。
// 例：基础 10 + IP 每个 10（最少 1 个）→ 整机 20，IP 阶梯 [1,257) 单价 10、固定 −10。
// 减掉的默认部分按周期记在 UpstreamPrice.Refs：自定价商品的基础价是运营照 product_price 定的，
// 「同步上游规格」要把它加回去、按绝对价写档位（否则默认 IP 那 10 元就没人收了）。
//
// 进货价按上游标价（list price）算：我们这个下游账号在上游的客户等级折扣不在 set_config 里，
// 真实成交价要走 cart/get_total，暂不接。

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"Printf/backend_template/pkg/htmlsan"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/shopspring/decimal"
)

// GetUpstreamProduct 实现 plugin.ProductCatalogSource。
func (p *mofangFinancePlugin) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	pid := financePID(params)
	if pid == "" {
		return nil, fmt.Errorf("mofang_finance: 未选择上游商品")
	}
	r, err := c.Call(ctx, http.MethodGet, "cart/set_config", map[string]any{"pid": pid})
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 读取上游商品失败")
	}
	out := &plugin.UpstreamProduct{
		ID:          pid,
		Name:        r.Str("product", "name"),
		Description: htmlsan.NormalizeUpstreamHTML(r.Str("product", "description"), c.BaseURL), // 同 zjmf：可能是转义过的整页 HTML
		Currency:    "CNY",
	}
	// 上游币种：set_config 的 currency[] 里 id == dafault_currencyid 的那条（拼写是上游的）
	if want := anyToStr(r.Get("dafault_currencyid")); want != "" {
		for _, cAny := range r.List("currency") {
			cm, _ := cAny.(map[string]any)
			if anyToStr(cm["id"]) == want {
				if cc := strings.ToUpper(strings.TrimSpace(anyToStr(cm["code"]))); cc != "" {
					out.Currency = cc
				}
			}
		}
	}
	for _, cyAny := range r.List("product", "cycle") {
		cy, _ := cyAny.(map[string]any)
		key := strings.ToLower(strings.TrimSpace(anyToStr(cy["billingcycle"])))
		if key == "" || key == "ontrial" || key == "onetime" {
			continue // 试用/一次性不是周期，本地也没有对应物
		}
		uc := plugin.UpstreamCycle{
			ID:    key,
			Name:  firstNonEmptyStr(anyToStr(cy["billingcycle_zh"]), key),
			Price: finMoney(cy["product_price"]),
		}
		switch key {
		case "monthly":
			uc.Months, uc.Seconds = 1, 30*86400
		case "quarterly":
			uc.Months, uc.Seconds = 3, 90*86400
		case "semiannually":
			uc.Months, uc.Seconds = 6, 180*86400
		case "annually":
			uc.Months, uc.Seconds = 12, 365*86400
		case "biennially":
			uc.Months, uc.Seconds = 24, 730*86400
		case "triennially":
			uc.Months, uc.Seconds = 36, 1095*86400
		case "hourly":
			uc.Seconds = 3600
		}
		out.Cycles = append(out.Cycles, uc)
	}
	if len(out.Cycles) == 0 {
		return nil, fmt.Errorf("mofang_finance: 上游商品没有可用的计费周期")
	}

	// 规格就从这一次的结果里解析，不再为 ListProductSpecs 多打一次上游
	specs, warns := financeSpecs(parseFinanceOptions(r.List("option")))
	if len(specs) == 0 {
		return nil, fmt.Errorf("mofang_finance: 上游商品没有可选配置项")
	}
	out.Specs = specs
	out.Warnings = append(out.Warnings, warns...)

	type priceKey struct{ code, value string }
	prices := map[priceKey]*plugin.UpstreamPrice{}
	entry := func(code, value string) *plugin.UpstreamPrice {
		k := priceKey{code, value}
		up := prices[k]
		if up == nil {
			up = &plugin.UpstreamPrice{SpecCode: code, Value: value, Prices: map[string]string{}}
			prices[k] = up
		}
		return up
	}
	for i, cy := range out.Cycles {
		rc, err := c.Call(ctx, http.MethodGet, "cart/set_config", map[string]any{"pid": pid, "billingcycle": cy.ID})
		if err != nil {
			out.PriceErrors = append(out.PriceErrors, fmt.Sprintf("周期「%s」读取档位价失败：%v", cy.Name, err))
			continue
		}
		if !rc.OK() {
			out.PriceErrors = append(out.PriceErrors, fmt.Sprintf("周期「%s」读取档位价失败：%s", cy.Name, rc.Msg))
			continue
		}
		byID := map[string]finOption{}
		for _, o := range parseFinanceOptions(rc.List("option")) {
			byID[o.ID] = o
		}
		base := money.Parse(cy.Price)
		var parts []string // 默认配置给运营看：「IP数量 1个·4核」
		for _, sp := range specs {
			o, ok := byID[sp.Code]
			if !ok {
				out.Warnings = append(out.Warnings, fmt.Sprintf("周期「%s」上游没给「%s」的价，这一项在该周期不加价", cy.Name, sp.Name))
				continue
			}
			if sp.Type == "number" {
				tiers := finUnitTiers(o.Subs)
				if sp.Min > 0 {
					parts = append(parts, sp.Name+" "+fmtNum(sp.Min)+sp.Unit)
				}
				if len(tiers) == 0 {
					continue
				}
				up := entry(sp.Code, "")
				if sp.Min > 0 {
					// 必填：默认量的价并进整机价，阶梯改成相对默认量的差价
					ref := finTierValue(tiers, sp.Min)
					base = base.Add(ref)
					tiers = finShiftTiers(tiers, ref)
					finSetRef(up, cy.ID, ref)
				}
				if up.Tiers == nil {
					up.Tiers = map[string][]plugin.UpstreamTier{}
				}
				up.Tiers[cy.ID] = tiers
				continue
			}
			abs := finSelectPrices(sp, o)
			ref := abs[sp.Default]
			if !ref.IsZero() {
				base = base.Add(ref)
				parts = append(parts, sp.Name+" "+sp.Options[0].Label)
			}
			for _, opt := range sp.Options {
				if v, ok := abs[opt.Value]; ok {
					up := entry(sp.Code, opt.Value)
					up.Prices[cy.ID] = money.Format(v.Sub(ref))
					finSetRef(up, cy.ID, ref)
				}
			}
		}
		out.Cycles[i].Price = money.Format(base)
		out.Cycles[i].DefaultConfig = strings.Join(parts, "·")
	}
	for _, up := range prices {
		out.Prices = append(out.Prices, *up)
	}
	sortUpstreamPrices(out.Prices)
	out.Warnings = uniqueWarnings(out.Warnings)
	return out, nil
}

// finSelectPrices 下拉类规格每个取值在该周期下的绝对价（取值 → 价）。
func finSelectPrices(sp plugin.ProductSpec, o finOption) map[string]decimal.Decimal {
	out := map[string]decimal.Decimal{}
	if o.Type == finTypeYesNo {
		out["0"] = decimal.Zero
		if len(o.Subs) > 0 {
			out["1"] = money.Parse(o.Subs[0].Pricing)
		}
		return out
	}
	for _, s := range o.Subs {
		if v := s.value(o.Type); v != "" {
			if _, dup := out[v]; !dup {
				out[v] = money.Parse(s.Pricing)
			}
		}
	}
	return out
}

// finUnitTiers 数量型配置项在某个周期下的绝对价，换成本地阶梯（数量落在 [Start, End) 时
// 价 = Unit × 数量 + Flat）。
//
// 只有一段：数量 × 单价，即 [lo, hi+1) unit=p flat=0。
// 多段：照 V10 通用模块的阶梯算法（IdcsmartCommonLogic::quantityStagePrice）分段累加——
// 落在第 k 段时价 = 前面各段整段的价 + 本段 (数量 − 段起 + 1) × 本段单价，数量 0 不计。
// 换成 unit×数量+flat：unit = p_k，flat = Σ_{j<k} n_j·p_j − (max(lo_k,1) − 1)·p_k，
// n_j = hi_j − max(lo_j,1) + 1 是第 j 段计价的个数（与 plugin.UpstreamTier 注释里的公式一致，
// 只是段起为 0 时 0 不计价）。
// 段与段之间有空档（上游 50 一段、60–500 一段）时空档并进前一段，免得那几个数落空按 0 元算；
// 最后一段止于 hi+1，超出上游范围的数量本来就下不了单。
func finUnitTiers(subs []finSub) []plugin.UpstreamTier {
	segs := finSegments(subs)
	if len(segs) == 0 {
		return nil
	}
	if len(segs) == 1 {
		s := segs[0]
		return []plugin.UpstreamTier{{Start: fmtNum(s.Min), End: fmtNum(s.Max + 1),
			Unit: money.Format4(money.Parse(s.Pricing)), Flat: "0.00"}}
	}
	out := make([]plugin.UpstreamTier, 0, len(segs))
	acc := decimal.Zero // 前面各段整段的价
	for k, s := range segs {
		p := money.Parse(s.Pricing)
		lo := math.Max(s.Min, 1)
		end := fmtNum(s.Max + 1)
		if k+1 < len(segs) {
			end = fmtNum(segs[k+1].Min)
		}
		flat := acc.Sub(decimal.NewFromFloat(lo - 1).Mul(p))
		out = append(out, plugin.UpstreamTier{Start: fmtNum(s.Min), End: end, Unit: money.Format4(p), Flat: money.Format(flat)})
		if n := s.Max - lo + 1; n > 0 {
			acc = acc.Add(decimal.NewFromFloat(n).Mul(p))
		}
	}
	return out
}

// finTierValue 阶梯在数量 q 处的价，按落库精度（4 位单价、2 位固定费）算：
// 拿它当基准平移，计价引擎对默认量算出的差价才严格是 0。q 落空返回 0。
func finTierValue(tiers []plugin.UpstreamTier, q float64) decimal.Decimal {
	qd := decimal.NewFromFloat(q)
	for _, t := range tiers {
		if qd.LessThan(money.Parse(t.Start)) {
			continue
		}
		if t.End != "" && qd.GreaterThanOrEqual(money.Parse(t.End)) {
			continue
		}
		return money.Parse(t.Unit).Mul(qd).Add(money.Parse(t.Flat))
	}
	return decimal.Zero
}

// finSetRef 记下这一项在该周期并进整机价的默认部分（plugin.UpstreamPrice.Refs），0 不记。
func finSetRef(up *plugin.UpstreamPrice, cycleID string, ref decimal.Decimal) {
	if ref.IsZero() {
		return
	}
	if up.Refs == nil {
		up.Refs = map[string]string{}
	}
	up.Refs[cycleID] = money.Format4(ref)
}

// finShiftTiers 每段固定费减去 ref：绝对价阶梯 → 相对默认量的差价阶梯。
func finShiftTiers(tiers []plugin.UpstreamTier, ref decimal.Decimal) []plugin.UpstreamTier {
	out := make([]plugin.UpstreamTier, len(tiers))
	for i, t := range tiers {
		t.Flat = money.Format(money.Parse(t.Flat).Sub(ref))
		out[i] = t
	}
	return out
}

// uniqueWarnings 去重保序（每个周期各报一次同一句）。
func uniqueWarnings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

var _ plugin.ProductCatalogSource = (*mofangFinancePlugin)(nil)
