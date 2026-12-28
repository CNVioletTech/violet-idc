package product_service

// 「跟随上游」商品：规格、档位、周期、原价一次从上游拉下来，售价 = 原价 + 加价规则。
//
// 价格口径（渠道插件按 plugin.UpstreamCycle / UpstreamPrice 的约定给）：周期价是**默认配置
// 的整机价**，档位价是相对默认档的**差价**。落库时整机价进 pricing_plans.base_price、差价进
// 计价项/阶梯，计价引擎照常 基础价 + Σ计价项 就等于上游按该配置的绝对价。加价规则也按此分工：
// 固定加价只加在整机价上（每单一次），比例加价整机价与差价同比例。
//
// 状态存在 products.extra.upstream_follow（不放 provision_params：那份是渠道插件的
// 开通参数，值全是字符串，编辑对话框会原样回填）：
//
//	{ "mode": "follow", "markup": {type,value,rounding}, "synced_at": "...", "plugin_version": "1.0.3",
//	  "snapshot": {cycles, prices} }   // 上次拉到的上游价，改加价规则时重算用，不用再打上游
//
// 落库形态与手工定价完全一致（每周期一个 pricing_plan、档位是 tiered 计价项+阶梯、
// 按量是 per_unit 计价项），计价引擎不用知道商品是跟随上游的。进货价记在
// pricing_plans.extra.upstream_price 与 pricing_items.metadata.upstream 里。

import (
	"Printf/backend_template/pkg/currency"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/specrule"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
)

const followExtraKey = "upstream_follow"

// FollowState products.extra.upstream_follow 的形态。
type FollowState struct {
	Mode     string `json:"mode"` // follow | custom
	Markup   Markup `json:"markup"`
	SyncedAt string `json:"synced_at,omitempty"`
	// PluginVersion 上次导入 / 同步上游时渠道插件的版本。插件改了规格或价格口径时据它找出
	// 还停在旧口径的商品（见 resyncRequiredSince）；升级前同步的商品没有这个字段。
	PluginVersion string          `json:"plugin_version,omitempty"`
	Snapshot      *FollowSnapshot `json:"snapshot,omitempty"`
}

// FollowSnapshot 上次拉到的上游价（不含规格明细，规格在 spec_templates 里）。
type FollowSnapshot struct {
	Name     string                 `json:"name"`
	Currency string                 `json:"currency"`
	Cycles   []plugin.UpstreamCycle `json:"cycles"`
	Prices   []plugin.UpstreamPrice `json:"prices"`
	Specs    []plugin.ProductSpec   `json:"specs"`
	// StdPriceSupported 这份快照里有没有上游标准价（快照里的 Cycles/Prices 带着标准价字段，
	// 但"上游到底支不支持"是商品级的一位，改加价规则时要靠它判断能不能按标准价定价）。
	StdPriceSupported bool `json:"std_price_supported,omitempty"`
}

// FollowCycle 一个本地周期：上游哪个周期、原价多少、卖多少。
type FollowCycle struct {
	Cycle        int32  `json:"cycle"` // 本地周期编码 1 月 2 季 3 半年 4 年 5 小时
	CycleName    string `json:"cycle_name"`
	UpstreamID   string `json:"upstream_id"`
	UpstreamName string `json:"upstream_name"`
	// UpstreamPrice 上游默认配置的整机价（进货价，上游币）；
	// UpstreamStdPrice 同一份配置的上游官网标准价（上游币），渠道给不出时为空；
	// DefaultConfig 是这份默认配置的描述（「1核·1GB·30GB·1Mbps」）
	UpstreamPrice    string `json:"upstream_price"`
	UpstreamStdPrice string `json:"upstream_std_price,omitempty"`
	DefaultConfig    string `json:"default_config,omitempty"`
	Price            string `json:"price"`
	// Margin 毛利 = 售价 − 进货价（都是本位币，两位）。负数就是亏本卖，前端标红。
	Margin string `json:"margin"`
}

// FollowTier 按量规格的一段阶梯（数量落在 [Start, End) 时 Unit×数量+Flat；End 空=无上限）。
type FollowTier struct {
	Start string `json:"start"`
	End   string `json:"end,omitempty"`
	Unit  string `json:"unit"`
	Flat  string `json:"flat"`
}

// FollowOption 一个档位在各周期下的原价与售价（键是本地周期编码的字符串）。
// 价都是相对默认档的差价（默认档 0），见 plugin.UpstreamPrice。
type FollowOption struct {
	Value          string            `json:"value"`
	Label          string            `json:"label"`
	UpstreamPrices map[string]string `json:"upstream_prices"`
	// UpstreamStdPrices 同一批差价的上游标准价口径；渠道给不出标准价时为空
	UpstreamStdPrices map[string]string `json:"upstream_std_prices,omitempty"`
	Prices            map[string]string `json:"prices"`
}

// FollowSpec 一个规格的定价视图。
type FollowSpec struct {
	Code    string         `json:"code"`
	Name    string         `json:"name"`
	Unit    string         `json:"unit"`
	Type    string         `json:"type"`   // select | number
	Priced  bool           `json:"priced"` // 上游给了价（区域/线路/镜像这类没有）
	PerUnit bool           `json:"per_unit"`
	Options []FollowOption `json:"options,omitempty"`
	// 按量规格：每单位原价/售价（键是本地周期编码）
	UpstreamUnitPrices    map[string]string `json:"upstream_unit_prices,omitempty"`
	UpstreamStdUnitPrices map[string]string `json:"upstream_std_unit_prices,omitempty"`
	UnitPrices            map[string]string `json:"unit_prices,omitempty"`
	// 阶梯按量规格（上游分段配价，带宽 1-10M 一个单价、11-100M 另一个）：
	// 每个本地周期一组阶梯，原价与售价的 Unit、Flat 都套了加价规则
	Tiered           bool                    `json:"tiered,omitempty"`
	UpstreamTiers    map[string][]FollowTier `json:"upstream_tiers,omitempty"`
	UpstreamStdTiers map[string][]FollowTier `json:"upstream_std_tiers,omitempty"`
	Tiers            map[string][]FollowTier `json:"tiers,omitempty"`
	// NeedsManualPrice 这一项要运营在计价页手填价格（导入后它在部分或全部周期里没有计价项，
	// 不填就等于白送）。三种来源：渠道说读不出价（plugin.UpstreamProduct.ManualPrice）、
	// 档位不是数值没法按档定价、有些周期上游没给价。上游本来就不标价的规格（区域、线路）不算。
	// ManualPriceReason 原因；ManualPriceCycles 缺价的本地周期编码（空 = 所有周期）。
	NeedsManualPrice  bool    `json:"needs_manual_price,omitempty"`
	ManualPriceReason string  `json:"manual_price_reason,omitempty"`
	ManualPriceCycles []int32 `json:"manual_price_cycles,omitempty"`
}

// FollowPlan 预览/落库用的完整定价视图。
type FollowPlan struct {
	Upstream *plugin.UpstreamProduct `json:"upstream"`
	Markup   Markup                  `json:"markup"`
	// 上游标价币种、本地本位币、折算汇率（1 上游币 = N 本位币）。
	// 视图里 UpstreamPrice/UpstreamPrices 是上游币的原价，Price/Prices 是折成本位币再加价后的售价。
	UpstreamCurrency string `json:"upstream_currency"`
	BaseCurrency     string `json:"base_currency"`
	ConvertRate      string `json:"convert_rate"`
	// StdPriceSupported 上游这次给没给标准价：false 时前端的「上游标准价」列全是空的，
	// 「按上游标准价定价」也不许选。
	StdPriceSupported bool          `json:"std_price_supported"`
	Cycles            []FollowCycle `json:"cycles"`
	Specs             []FollowSpec  `json:"specs"`
	Warnings          []string      `json:"warnings"`

	// 上游组合规则（导入 / 同步时一并落库）；rulesOK=false 表示这次没拿到，库里原有的上游规则不动
	rules   []specrule.Rule
	rulesOK bool
}

var localCycleNames = map[int32]string{1: "月付", 2: "季付", 3: "半年付", 4: "年付", 5: "按小时"}
var localCycleKeys = map[int32]string{1: "monthly", 2: "quarterly", 3: "semi_annually", 4: "annually", 5: "hourly"}

