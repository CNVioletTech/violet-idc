package plugin

import (
	"context"
	"errors"
)

// ErrCatalogUnsupported 这类上游商品的档位价本来就没有接口可读，再试多少次也一样。渠道返回时包一层：
// fmt.Errorf("zjmf: …%w", ErrCatalogUnsupported)。同步规格时据此和「这次没读到、过会儿再试」分开：
// 前者照旧只同步规格、价格由运营手填；后者新增的东西先不放开，等读到价再补。
var ErrCatalogUnsupported = errors.New("档位价格上游没有接口可读")

// UpstreamCycle 上游商品的一个计费周期。
type UpstreamCycle struct {
	ID      string `json:"id"`      // 上游周期 id（下单时的 duration_id）
	Name    string `json:"name"`    // 上游周期名（月 / 季度 / 年…）
	Months  int    `json:"months"`  // 折成月数；小时付、天付这类非整月的为 0
	Seconds int64  `json:"seconds"` // 周期时长（秒），有就带
	// Price 该周期**默认配置的整机价**：每个 select 规格取第一档、每个必填 number 规格取
	// 最小值、可选规格（数据盘这类 0=不加）不计，各部件价之和再加上游的周期基础价（若有）。
	// 落库时它就是 pricing_plans.base_price；档位价（UpstreamPrice）都是相对它的差价。
	Price string `json:"price"`
	// DefaultConfig 整机价对应的默认配置，给运营看的描述串（「1核·1GB·30GB·1Mbps」）。
	DefaultConfig string `json:"default_config,omitempty"`
	// StdPrice 同一份默认配置的**上游官网标准价**（未计我们这个下游账号的客户等级折扣与优惠）。
	// Price 是进货价（成本价），这个是"官网挂牌价"，运营想按官网价打折卖时用它当基准。
	// 上游不支持（老版本没有 price_basis 参数）时留空，见 UpstreamProduct.StdPriceSupported。
	StdPrice string `json:"std_price,omitempty"`
}

// UpstreamTier 按量规格的一段阶梯：数量落在 [Start, End) 时价 = Unit × 数量 + Flat。
// End 为空表示无上限。与本地计价引擎 pricing_tiers 的口径一致（calcTiered）。
//
// 上游分段累加的价（魔方云 step 型：第 k 段 = 前几段整段价之和 + 本段 (值-段起+1)×单价）
// 可以精确换算成这个形态：第 k 段 unit = p_k，flat = Σ_{j<k}(hi_j-lo_j+1)p_j - (lo_k-1)p_k。
// Flat 可以是负数（首段 lo>1 时）。
type UpstreamTier struct {
	Start string `json:"start"`
	End   string `json:"end,omitempty"`
	Unit  string `json:"unit"`
	Flat  string `json:"flat"`
}

// UpstreamPrice 某规格的某个档位在各周期下的上游价格。
//
// 价格是**相对默认配置的差价**：UpstreamCycle.Price 已含默认档，这里每档 = 该档价 − 默认档价
// （默认档 0；上游把更便宜的档排在后面时可以是负数）。可选规格（数据盘 0=不加）默认不计，
// 差价就等于绝对价。任意配置的总价 = UpstreamCycle.Price + Σ各规格差价 = 上游的绝对价。
//
// select 型规格一个档位一条；number 型规格（带宽这类按量的）一条：价格随数量线性时
// PerUnit=true，Prices 里是**每单位**的价（每 Mbps / 每个 IP）；不线性（上游分段配价）
// 或需要扣掉默认量的价时 Tiers 里是每个周期的阶梯，Prices 为空。
type UpstreamPrice struct {
	SpecCode string            `json:"spec_code"`
	Value    string            `json:"value"`
	PerUnit  bool              `json:"per_unit"`
	Prices   map[string]string `json:"prices"` // 周期 id → 价格
	// Tiers 周期 id → 阶梯（按 Start 升序）。非空时这是阶梯计价的按量规格。
	Tiers map[string][]UpstreamTier `json:"tiers,omitempty"`
	// StdPrices / StdTiers 与 Prices / Tiers 一一对应的**上游标准价**口径（同样是相对默认档的差价）。
	// 上游不支持标准价时留空。
	StdPrices map[string]string         `json:"std_prices,omitempty"`
	StdTiers  map[string][]UpstreamTier `json:"std_tiers,omitempty"`
	// Refs 周期 id → 这一项并进 UpstreamCycle.Price 的默认部分（Prices / Tiers 已减掉它）。
	// 加回去就是不含默认配置的绝对价：自定价商品的基础价是运营按上游「不含配置的商品价」定的，
	// 档位价得按绝对价写（老财务）。渠道没有这个口径（v10 只有整机价）时留空。
	Refs map[string]string `json:"refs,omitempty"`
}