// localCycleOf 上游周期 → 本地周期编码；对不上（两年付、按天）返回 0。
func localCycleOf(cy plugin.UpstreamCycle) int32 {
	switch cy.Months {
	case 1:
		return 1
	case 3:
		return 2
	case 6:
		return 3
	case 12:
		return 4
	}
	if cy.Months == 0 && cy.Seconds == 3600 {
		return 5
	}
	return 0
}

// ---- 上游全貌缓存 ----
//
// 拉一次全貌要对上游逐周期逐档位算价几十上百次（zjmf），向导里"预览 → 调加价 → 再预览 →
// 导入"每一步都重拉一遍，运营等得起上游也未必扛得住。按 (资源类型, 商品参数) 缓存
// 10 分钟：预览与导入共用；「同步上游」是运营明确要看最新价，绕过缓存并刷新它。

type catalogCacheEntry struct {
	up *plugin.UpstreamProduct
	at time.Time
}

var (
	catalogCache    sync.Map // key → catalogCacheEntry
	catalogCacheTTL = 10 * time.Minute
)

func catalogCacheKey(resourceTypeID int64, params map[string]any) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(strconv.FormatInt(resourceTypeID, 10))
	for _, k := range keys {
		b.WriteString("|" + k + "=" + fmt.Sprint(params[k]))
	}
	return b.String()
}

// fetchUpstream 读上游全貌；fresh=false 时 10 分钟内命中缓存不打上游。
// 只缓存报价完整的结果（PriceErrors 为空），残缺的下次还会重试。
func fetchUpstream(ctx context.Context, src plugin.ProductCatalogSource, resourceTypeID int64, params map[string]any, fresh bool) (*plugin.UpstreamProduct, error) {
	key := catalogCacheKey(resourceTypeID, params)
	if !fresh {
		if v, ok := catalogCache.Load(key); ok {
			if e := v.(catalogCacheEntry); time.Since(e.at) < catalogCacheTTL {
				return e.up, nil
			}
		}
	}
	up, err := src.GetUpstreamProduct(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(up.PriceErrors) == 0 {
		catalogCache.Store(key, catalogCacheEntry{up: up, at: time.Now()})
	}
	return up, nil
}

// resolveCatalog 按资源类型找到渠道插件里的「读上游全貌」能力。测试里替换。
var resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
	if resourceTypeID <= 0 {
		return nil, fmt.Errorf("商品未绑定资源类型")
	}
	rt := repo.NewCloudResourceTypeRepo().FindByID(ctx, resourceTypeID)
	if rt == nil || strings.TrimSpace(rt.ProvisionerType) == "" {
		return nil, fmt.Errorf("资源类型没有绑定开通渠道，无法跟随上游")
	}
	endpointID := int64(0)
	if v, ok := params["endpoint_id"]; ok {
		endpointID, _ = strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64)
	}
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, rt.ProvisionerType, endpointID)
	if !enabled {
		return nil, fmt.Errorf("开通渠道 %s 未启用", rt.ProvisionerType)
	}
	src, ok := pp.(plugin.ProductCatalogSource)
	if !ok {
		return nil, fmt.Errorf("渠道 %s 暂不支持跟随上游定价，请用自定价", rt.ProvisionerType)
	}
	return src, nil
}

// upstreamConverter 上游币 → 本位币的换算函数与汇率。上游币就是本位币时是恒等。
// 上游币没录汇率时报错拦下：不折算就把人民币数字当美元卖，价格差七倍。
func upstreamConverter(ctx context.Context, upCurrency string) (func(string) string, string, error) {
	code := currency.Normalize(upCurrency)
	if currency.IsBase(code) {
		return func(s string) string { return money.Format4(money.Parse(s)) }, "1", nil
	}
	r, err := currency.Rate(ctx, globals.DB.Pool, code)
	if err != nil {
		return nil, "", fmt.Errorf("上游按 %s 标价，本站本位币是 %s，但 %s 没有可用汇率：请先在「币种与汇率」启用 %s 并录入汇率（%v）",
			code, currency.Base(), code, code, err)
	}
	rate := r.String()
	// 保留 4 位：按量单价（每 Mbps、每小时）本来就是 4 位，先截成 2 位再算单价会把小数全吃掉
	return func(s string) string { return money.Format4(money.Parse(s).Mul(r)) }, rate, nil
}

// pickBasisPrice 按定价基准挑用哪份价：cost 用进货价，standard 用标准价。
// standard 缺这一条时回 !ok —— 宁可这一项不写进方案，也不能拿进货价去打折。
func pickBasisPrice(cost, std map[string]string, upID string, useStd bool) (string, bool) {
	if useStd {
		p, ok := std[upID]
		return p, ok
	}
	p, ok := cost[upID]
	return p, ok
}

// checkMarkupBasis 「按上游标准价定价」得真有标准价才行。渠道给不出（老版本魔方、
// 老财务面、手工渠道）就直接报错，不静默按进货价打折——那会把"官网价九折"卖成"进货价九折"。
func checkMarkupBasis(mk Markup, up *plugin.UpstreamProduct) error {
	if mk.EffectiveBasis() != BasisStandard {
		return nil
	}
	if up.StdPriceSupported {
		for _, cy := range up.Cycles {
			if strings.TrimSpace(cy.StdPrice) != "" {
				return nil
			}
		}
	}
	return fmt.Errorf("当前渠道不支持按上游标准价定价（这次没从上游拿到官网标准价）：请把定价基准改回成本价；若上游确实支持，先点「同步上游」重新拉一次价")
}

// BuildFollowPlan 把上游全貌按加价规则算成本地定价视图。纯函数，可单测。
// conv 把上游币金额换成本位币（nil = 不换）。
func BuildFollowPlan(up *plugin.UpstreamProduct, mk Markup, conv func(string) string) *FollowPlan {
	if conv == nil {
		conv = func(s string) string { return money.Format4(money.Parse(s)) }
	}
	fp := &FollowPlan{Upstream: up, Markup: mk, UpstreamCurrency: currency.Normalize(up.Currency), BaseCurrency: currency.Base(),
		StdPriceSupported: up.StdPriceSupported}
	fp.Warnings = append(fp.Warnings, up.Warnings...)
	// std 时售价以上游官网标准价为基准算（进货价只用来算毛利）。调用方已用 checkMarkupBasis
	// 拦过"渠道没有标准价却要按标准价定价"，走到这里还缺的是个别周期/档位，逐条跳过并告警。
	std := mk.EffectiveBasis() == BasisStandard
	cycleKey := map[string]string{} // 上游周期 id → 本地周期编码字符串
	for _, cy := range up.Cycles {
		lc := localCycleOf(cy)
		if lc == 0 {
			fp.Warnings = append(fp.Warnings, fmt.Sprintf("上游周期「%s」本地没有对应的计费周期，已跳过", cy.Name))
			continue
		}
		if lc == 5 {
			// 本地按小时计费只按方案基础价扣费，不看档位/按量项；上游小时价都在档位里，
			// 照搬进来就是 8C16G 与 1C1G 同价、平台按进货价倒贴。
			fp.Warnings = append(fp.Warnings, fmt.Sprintf("上游周期「%s」是按小时计费，本地小时计费不支持档位定价，已跳过", cy.Name))
			continue
		}
		if _, dup := cycleKey[cy.ID]; dup {
			continue
		}
		taken := false
		for _, e := range fp.Cycles {
			if e.Cycle == lc {
				taken = true
			}
		}
		if taken {
			fp.Warnings = append(fp.Warnings, fmt.Sprintf("上游有多个周期都折成「%s」，只保留第一个（%s）", localCycleNames[lc], cy.Name))
			continue
		}
		basis := cy.Price
		if std {
			if strings.TrimSpace(cy.StdPrice) == "" {
				fp.Warnings = append(fp.Warnings, fmt.Sprintf("上游周期「%s」没有标准价，无法按上游标准价定价，已跳过", cy.Name))
				continue
			}
			basis = cy.StdPrice
		}
		cycleKey[cy.ID] = strconv.Itoa(int(lc))
		price := mk.Base(conv(basis))
		if money.Parse(price).IsNegative() {
			// 标准价基准下折扣可以打到负数（percent −120）；卖负价等于送钱还倒贴
			fp.Warnings = append(fp.Warnings, fmt.Sprintf("周期「%s」按当前加价规则算出的售价为负，已按 0 处理，请检查加价规则", cy.Name))
			price = "0.00"
		}
		stdPrice := ""
		if strings.TrimSpace(cy.StdPrice) != "" {
			stdPrice = money.Normalize(cy.StdPrice)
		}
		fp.Cycles = append(fp.Cycles, FollowCycle{
			Cycle: lc, CycleName: localCycleNames[lc], UpstreamID: cy.ID, UpstreamName: cy.Name,
			UpstreamPrice: money.Normalize(cy.Price), UpstreamStdPrice: stdPrice, DefaultConfig: cy.DefaultConfig,
			Price: price, Margin: money.Format(money.Parse(price).Sub(money.Parse(conv(cy.Price)))),
		})
	}
	sort.Slice(fp.Cycles, func(i, j int) bool { return fp.Cycles[i].Cycle < fp.Cycles[j].Cycle })

	byCode := map[string][]plugin.UpstreamPrice{}
	for _, pr := range up.Prices {
		byCode[pr.SpecCode] = append(byCode[pr.SpecCode], pr)
	}
	for _, sp := range up.Specs {
		fs := FollowSpec{Code: sp.Code, Name: sp.Name, Unit: sp.Unit, Type: sp.Type}
		prices := byCode[sp.Code]
		if len(prices) == 0 {
			fp.Specs = append(fp.Specs, fs)
			continue
		}
		fs.Priced = true
		if len(prices[0].Tiers) > 0 {
			// 阶梯：单价与固定费一起折算、一起加价（比例加价对整段价等比，固定加价只在基础价上）
			fs.Tiered = true
			fs.UpstreamTiers, fs.Tiers = map[string][]FollowTier{}, map[string][]FollowTier{}
			fs.UpstreamStdTiers = map[string][]FollowTier{}
			for upID, key := range cycleKey {
				ts, ok := prices[0].Tiers[upID]
				if !ok {
					continue
				}
				stdTs := prices[0].StdTiers[upID]
				for _, t := range ts {
					fs.UpstreamTiers[key] = append(fs.UpstreamTiers[key], FollowTier{Start: t.Start, End: t.End, Unit: money.Format4(money.Parse(t.Unit)), Flat: money.Normalize(t.Flat)})
				}
				for _, t := range stdTs {
					fs.UpstreamStdTiers[key] = append(fs.UpstreamStdTiers[key], FollowTier{Start: t.Start, End: t.End, Unit: money.Format4(money.Parse(t.Unit)), Flat: money.Normalize(t.Flat)})
				}
				src := ts
				if std {
					if len(stdTs) == 0 {
						fp.Warnings = append(fp.Warnings, fmt.Sprintf("「%s」没有标准价阶梯，按标准价定价时这一项没写进方案", sp.Name))
						continue
					}
					src = stdTs
				}
				for _, t := range src {
					fs.Tiers[key] = append(fs.Tiers[key], FollowTier{Start: t.Start, End: t.End, Unit: mk.Component(conv(t.Unit), 4), Flat: mk.Component(conv(t.Flat), 2)})
				}
			}
			fp.Specs = append(fp.Specs, fs)
			continue
		}
		if sp.Type == "number" || prices[0].PerUnit {
			fs.PerUnit = true
			fs.UpstreamUnitPrices, fs.UnitPrices = map[string]string{}, map[string]string{}
			fs.UpstreamStdUnitPrices = map[string]string{}
			for upID, key := range cycleKey {
				if p, ok := prices[0].Prices[upID]; ok {
					fs.UpstreamUnitPrices[key] = money.Normalize(p)
				}
				if p, ok := prices[0].StdPrices[upID]; ok {
					fs.UpstreamStdUnitPrices[key] = money.Normalize(p)
				}
				if p, ok := pickBasisPrice(prices[0].Prices, prices[0].StdPrices, upID, std); ok {
					fs.UnitPrices[key] = mk.Component(conv(p), 4)
				}
			}
			fp.Specs = append(fp.Specs, fs)
			continue
		}
		labelOf := map[string]string{}
		for _, o := range sp.Options {
			labelOf[o.Value] = o.Label
		}
		nonNumeric := false
		for _, pr := range prices {
			if _, err := strconv.ParseFloat(pr.Value, 64); err != nil {
				nonNumeric = true
			}
			fo := FollowOption{Value: pr.Value, Label: labelOf[pr.Value], UpstreamPrices: map[string]string{},
				UpstreamStdPrices: map[string]string{}, Prices: map[string]string{}}
			if fo.Label == "" {
				fo.Label = pr.Value
			}
			for upID, key := range cycleKey {
				if p, ok := pr.Prices[upID]; ok {
					fo.UpstreamPrices[key] = money.Normalize(p)
				}
				if p, ok := pr.StdPrices[upID]; ok {
					fo.UpstreamStdPrices[key] = money.Normalize(p)
				}
				if p, ok := pickBasisPrice(pr.Prices, pr.StdPrices, upID, std); ok {
					fo.Prices[key] = mk.Component(conv(p), 2)
				}
			}
			fs.Options = append(fs.Options, fo)
		}
		sort.Slice(fs.Options, func(i, j int) bool {
			a, _ := strconv.ParseFloat(fs.Options[i].Value, 64)
			b, _ := strconv.ParseFloat(fs.Options[j].Value, 64)
			return a < b
		})
		if nonNumeric {
			// 计价引擎的阶梯按数值区间命中，非数值档位（镜像名之类）没法表达
			fs.Priced = false
			fp.Warnings = append(fp.Warnings, fmt.Sprintf("「%s」的档位不是数值，无法自动按档定价，请在计价页手填", sp.Name))
		}
		fp.Specs = append(fp.Specs, fs)
	}
	markManualPrice(fp, up)
	fp.Warnings = uniqueStrings(fp.Warnings)
	return fp
}

// markManualPrice 给要手填价格的规格打结构化标记（FollowSpec.NeedsManualPrice），
// 前端据此标「要手填」，不用去认提示文字里的「手填」两个字。
func markManualPrice(fp *FollowPlan, up *plugin.UpstreamProduct) {
	// 上游规格的全部档位：渠道某一档一个周期的价都没给时，它不会出现在 FollowSpec.Options 里，
	// 只对照有价的档就漏了（导入后它落进相邻更低档的阶梯，按低档价卖）
	upOptions := map[string][]string{}
	for _, s := range up.Specs {
		for _, o := range s.Options {
			upOptions[s.Code] = append(upOptions[s.Code], o.Value)
		}
	}
	for i := range fp.Specs {
		sp := &fp.Specs[i]
		if reason, ok := up.ManualPrice[sp.Code]; ok {
			sp.NeedsManualPrice, sp.ManualPriceReason = true, reason
			if sp.Priced {
				sp.ManualPriceCycles = missingPriceCycles(fp.Cycles, sp, upOptions[sp.Code])
			}
			continue
		}
		if !sp.Priced {
			if len(sp.Options) > 0 && hasUpstreamPrice(sp) {
				// 上游给了价，但档位不是数值，计价引擎的阶梯表达不了（BuildFollowPlan 里把 Priced 关了）
				sp.NeedsManualPrice, sp.ManualPriceReason = true, "档位不是数值，无法自动按档定价"
			}
			continue
		}
		if miss := missingPriceCycles(fp.Cycles, sp, upOptions[sp.Code]); len(miss) > 0 {
			sp.NeedsManualPrice, sp.ManualPriceReason, sp.ManualPriceCycles = true, "上游没给这几个周期的价", miss
		}
	}
}

func hasUpstreamPrice(sp *FollowSpec) bool {
	for _, o := range sp.Options {
		if len(o.UpstreamPrices) > 0 {
			return true
		}
	}
	return false
}