// UpstreamProduct 上游商品的全貌：建「跟随上游」商品要的全部东西。
type UpstreamProduct struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Currency 上游标价用的币种（v10 商品目录的 currency_code / 老财务的 currency）。
	// 本地本位币不同时，导入前按汇率折算；拿不到就当 CNY（两代魔方都默认人民币）。
	Currency string          `json:"currency"`
	Cycles   []UpstreamCycle `json:"cycles"`
	Specs    []ProductSpec   `json:"specs"`
	Prices   []UpstreamPrice `json:"prices"`
	// Warnings 拿不到价格、或者上游给的数据对不上的地方。
	// 不让这些细节把整个导入拦下来，但要给运营看见，他们才知道哪些价要手填。
	Warnings []string `json:"warnings"`
	// PriceErrors 某个周期/档位的价格没拿到（上游算价接口报错、超时、限流）。
	// 与 Warnings 不同：这不是"这项要手填"，而是报价不完整——照样导入会把缺价的档位
	// 并进相邻更低档（客户选 4 核按 2 核价成交）。非空时导入/同步/预览都应当拦下，
	// 提示运营稍后重试（多半是上游临时波动）。
	PriceErrors []string `json:"price_errors,omitempty"`
	// StdPriceSupported 本次抓取是否真拿到了上游标准价（UpstreamCycle.StdPrice /
	// UpstreamPrice.StdPrices 是否可信）。false 时所有标准价字段都是空的，
	// 「按上游标准价定价」要拦下来报错，不能悄悄回落到成本价去打折。
	StdPriceSupported bool `json:"std_price_supported"`
	// ManualPrice 规格 code → 原因：上游这项配置要收钱，但渠道读不出它的价（算价结果里没有这一项、
	// 按量价推不出单价或阶梯、付费镜像…），要运营在计价页手填。Warnings 里有同一件事给人看的那句话，
	// 这里是给程序认的结构化标记（后台据此给规格打「要手填价格」）。上游本来就不标价的规格（区域、线路）不在这里。
	ManualPrice map[string]string `json:"manual_price,omitempty"`
}

// MarkManualPrice 记一项要手填价格的规格（同一项只记第一次的原因）。调用方负责并发保护。
func (u *UpstreamProduct) MarkManualPrice(code, reason string) {
	if code == "" {
		return
	}
	if u.ManualPrice == nil {
		u.ManualPrice = map[string]string{}
	}
	if _, ok := u.ManualPrice[code]; !ok {
		u.ManualPrice[code] = reason
	}
}

// ProductCatalogSource 可选能力：读上游商品的全貌（名称、周期价、带价格的档位）。
//
// 与 ProductSpecSource 的区别：那个只回"有哪些档位"，这个连每个档位在每个
// 周期下卖多少钱一起回。「跟随上游」定价靠它；没实现的渠道只能自定价。
type ProductCatalogSource interface {
	GetUpstreamProduct(ctx context.Context, params map[string]any) (*UpstreamProduct, error)
}