// missingPriceCycles 一个带价规格在哪些本地周期里没有售价（导入后这些周期不会有它的计价项）。
// upOptions 是上游这个规格的全部档位取值（下拉类）：哪一档在某个周期没价，这个周期就算缺。
func missingPriceCycles(cycles []FollowCycle, sp *FollowSpec, upOptions []string) []int32 {
	var out []int32
	hasOption := map[string]bool{}
	for _, o := range sp.Options {
		hasOption[o.Value] = true
	}
	for _, cy := range cycles {
		key := strconv.Itoa(int(cy.Cycle))
		ok := false
		switch {
		case sp.Tiered:
			ok = len(sp.Tiers[key]) > 0
		case sp.PerUnit:
			_, ok = sp.UnitPrices[key]
		default:
			// 档位：每一档都要有这个周期的价。缺价的档位会落进相邻更低档的阶梯，按低档价成交
			ok = len(sp.Options) > 0
			for _, o := range sp.Options {
				if _, has := o.Prices[key]; !has {
					ok = false
					break
				}
			}
			for _, v := range upOptions {
				if !hasOption[v] {
					ok = false // 这一档在所有周期都没价
					break
				}
			}
		}
		if !ok {
			out = append(out, cy.Cycle)
		}
	}
	return out
}

// PreviewUpstreamProduct 向导里选好上游商品后的预览：拉全貌、套规则，不落库。
func PreviewUpstreamProduct(ctx context.Context, resourceTypeID int64, params map[string]any, markup map[string]any) (*FollowPlan, error) {
	mk, err := ParseMarkup(markup)
	if err != nil {
		return nil, err
	}
	src, err := resolveCatalog(ctx, resourceTypeID, params)
	if err != nil {
		return nil, err
	}
	up, err := fetchUpstream(ctx, src, resourceTypeID, params, false)
	if err != nil {
		return nil, err
	}
	if err := upstreamPriceIncomplete(up); err != nil {
		return nil, err
	}
	if err := checkMarkupBasis(mk, up); err != nil {
		return nil, err
	}
	conv, rate, err := upstreamConverter(ctx, up.Currency)
	if err != nil {
		return nil, err
	}
	fp := BuildFollowPlan(up, mk, conv)
	fp.ConvertRate = rate
	return fp, nil
}

// ImportUpstreamReq 「跟随上游」建商品的入参。
type ImportUpstreamReq struct {
	Name            string            `json:"name"`
	Code            string            `json:"code"`
	Description     string            `json:"description"`
	CategoryID      int64             `json:"category_id"`
	ResourceTypeID  int64             `json:"resource_type_id"`
	BillingType     int32             `json:"billing_type"` // 1 预付费（默认）
	Status          int32             `json:"status"`       // 1 上架 / 3 草稿（默认）
	ProvisionParams map[string]string `json:"provision_params"`
	Markup          map[string]any    `json:"markup"`
}

// ImportUpstreamResult 导入结果。
type ImportUpstreamResult struct {
	ID       int64    `json:"id"`
	Cycles   int      `json:"cycles"`
	Specs    int      `json:"specs"`
	Rules    int      `json:"rules"` // 同步下来的上游组合规则条数
	Warnings []string `json:"warnings"`
}

// ImportUpstreamProduct 一次建好：商品 → 规格 → 每周期一个计价方案 → 档位/按量计价项。
func (s *ProductService) ImportUpstreamProduct(ctx context.Context, req *ImportUpstreamReq) (*ImportUpstreamResult, error) {
	mk, err := ParseMarkup(req.Markup)
	if err != nil {
		return nil, err
	}
	if err := s.checkImportTarget(ctx, req); err != nil {
		return nil, err
	}
	params := map[string]any{}
	for k, v := range req.ProvisionParams {
		params[k] = v
	}
	src, err := resolveCatalog(ctx, req.ResourceTypeID, params)
	if err != nil {
		return nil, err
	}
	// 向导里刚预览过的那份直接用，不再对上游算一遍价
	up, err := fetchUpstream(ctx, src, req.ResourceTypeID, params, false)
	if err != nil {
		return nil, err
	}
	return s.importFollow(ctx, req, mk, src, params, up)
}

// checkImportTarget 建商品前的本地校验：名称、分类、资源类型。
func (s *ProductService) checkImportTarget(ctx context.Context, req *ImportUpstreamReq) error {
	if strings.TrimSpace(req.Name) == "" {
		return fmt.Errorf("商品名称不能为空")
	}
	if req.CategoryID <= 0 || s.productRepo.GetCategoryByID(ctx, req.CategoryID) == nil {
		return fmt.Errorf("分类不存在")
	}
	if req.ResourceTypeID <= 0 || s.productRepo.GetCloudResourceTypeByID(ctx, req.ResourceTypeID) == nil {
		return fmt.Errorf("资源类型不存在")
	}
	return nil
}

// importFollow 读到上游全貌之后的部分：核报价、算价、读组合规则、建商品并落库。
// 单个导入读完全貌（多半命中预览的缓存）调它；批量导入拿预览时读到的那份全貌直接调它，
// 写进去的价就是预览里给运营看的价。src 只用来读组合规则和记插件版本。
func (s *ProductService) importFollow(ctx context.Context, req *ImportUpstreamReq, mk Markup, src any,
	params map[string]any, up *plugin.UpstreamProduct) (*ImportUpstreamResult, error) {
	if err := upstreamPriceIncomplete(up); err != nil {
		return nil, err
	}
	if err := checkMarkupBasis(mk, up); err != nil {
		return nil, err
	}
	conv, rate, err := upstreamConverter(ctx, up.Currency)
	if err != nil {
		return nil, err
	}
	fp := BuildFollowPlan(up, mk, conv)
	fp.ConvertRate = rate
	if len(fp.Cycles) == 0 {
		return nil, fmt.Errorf("上游商品没有一个周期能对应到本地计费周期，无法导入")
	}
	var ruleWarns []string
	fp.rules, ruleWarns, fp.rulesOK = fetchUpstreamRules(ctx, src, params, up.Specs)
	fp.Warnings = append(fp.Warnings, ruleWarns...)

	codeVal := strings.TrimSpace(req.Code)
	if codeVal == "" {
		codeVal = genCode("prod")
	} else if s.productRepo.FindByCode(ctx, codeVal) != nil {
		return nil, fmt.Errorf("商品编码 %s 已存在", codeVal)
	}
	billingType := req.BillingType
	if billingType <= 0 {
		billingType = 1
	}
	status := int16(3)
	if req.Status > 0 {
		status = int16(req.Status)
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = up.Description
	}
	ent := &entity.Product{
		CategoryId: req.CategoryID, ResourceTypeId: req.ResourceTypeID,
		Name: strings.TrimSpace(req.Name), Code: codeVal,
		Description:  zeronull.Text(desc),
		BillingTypes: map[string]any{"billing_type": billingType},
		SetupFee:     "0", MinPurchaseQuantity: 1, MaxPurchaseQuantity: 999,
		AutoProvision: true, Status: status,
	}
	if len(req.ProvisionParams) > 0 {
		ent.ProvisionParams = mapToAny(req.ProvisionParams)
	}
	if !s.productRepo.Create(ctx, ent) {
		return nil, fmt.Errorf("创建商品失败")
	}

	state := &FollowState{Mode: "follow", Markup: mk, SyncedAt: time.Now().Format(time.RFC3339), PluginVersion: pluginVersionOf(src),
		Snapshot: &FollowSnapshot{Name: up.Name, Currency: up.Currency, Cycles: up.Cycles, Prices: up.Prices, Specs: up.Specs,
			StdPriceSupported: up.StdPriceSupported}}
	if _, err := applyFollowPlan(ctx, ent.Id, billingTypeStr(billingType), fp, state); err != nil {
		// 商品壳子已经建了，规格/价格没写成：撤掉，别留一个半成品给运营猜
		s.productRepo.Delete(ctx, ent.Id)
		return nil, err
	}
	hlog.CtxInfof(ctx, "import upstream product: %d「%s」 %d 周期 %d 规格", ent.Id, ent.Name, len(fp.Cycles), len(fp.Specs))
	return &ImportUpstreamResult{ID: ent.Id, Cycles: len(fp.Cycles), Specs: len(fp.Specs), Rules: len(fp.rules), Warnings: fp.Warnings}, nil
}

// PriceChange 重同步前后一处价格的变化。
type PriceChange struct {
	Kind          string `json:"kind"` // cycle | option | unit
	Cycle         int32  `json:"cycle"`
	CycleName     string `json:"cycle_name"`
	SpecCode      string `json:"spec_code,omitempty"`
	SpecName      string `json:"spec_name,omitempty"`
	Value         string `json:"value,omitempty"`
	Old           string `json:"old"` // 当前售价；新增的项为空
	New           string `json:"new"`
	UpstreamPrice string `json:"upstream_price"`
}

// ResyncResult 重同步结果。
type ResyncResult struct {
	Applied bool          `json:"applied"`
	Changes []PriceChange `json:"changes"`
	Specs   int           `json:"specs"`
	// Priced 写入的计价项数（所有周期合计），apply=true 才有
	Priced   int      `json:"priced,omitempty"`
	Warnings []string `json:"warnings"`
	// Rules 上游组合规则的变化；nil 表示这次没读到规则（渠道不支持 / 读取失败），同步不动原有规则
	Rules *specrules.RuleDiff `json:"rules,omitempty"`
}

// ResyncUpstreamProduct 重拉上游，算出差异；apply=true 才写入（规格覆盖、价格重算）。
func ResyncUpstreamProduct(ctx context.Context, productID int64, apply bool) (*ResyncResult, error) {
	prod := repo.NewProductRepo().FindByID(ctx, productID)
	if prod == nil {
		return nil, fmt.Errorf("商品不存在")
	}
	state, ok := loadFollowState(prod)
	if !ok || state.Mode != "follow" {
		return nil, fmt.Errorf("该商品不是「跟随上游」定价，请用「同步上游规格」")
	}
	params := productParams(prod)
	src, err := resolveCatalog(ctx, prod.ResourceTypeId, params)
	if err != nil {
		return nil, err
	}
	up, err := fetchUpstream(ctx, src, prod.ResourceTypeId, params, true) // 运营点「同步上游」就是要最新价
	if err != nil {
		return nil, err
	}
	return resyncFollow(ctx, prod, state, src, params, up, apply, nil)
}

// resyncFollow 读到上游全貌之后的「同步上游」：算新定价、和库里现价比差异，apply 才写。
// markup 非 nil 时按它定价并把它存成商品的加价规则（批量导入「更新价格和规格」可以统一换规则），
// nil 用商品自己的规则。批量导入拿预览时读到的那份全貌调它，不再打上游读价。
func resyncFollow(ctx context.Context, prod *entity.Product, state *FollowState, src any, params map[string]any,
	up *plugin.UpstreamProduct, apply bool, markup *Markup) (*ResyncResult, error) {
	productID := prod.Id
	mk := state.Markup
	if markup != nil {
		mk = *markup
	}
	if err := upstreamPriceIncomplete(up); err != nil {
		return nil, err
	}
	if err := checkMarkupBasis(mk, up); err != nil {
		return nil, err
	}
	conv, rate, err := upstreamConverter(ctx, up.Currency)
	if err != nil {
		return nil, err
	}
	fp := BuildFollowPlan(up, mk, conv)
	fp.ConvertRate = rate
	var ruleWarns []string
	fp.rules, ruleWarns, fp.rulesOK = fetchUpstreamRules(ctx, src, params, up.Specs)
	fp.Warnings = append(fp.Warnings, ruleWarns...)
	changes, notes, err := diffFollowPlan(ctx, productID, fp)
	if err != nil {
		return nil, err
	}
	res := &ResyncResult{Changes: changes, Specs: len(fp.Specs), Warnings: append(append([]string{}, fp.Warnings...), notes...)}
	if fp.rulesOK {
		d, err := specrules.DiffUpstream(ctx, productID, specrules.SpecsFromPlugin(up.Specs), fp.rules)
		if err != nil {
			return nil, err
		}
		res.Rules = &d
	}
	if !apply {
		return res, nil
	}
	state.Markup = mk
	state.SyncedAt = time.Now().Format(time.RFC3339)
	state.PluginVersion = pluginVersionOf(src)
	state.Snapshot = &FollowSnapshot{Name: up.Name, Currency: up.Currency, Cycles: up.Cycles, Prices: up.Prices, Specs: up.Specs,
		StdPriceSupported: up.StdPriceSupported}
	n, err := applyFollowPlan(ctx, productID, productBillingType(prod), fp, state)
	if err != nil {
		return nil, err
	}
	res.Applied = true
	res.Priced = n
	return res, nil
}

// SetFollowMarkup 改加价规则：用快照重算售价，不打上游。
func SetFollowMarkup(ctx context.Context, productID int64, markup map[string]any) (*ResyncResult, error) {
	mk, err := ParseMarkup(markup)
	if err != nil {
		return nil, err
	}
	prod := repo.NewProductRepo().FindByID(ctx, productID)
	if prod == nil {
		return nil, fmt.Errorf("商品不存在")
	}
	state, ok := loadFollowState(prod)
	if !ok || state.Mode != "follow" || state.Snapshot == nil {
		return nil, fmt.Errorf("该商品不是「跟随上游」定价")
	}
	up := &plugin.UpstreamProduct{Name: state.Snapshot.Name, Currency: state.Snapshot.Currency, Cycles: state.Snapshot.Cycles,
		Prices: state.Snapshot.Prices, Specs: state.Snapshot.Specs, StdPriceSupported: state.Snapshot.StdPriceSupported}
	if err := checkMarkupBasis(mk, up); err != nil {
		return nil, err
	}
	conv, rate, err := upstreamConverter(ctx, up.Currency)
	if err != nil {
		return nil, err
	}
	fp := BuildFollowPlan(up, mk, conv)
	fp.ConvertRate = rate
	changes, notes, err := diffFollowPlan(ctx, productID, fp)
	if err != nil {
		return nil, err
	}
	state.Markup = mk
	if _, err := applyFollowPricing(ctx, productID, productBillingType(prod), fp, state); err != nil {
		return nil, err
	}
	return &ResyncResult{Applied: true, Changes: changes, Warnings: append(append([]string{}, fp.Warnings...), notes...)}, nil
}

// SwitchFollowOff 转成自定价：价格原样留下，只是以后不再被同步覆盖。
func SwitchFollowOff(ctx context.Context, productID int64) error {
	prod := repo.NewProductRepo().FindByID(ctx, productID)
	if prod == nil {
		return fmt.Errorf("商品不存在")
	}
	state, ok := loadFollowState(prod)
	if !ok {
		return fmt.Errorf("该商品不是「跟随上游」定价")
	}
	state.Mode = "custom"
	state.Snapshot = nil
	return saveFollowState(ctx, globals.DB.Pool, productID, state)
}

// ---- 落库 ----

// applyFollowPlan 事务里：规格重建 + 价格重建 + 状态写回。返回写入的计价项数。
func applyFollowPlan(ctx context.Context, productID int64, billingType string, fp *FollowPlan, state *FollowState) (int, error) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := lockProductForSync(ctx, tx, productID); err != nil { // 同时点两次同步：后一个等前一个写完再读
		return 0, err
	}
	toQty, err := recordLegacySpecValues(ctx, tx, productID, fp.Upstream.Specs)
	if err != nil {
		return 0, err
	}
	if _, err := writeUpstreamSpecs(ctx, tx, productID, fp.Upstream.Specs); err != nil {
		return 0, err
	}
	if fp.rulesOK {
		if err := specrules.ReplaceUpstream(ctx, tx, productID, fp.rules); err != nil {
			return 0, err
		}
	}
	n, err := writeFollowPricing(ctx, tx, productID, billingType, fp, toQty)
	if err != nil {
		return 0, err
	}
	if err := saveFollowState(ctx, tx, productID, state); err != nil {
		return 0, err
	}
	return n, tx.Commit(ctx)
}

// applyFollowPricing 只重算价格（改加价规则时规格不动）。返回写入的计价项数。
func applyFollowPricing(ctx context.Context, productID int64, billingType string, fp *FollowPlan, state *FollowState) (int, error) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := lockProductForSync(ctx, tx, productID); err != nil {
		return 0, err
	}
	n, err := writeFollowPricing(ctx, tx, productID, billingType, fp, nil)
	if err != nil {
		return 0, err
	}
	if err := saveFollowState(ctx, tx, productID, state); err != nil {
		return 0, err
	}
	return n, tx.Commit(ctx)
}

// writeFollowPricing 每个本地周期一个方案（已有的原地更新，保住 id），方案下按上游生成的计价项
// （metadata.source=upstream）整体重建——这是「跟随上游」商品，价格以规则为准，改过的自动项会被盖掉。
//
// 运营的手工设置不动：
//   - 计价页手工加的计价项（没有 source 标记：付费镜像这类「要手填价格」的规格）留着，同名规格不再按上游写，
//     和自定价商品的同步（customPriceSync）同一口径。整条删掉的话上游照收钱、我们这边白送；
//   - 运营停用的方案（status=2）不重新启用；只有上次同步因为上游没有这个周期而停掉的（status=0）
//     在上游又有了时重新启用。
//
// 例外：
//   - 商品一条带 source 标记的计价项都没有（2.6.0.2 之前复制出来的跟随上游商品，复制丢了标记），
//     没标记的项里属于上游带价规格的仍按自动项重写，不然这些商品从此不再跟上游变价；
//   - toQty 是这次从下拉改成数量的规格（老财务插件 1.0.3 前按子项 id 分档）：手工项还按旧取值分档，
//     规格改成数量后一档都命不中、按 0 元成交，同名的手工项也删掉按上游重写（预览里有提醒，见 diffFollowPlan）。
//
// 返回写入的计价项数（所有周期合计）。
func writeFollowPricing(ctx context.Context, tx pgx.Tx, productID int64, billingType string, fp *FollowPlan, toQty map[string]bool) (int, error) {
	legacy, err := followPricingUntagged(ctx, tx, productID)
	if err != nil {
		return 0, err
	}
	rewrite := []string{} // 没有 source 标记、也按自动项删掉重写的规格
	if legacy {
		rewrite = followPricedCodes(fp)
	}
	for code := range toQty {
		rewrite = append(rewrite, code)
	}
	// 同一周期有启用的方案时优先留它（见下面去重）
	rows, err := tx.Query(ctx, `SELECT id, COALESCE(billing_cycle,'') FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL
		ORDER BY (status = 1) DESC, id`, productID)
	if err != nil {
		return 0, err
	}
	existing := map[string]int64{}
	var dupIDs []int64 // 同一周期多张方案：只保留一张（有启用的留最早启用的那张），其余停用（不然只更新最后一张，另一张价格永远陈旧）
	for rows.Next() {
		var id int64
		var cyc string
		if err := rows.Scan(&id, &cyc); err != nil {
			rows.Close()
			return 0, err
		}
		if _, dup := existing[cyc]; dup {
			dupIDs = append(dupIDs, id)
			continue
		}
		existing[cyc] = id
	}
	rows.Close()
	if len(dupIDs) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE pricing_plans SET status = 2, updated_at = NOW() WHERE id = ANY($1)`, dupIDs); err != nil {
			return 0, err
		}
	}

	total := 0
	for _, cy := range fp.Cycles {
		cycKey := localCycleKeys[cy.Cycle]
		extraMap := map[string]any{"upstream_cycle_id": cy.UpstreamID, "upstream_price": cy.UpstreamPrice,
			"upstream_cycle_name": cy.UpstreamName, "markup_basis": fp.Markup.EffectiveBasis()}
		if cy.UpstreamStdPrice != "" {
			extraMap["upstream_std_price"] = cy.UpstreamStdPrice
		}
		extra, _ := sonic.Marshal(extraMap)
		planID, ok := existing[cycKey]
		if ok {
			// currency 一并写：本位币换过之后，方案上的币种若还是旧币，下单会再折算一次。
			// status 只把同步停掉的（0）重新启用，运营停用的（2）不动
			if _, err := tx.Exec(ctx, `UPDATE pricing_plans SET base_price = $2, status = CASE WHEN status = 0 THEN 1 ELSE status END, currency = $4,
				extra = COALESCE(extra,'{}'::jsonb) || $3::jsonb, updated_at = NOW() WHERE id = $1`,
				planID, cy.Price, string(extra), currency.Base()); err != nil {
				return 0, err
			}
			delete(existing, cycKey)
		} else {
			if err := tx.QueryRow(ctx, `INSERT INTO pricing_plans
				(product_id, name, billing_type, billing_cycle, base_price, currency, priority, status, extra, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, $7, 1, 1, $6::jsonb, NOW(), NOW()) RETURNING id`,
				productID, cy.CycleName, billingType, cycKey, cy.Price, string(extra), currency.Base()).Scan(&planID); err != nil {
				return 0, err
			}
		}
		// 上次按上游生成的计价项重建（阶梯随外键级联删除）；手工加的留着，同名规格不再按上游写
		if _, err := tx.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id = $1
			AND (metadata->>'source' = 'upstream' OR spec_code = ANY($2::text[]))`, planID, rewrite); err != nil {
			return 0, err
		}
		manual, err := planItemCodes(ctx, tx, planID)
		if err != nil {
			return 0, err
		}
		n, err := insertFollowItems(ctx, tx, planID, cy.Cycle, fp.Specs, manual, nil)
		if err != nil {
			return 0, err
		}
		total += n
	}
	// 上游不再提供的周期：停用，不删（历史订单还指着它）
	for _, planID := range existing {
		// 只停启用中的：运营停用的（2）改成 0 的话，上游哪次给回来这个周期就会被当成「同步停掉的」重新启用
		if _, err := tx.Exec(ctx, `UPDATE pricing_plans SET status = 0, updated_at = NOW() WHERE id = $1 AND status = 1`, planID); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// sqlQueryer 连接池与事务都满足。
type sqlQueryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// followPricingUntagged 商品有计价项、却一条带 source=upstream 标记的都没有：2.6.0.2 之前复制出来的
// 跟随上游商品（复制丢了标记）。正常导入 / 同步写的自动项从第一版起都带标记。
func followPricingUntagged(ctx context.Context, q sqlQueryer, productID int64) (bool, error) {
	var hasItems, tagged bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
			WHERE pp.product_id = $1 AND pp.deleted_at IS NULL),
		EXISTS (SELECT 1 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
			WHERE pp.product_id = $1 AND pp.deleted_at IS NULL AND pi.metadata->>'source' = 'upstream')`, productID).Scan(&hasItems, &tagged)
	return hasItems && !tagged, err
}

// followPricedCodes 这次按上游写计价项的规格编码。
func followPricedCodes(fp *FollowPlan) []string {
	out := []string{}
	for _, sp := range fp.Specs {
		if sp.Priced {
			out = append(out, sp.Code)
		}
	}
	return out
}

// planItemCodes 方案下现有计价项的规格编码。
func planItemCodes(ctx context.Context, q sqlQueryer, planID int64) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT spec_code FROM pricing_items WHERE plan_id = $1`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out[code] = true
	}
	return out, rows.Err()
}

// insertFollowItems 把 fp.Specs 里带价的规格按 cycle 写成方案 planID 的计价项：
// 按量规格一条 per_unit，档位规格一条 tiered + 每档一条阶梯（区间 [本档, 下一档) 的固定费 = 该档价）。
// 写入的项都打 metadata.source=upstream，重同步时据此只覆盖自动生成的、不动手工加的。
//
// min_quantity：计价引擎把提交的 0 抬成 min_quantity 再算。数量型阶梯（数据盘 0=不加）和带「0」档的
// 下拉（老财务的是否：0/1）写 0，0 就按 0 算；否则「不加数据盘」按 1GB 收、「否」按「是」收。
// 其余档位规格的取值是选项 id，不会提交 0，照旧写 1。
//
// skip 里的规格编码不写（自定价商品上运营已经手工配过的项）；scale 把本位币金额换成方案币种
// （nil = 方案就是本位币）。返回写入的计价项数。
func insertFollowItems(ctx context.Context, tx pgx.Tx, planID int64, cycle int32, specs []FollowSpec,
	skip map[string]bool, scale func(string) string) (int, error) {
	if scale == nil {
		scale = func(s string) string { return s }
	}
	key := strconv.Itoa(int(cycle))
	n := 0
	for i, sp := range specs {
		if !sp.Priced || skip[sp.Code] {
			continue
		}
		if sp.Tiered {
			ts, ok := sp.Tiers[key]
			if !ok || len(ts) == 0 {
				continue
			}
			metaMap := map[string]any{"upstream_tiers": sp.UpstreamTiers[key], "source": "upstream"}
			if std := sp.UpstreamStdTiers[key]; len(std) > 0 {
				metaMap["upstream_std_tiers"] = std
			}
			meta, _ := sonic.Marshal(metaMap)
			var itemID int64
			if err := tx.QueryRow(ctx, `INSERT INTO pricing_items
				(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
				VALUES ($1, $2, $3, 'tiered', '0', '0', $7, $4, $5, $6::jsonb) RETURNING id`,
				planID, sp.Code, sp.Name, zeronull.Text(sp.Unit), i, string(meta), followMinQuantity(sp)).Scan(&itemID); err != nil {
				return n, err
			}
			for _, t := range ts {
				var end any
				if t.End != "" {
					end = t.End
				}
				if _, err := tx.Exec(ctx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
					VALUES ($1, $2, $3, $4, $5)`, itemID, t.Start, end, scale(t.Unit), scale(t.Flat)); err != nil {
					return n, err
				}
			}
			n++
			continue
		}
		if sp.PerUnit {
			unit, ok := sp.UnitPrices[key]
			if !ok {
				continue
			}
			metaMap := map[string]any{"upstream_unit_price": sp.UpstreamUnitPrices[key], "source": "upstream"}
			if std := sp.UpstreamStdUnitPrices[key]; std != "" {
				metaMap["upstream_std_unit_price"] = std
			}
			meta, _ := sonic.Marshal(metaMap)
			if _, err := tx.Exec(ctx, `INSERT INTO pricing_items
				(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
				VALUES ($1, $2, $3, 'per_unit', $4, '0', 1, $5, $6, $7::jsonb)`,
				planID, sp.Code, sp.Name, scale(unit), zeronull.Text(sp.Unit), i, string(meta)); err != nil {
				return n, err
			}
			n++
			continue
		}
		upstream := map[string]string{}
		upstreamStd := map[string]string{}
		var tiers []FollowOption
		for _, o := range sp.Options {
			if _, ok := o.Prices[key]; ok {
				upstream[o.Value] = o.UpstreamPrices[key]
				if v, ok := o.UpstreamStdPrices[key]; ok {
					upstreamStd[o.Value] = v
				}
				tiers = append(tiers, o)
			}
		}
		if len(tiers) == 0 {
			continue
		}
		metaMap := map[string]any{"upstream": upstream, "source": "upstream"}
		if len(upstreamStd) > 0 {
			metaMap["upstream_std"] = upstreamStd
		}
		meta, _ := sonic.Marshal(metaMap)
		var itemID int64
		if err := tx.QueryRow(ctx, `INSERT INTO pricing_items
			(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
			VALUES ($1, $2, $3, 'tiered', '0', '0', $7, $4, $5, $6::jsonb) RETURNING id`,
			planID, sp.Code, sp.Name, zeronull.Text(sp.Unit), i, string(meta), followMinQuantity(sp)).Scan(&itemID); err != nil {
			return n, err
		}
		for j, o := range tiers {
			var end any
			if j+1 < len(tiers) {
				end = tiers[j+1].Value
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
				VALUES ($1, $2, $3, '0', $4)`, itemID, o.Value, end, scale(o.Prices[key])); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}

// followMinQuantity 跟随上游写的阶梯计价项的 min_quantity：0 是合法取值的写 0，见 insertFollowItems。
func followMinQuantity(sp FollowSpec) int {
	if sp.Type == "number" {
		return 0
	}
	for _, o := range sp.Options {
		if v, err := strconv.ParseFloat(strings.TrimSpace(o.Value), 64); err == nil && v == 0 {
			return 0
		}
	}
	return 1
}

// pluginVersionOf 渠道插件的版本（Manifest.Version）；测试里的假上游没有就是空。
func pluginVersionOf(src any) string {
	if p, ok := src.(plugin.Plugin); ok {
		return p.Manifest().Version
	}
	return ""
}

// diffFollowPlan 新定价 vs 库里现价，只列同步后真会变的。notes 是同步时原样保留、不按上游重写的东西
// （运营停用的周期、计价页手工加的计价项，见 writeFollowPricing），预览和结果里如实告诉运营。
func diffFollowPlan(ctx context.Context, productID int64, fp *FollowPlan) ([]PriceChange, []string, error) {
	pool := globals.DB.Pool
	curPlan := map[string]string{} // billing_cycle → base_price（同步要更新的那张方案是启用的）
	disabled := map[string]bool{}  // 同步要更新的那张方案是运营停用的：同步后还是停用
	// 和 writeFollowPricing 挑同一张：同一周期有启用的优先，再按 id
	rows, err := pool.Query(ctx, `SELECT COALESCE(billing_cycle,''), base_price, status FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL
		ORDER BY (status = 1) DESC, id`, productID)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for rows.Next() {
		var cyc, price string
		var st int16
		if err := rows.Scan(&cyc, &price, &st); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if seen[cyc] {
			continue
		}
		seen[cyc] = true
		switch st {
		case 1:
			curPlan[cyc] = money.Normalize(price)
		case 0: // 上次同步因为上游没有这个周期停掉的：上游又有了就重新启用，按新上架算
		default:
			disabled[cyc] = true
		}
	}
	rows.Close()
	legacy, err := followPricingUntagged(ctx, pool, productID)
	if err != nil {
		return nil, nil, err
	}
	priced := map[string]bool{}
	for _, c := range followPricedCodes(fp) {
		priced[c] = true
	}
	var upSpecs []plugin.ProductSpec
	if fp.Upstream != nil {
		upSpecs = fp.Upstream.Specs
	}
	toQty, err := specsTurningQuantity(ctx, pool, productID, upSpecs)
	if err != nil {
		return nil, nil, err
	}
	// (billing_cycle, spec_code, tier_start) → flat_fee；per_unit 用 tier_start=""
	curItem := map[string]string{}
	manual := map[string]bool{} // billing_cycle|spec_code → 手工加的计价项（同步保留，同名规格不按上游写）
	var manualCodes []string
	staleQty := map[string]bool{} // 从下拉改成数量的规格上有手工项（同步删掉按上游重写）
	var staleQtyCodes []string
	rows, err = pool.Query(ctx, `
		SELECT COALESCE(pp.billing_cycle,''), pi.spec_code, pi.price_type, pi.unit_price, COALESCE(pt.tier_start::text,''), COALESCE(pt.flat_fee::text,''), COALESCE(pt.unit_price::text,''),
		       COALESCE(pi.metadata->>'source','') = 'upstream'
		FROM pricing_items pi
		JOIN pricing_plans pp ON pp.id = pi.plan_id AND pp.deleted_at IS NULL AND pp.status = 1
		LEFT JOIN pricing_tiers pt ON pt.pricing_item_id = pi.id
		WHERE pp.product_id = $1`, productID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var cyc, code, ptype, unit, start, flat, tierUnit string
		var tagged bool
		if err := rows.Scan(&cyc, &code, &ptype, &unit, &start, &flat, &tierUnit, &tagged); err != nil {
			rows.Close()
			return nil, nil, err
		}
		switch {
		case tagged, legacy && priced[code]:
		case toQty[code]:
			if !staleQty[code] {
				staleQtyCodes = append(staleQtyCodes, code)
			}
			staleQty[code] = true
		default:
			if !manual[cyc+"|"+code] {
				manualCodes = append(manualCodes, code)
			}
			manual[cyc+"|"+code] = true
		}
		if ptype == "tiered" {
			if start != "" {
				curItem[cyc+"|"+code+"|"+money.Normalize(start)] = money.Normalize(flat)
				curItem[cyc+"|"+code+"|"+money.Normalize(start)+"|unit"] = money.Format4(money.Parse(tierUnit))
			}
		} else {
			curItem[cyc+"|"+code+"|"] = money.Normalize(unit)
		}
	}
	rows.Close()
	notes := followKeptNotes(fp, disabled, manualCodes, staleQtyCodes)

	changes := []PriceChange{} // 空也回 []，前端不用再防 null
	for _, cy := range fp.Cycles {
		cycKey := localCycleKeys[cy.Cycle]
		key := strconv.Itoa(int(cy.Cycle))
		if disabled[cycKey] {
			continue // 停用的方案同步后还是停用，不对外卖（notes 里写了）
		}
		if old := curPlan[cycKey]; old != money.Normalize(cy.Price) {
			changes = append(changes, PriceChange{Kind: "cycle", Cycle: cy.Cycle, CycleName: cy.CycleName, Old: old, New: cy.Price, UpstreamPrice: cy.UpstreamPrice})
		}
		for _, sp := range fp.Specs {
			if !sp.Priced || manual[cycKey+"|"+sp.Code] {
				continue
			}
			if sp.Tiered {
				for _, t := range sp.Tiers[key] {
					k := cycKey + "|" + sp.Code + "|" + money.Normalize(t.Start)
					oldFlat, oldUnit := curItem[k], curItem[k+"|unit"]
					if oldFlat == money.Normalize(t.Flat) && oldUnit == money.Format4(money.Parse(t.Unit)) {
						continue
					}
					old := ""
					if _, ok := curItem[k]; ok {
						old = tierPriceText(oldUnit, oldFlat)
					}
					var ut FollowTier
					for _, u := range sp.UpstreamTiers[key] {
						if u.Start == t.Start {
							ut = u
						}
					}
					changes = append(changes, PriceChange{Kind: "tier", Cycle: cy.Cycle, CycleName: cy.CycleName, SpecCode: sp.Code, SpecName: sp.Name,
						Value: tierRangeText(t, sp.Unit), Old: old, New: tierPriceText(t.Unit, t.Flat), UpstreamPrice: tierPriceText(ut.Unit, ut.Flat)})
				}
				continue
			}
			if sp.PerUnit {
				if n, ok := sp.UnitPrices[key]; ok {
					if old := curItem[cycKey+"|"+sp.Code+"|"]; old != money.Normalize(n) {
						changes = append(changes, PriceChange{Kind: "unit", Cycle: cy.Cycle, CycleName: cy.CycleName, SpecCode: sp.Code, SpecName: sp.Name, Old: old, New: n, UpstreamPrice: sp.UpstreamUnitPrices[key]})
					}
				}
				continue
			}
			for _, o := range sp.Options {
				n, ok := o.Prices[key]
				if !ok {
					continue
				}
				if old := curItem[cycKey+"|"+sp.Code+"|"+money.Normalize(o.Value)]; old != money.Normalize(n) {
					changes = append(changes, PriceChange{Kind: "option", Cycle: cy.Cycle, CycleName: cy.CycleName, SpecCode: sp.Code, SpecName: sp.Name, Value: o.Label, Old: old, New: n, UpstreamPrice: o.UpstreamPrices[key]})
				}
			}
		}
	}
	return changes, notes, nil
}

// followKeptNotes 同步时原样保留 / 特别处理的东西，给运营看的说明（预览弹窗、批量预览、结果里都带）。
// staleQtyCodes 是从下拉改成数量、上面有手工项的规格（手工项会被删掉按上游重写，见 writeFollowPricing）。
func followKeptNotes(fp *FollowPlan, disabled map[string]bool, manualCodes, staleQtyCodes []string) []string {
	var notes []string
	for _, cy := range fp.Cycles {
		if disabled[localCycleKeys[cy.Cycle]] {
			notes = append(notes, fmt.Sprintf("「%s」方案已停用：同步只更新它的价格，不会重新启用", cy.CycleName))
		}
	}
	nameOf := map[string]string{}
	if fp.Upstream != nil {
		for _, sp := range fp.Upstream.Specs {
			nameOf[sp.Code] = sp.Name
		}
	}
	for _, sp := range fp.Specs {
		nameOf[sp.Code] = sp.Name
	}
	names := func(codes []string) string {
		out := make([]string, 0, len(codes))
		for _, c := range codes {
			if n := strings.TrimSpace(nameOf[c]); n != "" {
				out = append(out, n)
			} else {
				out = append(out, c)
			}
		}
		return strings.Join(uniqueStrings(out), "、")
	}
	for _, c := range staleQtyCodes {
		notes = append(notes, fmt.Sprintf("「%s」改成了按数量计价：计价页手工配的同名计价项还按旧的选项值分档，改成数量后一档都对不上（等于白送），"+
			"同步时删掉、按上游重写；上游没给价的周期请到计价页按数量重新手填", names([]string{c})))
	}
	if len(manualCodes) > 0 {
		notes = append(notes, fmt.Sprintf("计价页手工加的计价项（%s）同步时保留，这几项不按上游重算", names(manualCodes)))
	}
	return notes
}

// specsTurningQuantity 这次同步会从下拉改成数量的规格：上游给的是数量型，本地现在还是带选项的下拉
// （和 recordLegacySpecValues 同一口径，只读，预览用）。
func specsTurningQuantity(ctx context.Context, q sqlQueryer, productID int64, specs []plugin.ProductSpec) (map[string]bool, error) {
	var codes []string
	for _, sp := range specs {
		if sp.Type == "number" && strings.TrimSpace(sp.Code) != "" {
			codes = append(codes, sp.Code)
		}
	}
	out := map[string]bool{}
	if len(codes) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT t.code FROM spec_templates t JOIN spec_options o ON o.template_id = t.id
		WHERE t.product_id = $1 AND t.deleted_at IS NULL AND t.code = ANY($2) AND COALESCE(t.input_type,'') = 'select'
		  AND TRIM(o.value) <> ''`, productID, codes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out[code] = true
	}
	return out, rows.Err()
}

// tierRangeText 阶梯区间给人看：「1-10Mbps」「11Mbps 起」。
func tierRangeText(t FollowTier, unit string) string {
	if t.End == "" {
		return t.Start + unit + " 起"
	}
	// 区间是 [Start, End)，按整数档位展示成闭区间
	end := money.Parse(t.End).Sub(decimal.NewFromInt(1))
	return t.Start + "-" + end.String() + unit
}

// tierPriceText 阶梯价给人看：「单价 2.0000 + 固定 30.00」。
func tierPriceText(unit, flat string) string {
	if strings.TrimSpace(unit) == "" && strings.TrimSpace(flat) == "" {
		return ""
	}
	return "单价 " + unit + " + 固定 " + flat
}

// ---- 状态读写 ----

func loadFollowState(prod *entity.Product) (*FollowState, bool) {
	extra, _ := any(prod.Extra).(map[string]any)
	raw, ok := extra[followExtraKey]
	if !ok || raw == nil {
		return nil, false
	}
	b, err := sonic.Marshal(raw)
	if err != nil {
		return nil, false
	}
	var st FollowState
	if err := sonic.Unmarshal(b, &st); err != nil {
		return nil, false
	}
	return &st, true
}

// FollowStateOf 给出参用：商品是不是跟随上游、规则是什么。快照不外露。
func FollowStateOf(prod *entity.Product) map[string]any {
	st, ok := loadFollowState(prod)
	if !ok {
		return nil
	}
	return map[string]any{"mode": st.Mode, "markup": st.Markup.Map(), "synced_at": st.SyncedAt}
}

// sqlExecer 连接池与事务都满足。
type sqlExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

func saveFollowState(ctx context.Context, db sqlExecer, productID int64, st *FollowState) error {
	b, err := sonic.Marshal(map[string]any{followExtraKey: st})
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE products SET extra = COALESCE(extra,'{}'::jsonb) || $2::jsonb, updated_at = NOW() WHERE id = $1`, productID, string(b))
	return err
}

func productParams(prod *entity.Product) map[string]any {
	params := map[string]any{}
	if m, ok := any(prod.ProvisionParams).(map[string]any); ok {
		for k, v := range m {
			params[k] = v
		}
	}
	return params
}

func productBillingType(prod *entity.Product) string {
	if m, ok := any(prod.BillingTypes).(map[string]any); ok {
		switch v := m["billing_type"].(type) {
		case float64:
			return billingTypeStr(int32(v))
		case int32:
			return billingTypeStr(v)
		case int:
			return billingTypeStr(int32(v))
		case string:
			n, _ := strconv.Atoi(v)
			return billingTypeStr(int32(n))
		}
	}
	return "prepaid"
}

func billingTypeStr(v int32) string {
	switch v {
	case 2:
		return "postpaid"
	case 3:
		return "one_time"
	}
	return "prepaid"
}

// upstreamPriceIncomplete 上游报价没拿全时拦下：缺价的档位会被并进相邻更低档，
// 客户选高配按低配价成交，平台倒贴。多半是上游临时波动（限流、超时），让运营稍后重试。
func upstreamPriceIncomplete(up *plugin.UpstreamProduct) error {
	if up == nil || len(up.PriceErrors) == 0 {
		return nil
	}
	detail := up.PriceErrors
	if len(detail) > 3 {
		detail = append(append([]string{}, detail[:3]...), fmt.Sprintf("…等 %d 处", len(up.PriceErrors)))
	}
	return fmt.Errorf("上游报价没有拿全（%s）。多半是上游临时波动，请等一两分钟再试；反复出现请检查上游商品的档位配置",
		strings.Join(detail, "；"))
}
