package product_service

// 自定价商品同步上游规格时怎么处理价格（单个「从上游同步规格」和批量「更新已导入」同一套）：
//
//   - 已有档位、已有数量段的价是运营定的，一个不动——计价页改过的项还带着 source=upstream 标记，
//     分不出改没改过，所以不能「删掉自动生成的再按成本价重写」；
//   - 上游新增的档位、放大的数量范围没有价：不补的话新档位落进低一档的阶梯按低价卖、
//     超出的数量一档都命不中按 0 元卖。按上游成本价补上，并在结果里点名是哪几档、哪个方案；
//   - 有方案补不了（上游没有它的计费周期、缺汇率）时，新东西先不放开（上限留在原来的、档位先不加），
//     点名是哪个方案、怎么办、填哪个取值；
//   - 这次没读到价（读价失败、报价不全、上游币种没汇率）时，本地没有的一律先不放开，读到价以后再同步会当新增的补上。
//
// 写重了的价怎么收、放大的范围够不够本，在 custom_price_check.go。
//
// 例外是旧口径的价（见 syncUpstreamSpecs 的 legacyAll / toQty）：那些阶梯和新规格对不上，只能整项重写。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
)

// 按成本价写进方案的几种情况（SpecPriceNote.Kind）。
const (
	priceNoteNewSpec   = "new_spec"   // 上游新增的整个规格
	priceNoteNewOption = "new_option" // 上游新增的档位
	priceNoteRange     = "range"      // 放大的数量范围
	priceNotePlanEmpty = "plan_empty" // 方案原来一条计价项都没有，整套生成
	priceNoteRewritten = "rewritten"  // 旧口径的价，整项重写
)

// SpecPriceNote 这次按上游成本价写进方案的一处（运营要去计价页改成自己的售价）。
type SpecPriceNote struct {
	Kind      string `json:"kind"`
	PlanID    int64  `json:"plan_id"`
	PlanName  string `json:"plan_name"`
	CycleName string `json:"cycle_name"`
	SpecCode  string `json:"spec_code"`
	SpecName  string `json:"spec_name"`
	// Range 哪一档 / 哪一段（「4核」「101-200个」）；空 = 整个规格
	Range string `json:"range,omitempty"`
	// Price 补的成本价（「60.00」「5.0000/个」）；整个规格的不列
	Price string `json:"price,omitempty"`
	// OldPrice 整项重写（kind=rewritten）前的价，一档一档列出来：「2核 25.00、4核 60.00」
	OldPrice string `json:"old_price,omitempty"`
}

// SpecHold 上游有、这次先没放开的一处：有方案定不了它的价。
type SpecHold struct {
	SpecCode string `json:"spec_code"`
	SpecName string `json:"spec_name"`
	// Range 没放开的档位 / 数量段；空 = 整个规格
	Range string `json:"range,omitempty"`
	// Value 在计价页补价时「起始数量」要填的值：档位的取值（镜像、老财务的档位是编号，光看名字猜不出来），
	// 数量段的起点。ValueEnd「结束数量」（不含），空 = 留空。整个规格没放开的都不给。
	Value    string `json:"value,omitempty"`
	ValueEnd string `json:"value_end,omitempty"`
	// Retry 只是这次没读到价：以后再同步一次就会补上，不用手工配价
	Retry bool `json:"retry,omitempty"`
	// Plans 定不了价的方案和原因
	Plans []SpecHoldPlan `json:"plans"`
}

// SpecHoldPlan 定不了价的方案。
type SpecHoldPlan struct {
	PlanID    int64  `json:"plan_id"`
	PlanName  string `json:"plan_name"`
	CycleName string `json:"cycle_name"`
	Reason    string `json:"reason"`
}

// localSpec 同步前本地商品上的一个规格。
type localSpec struct {
	number   bool
	min, max *decimal.Decimal // max 为 nil = 没有上限
	def      string
	unit     string
	values   map[string]bool   // 下拉的取值（含停用的）
	labels   map[string]string // 取值 → 名字
}

// has 同步前就能选到这个取值（停用的也算：它的价是运营定过的）。
func (l *localSpec) has(value string, v decimal.Decimal) bool {
	if l == nil {
		return false
	}
	if l.number {
		return (l.min == nil || !v.LessThan(*l.min)) && (l.max == nil || !v.GreaterThan(*l.max))
	}
	return l.values[value]
}

func loadLocalSpecs(ctx context.Context, tx pgx.Tx, productID int64) (map[string]*localSpec, error) {
	rows, err := tx.Query(ctx, `SELECT st.code, COALESCE(st.input_type,''), st.min_value::text, st.max_value::text, COALESCE(st.default_value,''), COALESCE(st.unit,''),
		       COALESCE(so.value,''), COALESCE(so.label,'')
		FROM spec_templates st LEFT JOIN spec_options so ON so.template_id = st.id
		WHERE st.product_id = $1 AND st.deleted_at IS NULL`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*localSpec{}
	for rows.Next() {
		var code, inputType, def, unit, value, label string
		var minV, maxV *string
		if err := rows.Scan(&code, &inputType, &minV, &maxV, &def, &unit, &value, &label); err != nil {
			return nil, err
		}
		l := out[code]
		if l == nil {
			l = &localSpec{number: inputType != "select", def: def, unit: unit, values: map[string]bool{}, labels: map[string]string{}}
			if minV != nil {
				d := money.Parse(*minV)
				l.min = &d
			}
			if maxV != nil {
				if d := money.Parse(*maxV); d.IsPositive() {
					l.max = &d
				}
			}
			out[code] = l
		}
		if value != "" {
			l.values[value], l.labels[value] = true, label
		}
	}
	return out, rows.Err()
}

// planTier / planItem / pricePlan 方案现有的计价（同步过程中改了什么同时改这里，后面的档位接着算）。
type planTier struct {
	id         int64
	start      decimal.Decimal
	end        *decimal.Decimal
	unit, flat decimal.Decimal
}

type planItem struct {
	id     int64
	name   string
	ptype  string
	tiered bool
	unit   decimal.Decimal // 按量的单价；阶梯没命中时的兜底单价
	setup  decimal.Decimal
	minQty int
	maxQty int
	tagged bool     // metadata.source=upstream
	meta   itemMeta // 写进去时记下的上游原价
	tiers  []planTier
}

// covered 不看阶梯就有价：固定价、按量单价，或阶梯配了兜底单价。这是运营自己的公式，新档位也按它算，不动。
func (it *planItem) covered() bool { return !it.tiered || !it.unit.IsZero() }

// hit 数量 q 落进哪一段，和计价引擎（pricing_service.calcTiered）同一口径：按起点从小到大取第一段包含它的。
func (it *planItem) hit(q decimal.Decimal) *planTier {
	for i := range it.tiers {
		t := &it.tiers[i]
		if q.LessThan(t.start) || (t.end != nil && !q.LessThan(*t.end)) {
			continue
		}
		return t
	}
	return nil
}

func (it *planItem) startsAt(q decimal.Decimal) bool {
	for i := range it.tiers {
		if it.tiers[i].start.Equal(q) {
			return true
		}
	}
	return false
}

func (it *planItem) sortTiers() {
	sort.SliceStable(it.tiers, func(i, j int) bool { return it.tiers[i].start.LessThan(it.tiers[j].start) })
}

type pricePlan struct {
	id       int64
	name     string
	cycle    string // 周期编码 monthly…
	currency string
	enabled  bool
	empty    bool  // 同步前一条计价项都没有（一口价）
	cycleNo  int32 // 上游对得上的本地周期编码；0 = 对不上
	skip     string
	scale    func(string) string
	items    map[string]*planItem
	// dups 同一规格写了不止一条计价项的，全部的几条（items 里是引擎正在用的最后一条）
	dups map[string][]*planItem
	// rewrote 旧口径、这次删掉要整项重写的规格 → 原来的价
	rewrote map[string]string
}

func (p *pricePlan) cycleName() string {
	for no, key := range localCycleKeys {
		if key == p.cycle {
			return localCycleNames[no]
		}
	}
	return ""
}

// label 提示里怎么叫这个方案：名字里看不出周期的补上周期，好几个周期的方案常常同名。
func (p *pricePlan) label() string {
	cy := p.cycleName()
	if cy == "" || strings.Contains(p.name, cy) {
		return "「" + p.name + "」"
	}
	return "「" + p.name + "」（" + cy + "）"
}

func (p *pricePlan) money(s string) string {
	if p.scale == nil {
		return s
	}
	return p.scale(s)
}

// loadPricePlans 商品的计价方案、计价项、阶梯。fp 为 nil 时每个方案都定不了价，原因是 noPrice。
func loadPricePlans(ctx context.Context, tx pgx.Tx, productID int64, fp *FollowPlan, noPrice string) ([]*pricePlan, []string, error) {
	rows, err := tx.Query(ctx, `SELECT id, name, COALESCE(billing_cycle,''), COALESCE(currency,''), status = 1
		FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL ORDER BY id`, productID)
	if err != nil {
		return nil, nil, err
	}
	var plans []*pricePlan
	byID := map[int64]*pricePlan{}
	ids := []int64{}
	for rows.Next() {
		p := &pricePlan{items: map[string]*planItem{}, dups: map[string][]*planItem{}, rewrote: map[string]string{}, empty: true}
		if err := rows.Scan(&p.id, &p.name, &p.cycle, &p.currency, &p.enabled); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if p.cycle == "" {
			p.cycle = localCycleKeys[1] // billing_cycle 为空的方案是隐式月付（计价引擎同一口径）
		}
		plans = append(plans, p)
		byID[p.id] = p
		ids = append(ids, p.id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	var warns []string
	for _, p := range plans {
		if fp == nil {
			p.skip = noPrice
			continue
		}
		p.skip = "上游没有这个计费周期的价"
		for _, cy := range fp.Cycles {
			if localCycleKeys[cy.Cycle] == p.cycle {
				p.skip, p.cycleNo = "", cy.Cycle
			}
		}
		if p.currency == "" || currency.IsBase(p.currency) {
			continue
		}
		rate, err := currency.Rate(ctx, tx, p.currency)
		if err != nil || !rate.IsPositive() {
			if p.skip == "" {
				p.skip, p.cycleNo = p.currency+" 没有可用汇率", 0
				if p.enabled {
					warns = append(warns, fmt.Sprintf("方案「%s」按 %s 定价但没有可用汇率，档位价未生成", p.name, p.currency))
				}
			}
			continue
		}
		// 1 方案币 = rate 本位币 → 方案币金额 = 本位币金额 / rate
		p.scale = func(s string) string { return money.Format4(money.Parse(s).Div(rate)) }
	}

	rows, err = tx.Query(ctx, `SELECT pi.plan_id, pi.id, pi.spec_code, pi.spec_value, pi.price_type, COALESCE(pi.unit_price::text,'0'), COALESCE(pi.setup_fee::text,'0'),
		       COALESCE(pi.min_quantity,0), COALESCE(pi.max_quantity,0), COALESCE(pi.metadata->>'source','') = 'upstream', COALESCE(pi.metadata::text,''), pt.id, pt.tier_start::text, pt.tier_end::text, pt.unit_price::text, pt.flat_fee::text
		  FROM pricing_items pi LEFT JOIN pricing_tiers pt ON pt.pricing_item_id = pi.id
		 WHERE pi.plan_id = ANY($1) ORDER BY pi.id, pt.tier_start, pt.id`, ids)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var planID, itemID int64
		var code, name, ptype, unit, setup, meta string
		var minQty, maxQty int
		var tagged bool
		var tierID *int64
		var start, end, tunit, flat *string
		if err := rows.Scan(&planID, &itemID, &code, &name, &ptype, &unit, &setup, &minQty, &maxQty, &tagged, &meta, &tierID, &start, &end, &tunit, &flat); err != nil {
			return nil, nil, err
		}
		p := byID[planID]
		p.empty = false
		it := p.items[code]
		if it == nil || it.id != itemID { // 同一编码有两条时计价引擎用后面那条
			prev := it
			it = &planItem{id: itemID, name: name, ptype: ptype, tiered: ptype == "tiered", unit: money.Parse(unit), setup: money.Parse(setup),
				minQty: minQty, maxQty: maxQty, tagged: tagged}
			if tagged {
				_ = sonic.UnmarshalString(meta, &it.meta) // 读不出来就当没记，只少一个「改没改过」的依据
			}
			if prev != nil {
				if len(p.dups[code]) == 0 {
					p.dups[code] = []*planItem{prev}
				}
				p.dups[code] = append(p.dups[code], it)
			}
			p.items[code] = it
		}
		if tierID == nil {
			continue
		}
		t := planTier{id: *tierID, start: money.Parse(*start)}
		if end != nil {
			e := money.Parse(*end)
			t.end = &e
		}
		if tunit != nil {
			t.unit = money.Parse(*tunit)
		}
		if flat != nil {
			t.flat = money.Parse(*flat)
		}
		it.tiers = append(it.tiers, t)
	}
	return plans, warns, rows.Err()
}

// ---- 上游成本价 ----

// costAt 上游在这个周期给取值 v 定的价（本位币）；没给返回 false。数量比上游第一段的起点还小的是 0 元：
// 上游「前几个不要钱」就是这么写的（配置项从 1 起、价从第 2 个写起）。
func costAt(fs *FollowSpec, cycleNo int32, value string, v decimal.Decimal) (unit, flat string, ok bool) {
	if fs == nil || !fs.Priced || cycleNo == 0 {
		return "", "", false
	}
	key := strconv.Itoa(int(cycleNo))
	switch {
	case fs.Tiered:
		for i, t := range fs.Tiers[key] {
			if i == 0 && v.LessThan(money.Parse(t.Start)) {
				return "0", "0", true
			}
			if v.LessThan(money.Parse(t.Start)) || (t.End != "" && !v.LessThan(money.Parse(t.End))) {
				continue
			}
			return t.Unit, t.Flat, true
		}
	case fs.PerUnit:
		if u, has := fs.UnitPrices[key]; has {
			return u, "0", true
		}
	default:
		for _, o := range fs.Options {
			if o.Value == value {
				if p, has := o.Prices[key]; has {
					return "0", p, true
				}
			}
		}
	}
	return "", "", false
}

// costRange 上游在这个周期给数量段 [lo, hi) 定的价，按上游的分段切开；有一截没给就算没给（返回 nil）。
// hi 为 nil = 不封顶。单价 × 数量 + 固定费按整个数量算，切开后每一截的单价、固定费照旧。
// 比上游第一段的起点还小的那一截是 0 元（同 costAt）。
func costRange(fs *FollowSpec, cycleNo int32, lo decimal.Decimal, hi *decimal.Decimal) []FollowTier {
	if fs == nil || !fs.Priced || cycleNo == 0 {
		return nil
	}
	key := strconv.Itoa(int(cycleNo))
	src := fs.Tiers[key]
	if fs.PerUnit {
		u, has := fs.UnitPrices[key]
		if !has {
			return nil
		}
		src = []FollowTier{{Start: "0", Unit: u, Flat: "0"}}
	}
	var out []FollowTier
	at := lo
	for _, t := range src {
		start := money.Parse(t.Start)
		if t.End != "" && !money.Parse(t.End).GreaterThan(at) {
			continue
		}
		if start.GreaterThan(at) {
			if len(out) > 0 || t.Start != src[0].Start {
				return nil // 中间有一截上游没给价
			}
			end := start
			if hi != nil && hi.LessThan(end) {
				end = *hi
			}
			out = append(out, FollowTier{Start: at.String(), End: end.String(), Unit: "0", Flat: "0"})
			if at = end; hi != nil && !at.LessThan(*hi) {
				return out
			}
		}
		end := t.End
		if hi != nil && (end == "" || money.Parse(end).GreaterThan(*hi)) {
			end = hi.String()
		}
		out = append(out, FollowTier{Start: at.String(), End: end, Unit: t.Unit, Flat: t.Flat})
		if end == "" {
			return out
		}
		if at = money.Parse(end); hi != nil && !at.LessThan(*hi) {
			return out
		}
	}
	return nil
}

func costText(p *pricePlan, unit, flat, unitName string) string {
	return priceText(p, money.Parse(p.money(unit)), money.Parse(p.money(flat)), unitName)
}

// priceText 一档的价怎么写：「60.00」「5.0000/个」；unit、flat 已经是方案的币种。
func priceText(p *pricePlan, unit, flat decimal.Decimal, unitName string) string {
	s := ""
	switch {
	case unit.IsZero():
		s = money.Format(flat)
	case flat.IsZero():
		s = strings.TrimSuffix(money.Format4(unit)+"/"+strings.TrimSpace(unitName), "/")
	default:
		s = tierPriceText(money.Format4(unit), money.Format(flat))
	}
	if p.currency != "" && !currency.IsBase(p.currency) {
		s += " " + p.currency
	}
	return s
}

// ---- 缺价的部分 ----

// priceGap 一个方案里某个规格没有价（或者会按低一档卖）的一处。
type priceGap struct {
	option bool   // 下拉的一档；否则是数量段 [lo, hi)
	value  string // 下拉取值
	label  string // 提示里怎么叫：「4核」「101-200个」
	lo     decimal.Decimal
	hi     *decimal.Decimal
	// fresh 这次新增的（同步前选不到）；否则是本来就能选、但没配过价的
	fresh bool
	// tail 数量段排在运营配的最后一段之后：以前的版本放大过上限、没补价，按新增的处理
	tail bool
	// head 数量段排在运营配的第一段之前：新购按 0 元放行（「前几个免费」就是这么写的）
	head         bool
	upper, lower bool // fresh 的数量段：上限放大出来的 / 下限降低出来的
	// cut 这一段现在落在一条不封顶的老阶梯里，按它卖不够本：先把那条收到 lo 为止再补（阶梯 id）
	cut int64
}

func numOption(value string) (decimal.Decimal, bool) {
	d, err := decimal.NewFromString(strings.TrimSpace(value))
	return d, err == nil
}

func rangeLabel(lo decimal.Decimal, hi *decimal.Decimal, unit string) string {
	if hi == nil {
		return lo.String() + unit + " 起"
	}
	last := hi.Sub(decimal.NewFromInt(1))
	if !last.GreaterThan(lo) {
		return lo.String() + unit
	}
	return tierRangeText(FollowTier{Start: lo.String(), End: hi.String()}, unit)
}

// numberSpan 数量型规格要收钱的范围 [lo, hi)；hi 为 nil = 不封顶。
func numberSpan(sp plugin.ProductSpec) (lo decimal.Decimal, hi *decimal.Decimal) {
	one := decimal.NewFromInt(1)
	lo = decimal.NewFromFloat(sp.Min)
	if !lo.IsPositive() { // 0 = 不加，不收钱
		lo = one
		if sp.Step > 0 {
			lo = decimal.NewFromFloat(sp.Step)
		}
	}
	if sp.Max > 0 {
		h := decimal.NewFromFloat(sp.Max).Add(one)
		hi = &h
	}
	return lo, hi
}

// gapsOf 规格 sp 在计价项 it 上缺价的地方。it 为 nil = 方案没有这一项的计价项：只列新增的部分。
func gapsOf(it *planItem, sp plugin.ProductSpec, loc *localSpec) []priceGap {
	if it != nil && it.covered() {
		return nil
	}
	if sp.Type != "number" {
		var out []priceGap
		for _, o := range sp.Options {
			v, ok := numOption(o.Value)
			if !ok {
				continue // 计价引擎的阶梯按数值区间命中，这种档位要运营手填（上游的提示里有）
			}
			fresh := !loc.has(o.Value, v)
			g := priceGap{option: true, value: o.Value, label: o.Label, lo: v, fresh: fresh}
			if g.label == "" {
				g.label = o.Value
			}
			switch {
			case it == nil:
				if fresh {
					out = append(out, g)
				}
			case v.IsZero() && it.minQty > 0:
				if fresh { // 数量 0 会被抬成最小数量，按那一档收
					out = append(out, g)
				}
			default:
				t := it.hit(v)
				if t == nil || (fresh && t.unit.IsZero() && !it.startsAt(v)) {
					// 命中的是低一档的固定价：阶梯写成 [本档, 下一档)，新档位夹在里面
					out = append(out, g)
				}
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].lo.LessThan(out[j].lo) })
		return out
	}

	one := decimal.NewFromInt(1)
	lo, hi := numberSpan(sp)
	type span struct {
		lo         decimal.Decimal
		hi         *decimal.Decimal
		tail, head bool
	}
	var free []span
	at, open, below := lo, true, false // below：前面有配过的段
	if it != nil {
		for i, t := range it.tiers {
			end := t.start
			if hi != nil && !t.start.LessThan(*hi) {
				if i > 0 {
					break
				}
				end = *hi // 整个范围都在第一段之前
			}
			below = true
			if t.start.GreaterThan(at) {
				free = append(free, span{lo: at, hi: &end, head: i == 0})
			}
			if hi != nil && !t.start.LessThan(*hi) {
				open = false
				break
			}
			if t.end == nil {
				open = false
				break
			}
			if t.end.GreaterThan(at) {
				at = *t.end
			}
		}
	}
	if open && (hi == nil || (at.LessThan(*hi) && !at.GreaterThan(decimal.NewFromFloat(sp.Max)))) {
		free = append(free, span{lo: at, hi: hi, tail: below})
	}
	var out []priceGap
	add := func(g priceGap) {
		if g.hi != nil && !g.lo.LessThan(*g.hi) {
			return
		}
		g.label = rangeLabel(g.lo, g.hi, sp.Unit)
		out = append(out, g)
	}
	for _, f := range free {
		if loc == nil || !loc.number {
			add(priceGap{lo: f.lo, hi: f.hi, fresh: true, upper: true})
			continue
		}
		cur := f.lo
		if loc.min != nil && cur.LessThan(*loc.min) {
			end := loc.min
			if f.hi != nil && f.hi.LessThan(*end) {
				end = f.hi
			}
			add(priceGap{lo: cur, hi: end, fresh: true, lower: true, head: f.head})
			cur = *end
		}
		if loc.max == nil {
			add(priceGap{lo: cur, hi: f.hi, tail: f.tail, head: f.head})
			continue
		}
		edge := loc.max.Add(one)
		if cur.LessThan(edge) {
			end := &edge
			if f.hi != nil && f.hi.LessThan(edge) {
				end = f.hi
			}
			add(priceGap{lo: cur, hi: end, tail: f.tail, head: f.head})
			cur = *end
		}
		add(priceGap{lo: cur, hi: f.hi, fresh: true, upper: true})
	}
	if it == nil {
		fresh := out[:0]
		for _, g := range out {
			if g.fresh {
				fresh = append(fresh, g)
			}
		}
		out = fresh
	}
	return out
}

// ---- 同步 ----

// customPriceSync 一次自定价同步里和价格有关的全部状态。
type customPriceSync struct {
	single bool // 单个「从上游同步规格」；false = 批量
	fp     *FollowPlan
	// charged 上游收钱的规格（报价没拿全时 fp 为空，也要认得出来）
	charged map[string]bool
	specs   []plugin.ProductSpec // 这次要落库的规格；先不放开的部分从这里去掉
	local   map[string]*localSpec
	plans   []*pricePlan
	// 这次没读到上游的价（读价失败、报价不全、没汇率；渠道本来就没有价可读的不算）的原因。
	// unreadAll：连哪几项收钱都不知道，本地没有的一律先不放开；否则只管 charged 里的
	unreadWhy string
	unreadAll bool
	// 认「自动写的价」用：上游币折本位币（没汇率时为 nil），以及写价时可能套过的加价规则
	conv    func(string) string
	markups []Markup

	toQty     map[string]bool // 从下拉改成数量的规格：旧阶梯按选项 id 分档，和数量对不上
	legacyAll bool            // 上次是旧版插件同步的：自动生成的价整套是旧口径

	dropped map[string]map[string]bool // 先不加的档位：规格 → 取值

	priced []SpecPriceNote
	held   []SpecHold
	below  []SpecBelowCost
	dups   []SpecPriceDuplicate
	warns  []string
	total  int
}

func (s *customPriceSync) anyEnabledPlan() bool {
	for _, p := range s.plans {
		if p.enabled {
			return true
		}
	}
	return false
}

func (s *customPriceSync) followSpec(code string) *FollowSpec {
	if s.fp == nil {
		return nil
	}
	for i := range s.fp.Specs {
		if s.fp.Specs[i].Code == code {
			return &s.fp.Specs[i]
		}
	}
	return nil
}

// before 同步前的这个规格；从下拉改成数量的按「没有」算，它的旧取值和数量没有关系。
func (s *customPriceSync) before(sp plugin.ProductSpec) *localSpec {
	l := s.local[sp.Code]
	if l != nil && (s.toQty[sp.Code] || (sp.Type == "number" && !l.number)) {
		return nil
	}
	return l
}

// whole 方案里这一项要不要整项按成本价生成（现在没有计价项）：上游新增的规格、旧口径要重写的，
// 以及单个同步遇到一条计价项都没有的方案——「先建好方案再同步一次」就是这么用的。
// 其余的（别的项配了价、唯独这一项没有）是运营有意不收钱，不补。
func (s *customPriceSync) whole(p *pricePlan, sp plugin.ProductSpec) bool {
	if p.items[sp.Code] != nil {
		return false
	}
	_, rewrote := p.rewrote[sp.Code]
	return s.before(sp) == nil || rewrote || (p.enabled && s.single && (s.legacyAll || p.empty))
}

// rewriteLegacy 旧口径的价：对得上周期的方案里把上次自动生成的那几项删掉，后面整项重写。原来的价记下来给站长看。
// 返回这次没重写成的方案和原因（它们的旧价原样留着）。
func (s *customPriceSync) rewriteLegacy(ctx context.Context, tx pgx.Tx) (map[int64]string, error) {
	skipped := map[int64]string{}
	if !s.single || (!s.legacyAll && len(s.toQty) == 0) {
		return skipped, nil
	}
	for _, p := range s.plans {
		if !p.enabled {
			continue
		}
		if p.skip != "" {
			skipped[p.id] = p.skip
			continue
		}
		for code, it := range p.items {
			if !s.legacyAll && !s.toQty[code] {
				continue
			}
			all := p.dups[code] // 写重了的几条一起删
			if len(all) == 0 {
				all = []*planItem{it}
			}
			var gone, left []*planItem
			var texts []string
			for i := len(all) - 1; i >= 0; i-- { // 正在用的那条写在前面
				if all[i].tagged {
					gone = append(gone, all[i])
					texts = append(texts, s.itemText(p, code, all[i], nil))
				} else {
					left = append([]*planItem{all[i]}, left...)
				}
			}
			if len(gone) == 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `DELETE FROM pricing_items WHERE id = ANY($1)`, followItemID(gone)); err != nil {
				return nil, err
			}
			delete(p.items, code)
			delete(p.dups, code)
			if len(left) > 0 {
				p.items[code] = left[len(left)-1]
			}
			if len(left) > 1 {
				p.dups[code] = left
			}
			p.rewrote[code] = strings.Join(uniqueStrings(texts), "；另写了一条：")
		}
	}
	return skipped, nil
}

// holdSpan 数量段里没放开的部分：label 是整段（不放开就是整段不放开），lo、hi 是要站长补价的那一截。
type holdSpan struct {
	plans []SpecHoldPlan
	lo    decimal.Decimal
	hi    *decimal.Decimal
}

func (h *holdSpan) add(p SpecHoldPlan, g priceGap) {
	if len(h.plans) == 0 {
		h.lo, h.hi = g.lo, g.hi
	} else {
		if g.lo.LessThan(h.lo) {
			h.lo = g.lo
		}
		if h.hi != nil && (g.hi == nil || g.hi.GreaterThan(*h.hi)) {
			h.hi = g.hi
		}
	}
	h.plans = append(h.plans, p)
}

// settle 新增的规格、档位、放大的范围，凡是有启用的方案定不了价的，先从 specs 里去掉并记下来。
// 一口价方案（一条计价项都没有）怎么选都是一个价，不拦，写价时提示；但这次没读到价时也先不放开——
// 放开了就成了「本地有的」，读到价以后再同步不会再给它补。
func (s *customPriceSync) settle() error {
	kept := make([]plugin.ProductSpec, 0, len(s.specs))
	for _, sp := range s.specs {
		why := s.unread(sp.Code)
		if s.toQty[sp.Code] { // 整项重写或由运营手改，不在这里拦（重写不了的整个不保存）
			if why != "" && s.anyEnabledPlan() {
				return fmt.Errorf("这次同步没有保存：上游把「%s」从选项改成了按数量计价，这次又没读到它的价：%s。放开了会按 0 元卖，请处理好以后再同步一次", sp.Name, why)
			}
			kept = append(kept, sp)
			continue
		}
		loc, fs := s.before(sp), s.followSpec(sp.Code)
		specPlans := []SpecHoldPlan{}
		options := map[string][]SpecHoldPlan{}
		var upper, lower holdSpan
		for _, p := range s.plans {
			if !p.enabled || (p.empty && why == "") {
				continue
			}
			it := p.items[sp.Code]
			if it == nil && !s.charged[sp.Code] && why == "" {
				continue // 上游不标价的规格（区域、线路）
			}
			reason := why
			if reason == "" {
				reason = p.skip
			}
			if reason == "" {
				reason = "上游没给它在这个计费周期的价"
			}
			hp := SpecHoldPlan{PlanID: p.id, PlanName: p.name, CycleName: p.cycleName(), Reason: reason}
			var gaps []priceGap
			if why != "" {
				gaps = unseen(it, sp, loc)
			} else {
				if it == nil && s.whole(p, sp) {
					if loc == nil && (p.skip != "" || !s.wholeCost(fs, p.cycleNo)) {
						specPlans = append(specPlans, hp)
						continue
					}
					if p.skip == "" && sp.Type == "number" {
						continue
					}
				}
				gaps = s.gaps(p, sp, loc, fs)
			}
			for _, g := range gaps {
				if !g.fresh {
					continue
				}
				if why == "" {
					ok := false
					if g.option {
						_, _, ok = costAt(fs, p.cycleNo, g.value, g.lo)
					} else {
						ok = costRange(fs, p.cycleNo, g.lo, g.hi) != nil
					}
					if ok {
						continue
					}
				}
				switch {
				case g.option:
					options[g.value] = append(options[g.value], hp)
				case loc == nil:
					specPlans = append(specPlans, hp)
				case g.lower:
					lower.add(hp, g)
				default:
					upper.add(hp, g)
				}
			}
		}
		hold := func(h SpecHold, plans []SpecHoldPlan) {
			h.SpecCode, h.SpecName, h.Plans, h.Retry = sp.Code, sp.Name, uniqueHoldPlans(plans), why != ""
			s.held = append(s.held, h)
		}
		if len(specPlans) > 0 {
			hold(SpecHold{}, specPlans)
			continue
		}
		if len(options) > 0 {
			opts := make([]plugin.ProductSpecOption, 0, len(sp.Options))
			for _, o := range sp.Options {
				if ps := options[o.Value]; len(ps) > 0 {
					s.drop(sp.Code, o.Value)
					h := SpecHold{Range: o.Label}
					if h.Range == "" {
						h.Range = o.Value
					}
					if v, ok := numOption(o.Value); ok {
						h.Value = v.String()
						if next := nextValue(v, sp, loc); next != nil {
							h.ValueEnd = next.String()
						}
					}
					hold(h, ps)
					continue
				}
				opts = append(opts, o)
			}
			if len(opts) == 0 {
				if loc == nil { // 新规格一档都定不了价：整个先不加
					continue
				}
				return fmt.Errorf("这次同步没有保存：上游把「%s」的档位全换了，有方案定不了新档位的价：%s。%s", sp.Name,
					holdPlansText(s.held[len(s.held)-1].Plans), holdAdvice(why != "", "给它补上这几档的价"))
			}
			sp.Options = opts
			if _, gone := options[sp.Default]; gone {
				sp.Default = opts[0].Value
				for _, o := range opts {
					if loc != nil && o.Value == loc.def {
						sp.Default = o.Value
					}
				}
			}
		}
		lo, hi := numberSpan(sp)
		was := sp
		if len(upper.plans) > 0 {
			if edge := loc.max.Add(decimal.NewFromInt(1)); edge.GreaterThan(lo) {
				lo = edge
			}
			hold(upper.held(rangeLabel(lo, hi, sp.Unit)), upper.plans)
			sp.Max = loc.max.InexactFloat64()
		}
		if len(lower.plans) > 0 {
			lo, _ = numberSpan(sp)
			end := loc.min
			if hi != nil && hi.LessThan(*end) {
				end = hi
			}
			hold(lower.held(rangeLabel(lo, end, sp.Unit)), lower.plans)
			sp.Min = loc.min.InexactFloat64()
		}
		if len(upper.plans)+len(lower.plans) > 0 {
			if sp.Max > 0 && sp.Min > sp.Max { // 上游把范围整个挪走了：扣下新的，一个能选的数量都不剩
				h := s.held[len(s.held)-1]
				min := decimal.Zero
				if loc.min != nil {
					min = *loc.min
				}
				return fmt.Errorf("这次同步没有保存：上游把「%s」的范围从 %s 换成了 %s，两段不重叠，有方案定不了新范围的价：%s。%s", sp.Name,
					rangeLabel(min, ptr(loc.max.Add(decimal.NewFromInt(1))), sp.Unit), spanLabel(was),
					holdPlansText(h.Plans), holdAdvice(why != "", "给它补上新范围的价（"+holdValues(h)+"）"))
			}
			if d, ok := numOption(sp.Default); ok && (d.LessThan(decimal.NewFromFloat(sp.Min)) || (sp.Max > 0 && d.GreaterThan(decimal.NewFromFloat(sp.Max)))) {
				sp.Default = loc.def
			}
		}
		kept = append(kept, sp)
	}
	s.specs = kept
	return nil
}

func (h *holdSpan) held(label string) SpecHold {
	out := SpecHold{Range: label, Value: h.lo.String()}
	if h.hi != nil {
		out.ValueEnd = h.hi.String()
	}
	return out
}

func spanLabel(sp plugin.ProductSpec) string {
	lo, hi := numberSpan(sp)
	return rangeLabel(lo, hi, sp.Unit)
}

func (s *customPriceSync) drop(code, value string) {
	if s.dropped == nil {
		s.dropped = map[string]map[string]bool{}
	}
	if s.dropped[code] == nil {
		s.dropped[code] = map[string]bool{}
	}
	s.dropped[code][value] = true
}

// wholeCost 整项生成时上游给没给这个周期的价。
func (s *customPriceSync) wholeCost(fs *FollowSpec, cycleNo int32) bool {
	if fs == nil || !fs.Priced || cycleNo == 0 {
		return false
	}
	key := strconv.Itoa(int(cycleNo))
	if fs.Tiered {
		return len(fs.Tiers[key]) > 0
	}
	if fs.PerUnit {
		_, ok := fs.UnitPrices[key]
		return ok
	}
	for _, o := range fs.Options {
		if _, ok := o.Prices[key]; ok {
			return true
		}
	}
	return false
}

// fill 把缺的价按上游成本价补进各个方案。在 settle 之后调。
func (s *customPriceSync) fill(ctx context.Context, tx pgx.Tx) error {
	type loose struct{ spec, rng string }
	var order []loose
	unpriced := map[loose][]string{} // 补不了、也没拦的：提示运营自己去配
	unset := map[string][]string{}   // 方案别的项都配了价、唯独这一项没有
	var unsetOrder []string
	noRead := map[string][]string{} // 渠道没有价可读、上游新增的规格：方案里没有它的计价项
	free := map[loose][]string{}    // 排在第一段之前、按 0 元卖的
	var freeOrder []loose
	freeHead := func(p *pricePlan, sp plugin.ProductSpec, label string) {
		k := loose{sp.Name, label}
		if free[k] == nil {
			freeOrder = append(freeOrder, k)
		}
		free[k] = append(free[k], p.label())
	}
	rewrote := func(p *pricePlan, code string) bool { _, ok := p.rewrote[code]; return ok }
	miss := func(p *pricePlan, sp plugin.ProductSpec, label string) {
		k := loose{sp.Name, label}
		if unpriced[k] == nil {
			order = append(order, k)
		}
		name := p.label()
		if !p.enabled {
			name += "（停用中）"
		}
		unpriced[k] = append(unpriced[k], name)
	}
	for _, p := range s.plans {
		if !p.enabled && s.legacyAll {
			continue // 停用的方案还是整套旧口径的价，启用前要重新配，逐档补没有意义
		}
		if p.empty && p.skip != "" {
			if p.enabled && s.fp != nil && len(s.charged) > 0 {
				s.warns = append(s.warns, fmt.Sprintf("方案%s一条计价项都没有，档位价也没能生成（%s）：客户怎么选配置都只收基础价，不对的话请到计价页配上",
					p.label(), p.skip))
			}
			continue
		}
		kind := func(code string) string {
			switch {
			case rewrote(p, code):
				return priceNoteRewritten
			case s.local[code] == nil:
				return priceNoteNewSpec
			case p.empty:
				return priceNotePlanEmpty
			}
			return priceNoteNewSpec
		}
		// 整项生成的一次写完：顺序（sort_order）和别的地方按上游生成的一致
		if p.skip == "" {
			skip := map[string]bool{}
			var specs []FollowSpec
			for _, sp := range s.specs {
				fs := s.followSpec(sp.Code)
				if fs == nil {
					continue
				}
				cp := *fs
				cp.Options = withoutOptions(fs.Options, s.dropped[sp.Code])
				specs = append(specs, cp)
				if !s.whole(p, sp) || (s.toQty[sp.Code] && !p.enabled) {
					skip[sp.Code] = true
				}
			}
			n, err := insertFollowItems(ctx, tx, p.id, p.cycleNo, specs, skip, p.scale)
			if err != nil {
				return err
			}
			s.total += n
			for i := range specs {
				if skip[specs[i].Code] || !s.wholeCost(&specs[i], p.cycleNo) {
					continue
				}
				s.priced = append(s.priced, SpecPriceNote{Kind: kind(specs[i].Code), PlanID: p.id, PlanName: p.name, CycleName: p.cycleName(),
					SpecCode: specs[i].Code, SpecName: specs[i].Name, OldPrice: p.rewrote[specs[i].Code]})
			}
		}
		for i, sp := range s.specs {
			it, loc, fs := p.items[sp.Code], s.before(sp), s.followSpec(sp.Code)
			if s.toQty[sp.Code] && !p.enabled {
				continue
			}
			if it == nil && s.whole(p, sp) {
				if s.charged[sp.Code] && (p.skip != "" || !s.wholeCost(fs, p.cycleNo)) {
					miss(p, sp, "")
				} else if s.fp == nil && s.unreadWhy == "" && loc == nil && p.enabled && !p.empty && len(s.local) > 0 {
					noRead[sp.Name] = append(noRead[sp.Name], p.label())
				}
				continue
			}
			if s.toQty[sp.Code] {
				s.warns = append(s.warns, fmt.Sprintf("「%s」改成了按数量计价，方案「%s」里有手工配的同名计价项，没有自动覆盖：它多半还按旧的选项值分档，请到计价页改成按数量的阶梯",
					sp.Name, p.name))
				continue
			}
			if it == nil && !s.charged[sp.Code] {
				continue
			}
			gaps := s.gaps(p, sp, loc, fs)
			if it == nil && len(gaps) == 0 && s.single && p.enabled {
				if unset[sp.Name] == nil {
					unsetOrder = append(unsetOrder, sp.Name)
				}
				unset[sp.Name] = append(unset[sp.Name], p.label())
			}
			var todo []priceGap
			for _, g := range gaps {
				if g.head && !g.fresh { // 本来就能选、排在第一段之前：按 0 元卖。上游也不收钱的不用提
					if s.costsMoney(fs, p.cycleNo, g) {
						freeHead(p, sp, g.label)
					}
					continue
				}
				ok := false
				if g.fresh || g.tail {
					if g.option {
						_, _, ok = costAt(fs, p.cycleNo, g.value, g.lo)
					} else {
						ok = costRange(fs, p.cycleNo, g.lo, g.hi) != nil
					}
				}
				if ok {
					todo = append(todo, g)
				} else {
					miss(p, sp, g.label)
				}
			}
			if len(todo) == 0 {
				s.checkCost(p, sp, loc, fs)
				continue
			}
			var err error
			if it == nil {
				if it, err = p.flatItem(ctx, tx, sp, fs, loc, todo, i); err != nil {
					return err
				}
				if it == nil {
					continue // 上游这几档也不要钱
				}
			}
			// 从大到小切：先切大的，小的那一档到它为止，大的不会又落回低一档的价里
			for j := len(todo) - 1; j >= 0; j-- {
				g := todo[j]
				if !g.option {
					continue
				}
				unit, flat, _ := costAt(fs, p.cycleNo, g.value, g.lo)
				if err := it.insertOption(ctx, tx, g.lo, nextValue(g.lo, sp, loc), money.Parse(p.money(unit)), money.Parse(p.money(flat))); err != nil {
					return err
				}
			}
			for _, g := range todo {
				note := SpecPriceNote{Kind: priceNoteRange, PlanID: p.id, PlanName: p.name, CycleName: p.cycleName(),
					SpecCode: sp.Code, SpecName: sp.Name, Range: g.label}
				if g.option {
					unit, flat, _ := costAt(fs, p.cycleNo, g.value, g.lo)
					note.Kind, note.Price = priceNoteNewOption, costText(p, unit, flat, sp.Unit)
				} else {
					if g.cut != 0 {
						if err := it.cutTier(ctx, tx, g.cut, g.lo); err != nil {
							return err
						}
					}
					var texts []string
					for _, t := range costRange(fs, p.cycleNo, g.lo, g.hi) {
						var end *decimal.Decimal
						if t.End != "" {
							e := money.Parse(t.End)
							end = &e
						}
						if err := it.insert(ctx, tx, money.Parse(t.Start), end, money.Parse(p.money(t.Unit)), money.Parse(p.money(t.Flat))); err != nil {
							return err
						}
						texts = append(texts, costText(p, t.Unit, t.Flat, sp.Unit))
					}
					it.sortTiers()
					note.Price = strings.Join(uniqueStrings(texts), "、")
				}
				s.priced = append(s.priced, note)
			}
			s.total++
			s.checkCost(p, sp, loc, fs)
		}
	}
	for _, k := range freeOrder {
		s.warns = append(s.warns, fmt.Sprintf("「%s」%s 在方案%s里没有配价，现在按 0 元卖，上游是收钱的。特意免费就不用管；不是的话请到计价页给这一段补上价",
			k.spec, k.rng, strings.Join(uniqueStrings(free[k]), "、")))
	}
	for _, sp := range s.specs {
		if plans := noRead[sp.Name]; len(plans) > 0 {
			s.warns = append(s.warns, fmt.Sprintf("「%s」是上游新增的，这类商品读不到上游的价，方案%s里还没有它的计价项：客户怎么选都不另收钱，要收钱请到计价页加上",
				sp.Name, strings.Join(uniqueStrings(plans), "、")))
			delete(noRead, sp.Name)
		}
	}
	for _, name := range unsetOrder {
		s.warns = append(s.warns, fmt.Sprintf("方案%s没有给「%s」配计价项，客户怎么选都不另收钱，同步没有替你加；要收钱请到计价页加上", strings.Join(unset[name], "、"), name))
	}
	for _, k := range order {
		what := "「" + k.spec + "」"
		if k.rng != "" {
			what += k.rng
		}
		s.warns = append(s.warns, fmt.Sprintf("%s在方案%s里没有配置价格，会按 0 元或低一档算（没有命中任何档位的，客户新购会被拒），请到计价页补上",
			what, strings.Join(uniqueStrings(unpriced[k]), "、")))
	}
	return nil
}

// costsMoney 上游对这一段收不收钱；这个周期上游没有价时看别的周期，哪个周期收都算收。
func (s *customPriceSync) costsMoney(fs *FollowSpec, cycleNo int32, g priceGap) bool {
	cycles := []int32{cycleNo}
	if cycleNo == 0 && s.fp != nil {
		cycles = cycles[:0]
		for _, cy := range s.fp.Cycles {
			cycles = append(cycles, cy.Cycle)
		}
	}
	for _, no := range cycles {
		for _, t := range costRange(fs, no, g.lo, g.hi) {
			if !money.Parse(t.Unit).IsZero() || !money.Parse(t.Flat).IsZero() {
				return true
			}
		}
	}
	return false
}

func withoutOptions(in []FollowOption, dropped map[string]bool) []FollowOption {
	if len(dropped) == 0 {
		return in
	}
	out := make([]FollowOption, 0, len(in))
	for _, o := range in {
		if !dropped[o.Value] {
			out = append(out, o)
		}
	}
	return out
}

// nextValue 比 v 大的下一个档位（同步前后的都算）：新档位的阶梯写到它为止。没有更大的返回 nil。
func nextValue(v decimal.Decimal, sp plugin.ProductSpec, loc *localSpec) *decimal.Decimal {
	var out *decimal.Decimal
	try := func(s string) {
		if d, ok := numOption(s); ok && d.GreaterThan(v) && (out == nil || d.LessThan(*out)) {
			out = &d
		}
	}
	for _, o := range sp.Options {
		try(o.Value)
	}
	if loc != nil {
		for s := range loc.values {
			try(s)
		}
	}
	return out
}

func (it *planItem) insert(ctx context.Context, tx pgx.Tx, start decimal.Decimal, end *decimal.Decimal, unit, flat decimal.Decimal) error {
	t := planTier{start: start, end: end, unit: unit, flat: flat}
	var e any
	if end != nil {
		e = end.String()
	}
	if err := tx.QueryRow(ctx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, it.id, start.String(), e, unit.String(), flat.String()).Scan(&t.id); err != nil {
		return err
	}
	it.tiers = append(it.tiers, t)
	return nil
}

// cutTier 把一条阶梯收到 end 为止。
func (it *planItem) cutTier(ctx context.Context, tx pgx.Tx, id int64, end decimal.Decimal) error {
	for i := range it.tiers {
		if it.tiers[i].id == id {
			return setTierEnd(ctx, tx, &it.tiers[i], &end)
		}
	}
	return nil
}

// insertOption 给下拉的新档位 v 加一档 [v, next)。它现在落在低一档的固定价里时先把那一段切开：
// 前半截还是原来的价，next 之后（那里有老档位的话）也还是原来的价。
func (it *planItem) insertOption(ctx context.Context, tx pgx.Tx, v decimal.Decimal, next *decimal.Decimal, unit, flat decimal.Decimal) error {
	if v.IsZero() && it.minQty > 0 {
		// 「0」档原来没有：不放开的话引擎把 0 抬成最小数量，「不加」会按最小那一档收
		if _, err := tx.Exec(ctx, `UPDATE pricing_items SET min_quantity = 0, updated_at = NOW() WHERE id = $1`, it.id); err != nil {
			return err
		}
		it.minQty = 0
	}
	end := next
	if t := it.hit(v); t != nil {
		if t.start.Equal(v) {
			return nil // 已经有从它起的一档
		}
		oldEnd, oldUnit, oldFlat := t.end, t.unit, t.flat
		if _, err := tx.Exec(ctx, `UPDATE pricing_tiers SET tier_end = $2 WHERE id = $1`, t.id, v.String()); err != nil {
			return err
		}
		cut := v
		t.end = &cut
		if next != nil && (oldEnd == nil || next.LessThan(*oldEnd)) {
			if err := it.insert(ctx, tx, *next, oldEnd, oldUnit, oldFlat); err != nil {
				return err
			}
		} else {
			end = oldEnd
		}
	} else {
		for i := range it.tiers {
			if s := it.tiers[i].start; s.GreaterThan(v) && (end == nil || s.LessThan(*end)) {
				end = &s
			}
		}
	}
	if err := it.insert(ctx, tx, v, end, unit, flat); err != nil {
		return err
	}
	it.sortTiers()
	return nil
}

// flatItem 方案没有这一项的计价项（怎么选都不另收钱），上游新增的部分却要钱：建一条计价项，
// 原来能选的写成 0 元一档（价不变），新增的由调用方补上去。上游对新增的部分也不收钱时返回 nil，不建。
func (p *pricePlan) flatItem(ctx context.Context, tx pgx.Tx, sp plugin.ProductSpec, fs *FollowSpec, loc *localSpec, todo []priceGap, sort int) (*planItem, error) {
	free := true
	for _, g := range todo {
		if g.option {
			unit, flat, _ := costAt(fs, p.cycleNo, g.value, g.lo)
			free = free && money.Parse(unit).IsZero() && money.Parse(flat).IsZero()
			continue
		}
		for _, t := range costRange(fs, p.cycleNo, g.lo, g.hi) {
			free = free && money.Parse(t.Unit).IsZero() && money.Parse(t.Flat).IsZero()
		}
	}
	if free {
		return nil, nil
	}
	it := &planItem{name: sp.Name, ptype: "tiered", tiered: true, tagged: true, minQty: followMinQuantity(*fs)}
	if err := tx.QueryRow(ctx, `INSERT INTO pricing_items
		(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
		VALUES ($1, $2, $3, 'tiered', '0', '0', $4, $5, $6, '{"source":"upstream"}'::jsonb) RETURNING id`,
		p.id, sp.Code, sp.Name, it.minQty, zeronull.Text(sp.Unit), sort).Scan(&it.id); err != nil {
		return nil, err
	}
	p.items[sp.Code] = it
	if sp.Type == "number" {
		start := decimal.Zero
		if loc.min != nil {
			start = *loc.min
		}
		var end *decimal.Decimal
		if loc.max != nil {
			e := loc.max.Add(decimal.NewFromInt(1))
			end = &e
		}
		return it, it.insert(ctx, tx, start, end, decimal.Zero, decimal.Zero)
	}
	var old []decimal.Decimal
	for v := range loc.values {
		if d, ok := numOption(v); ok {
			old = append(old, d)
		}
	}
	if len(old) == 0 {
		return it, nil
	}
	start := old[0]
	for _, d := range old {
		if d.LessThan(start) {
			start = d
		}
	}
	return it, it.insert(ctx, tx, start, nil, decimal.Zero, decimal.Zero)
}

// ---- 给运营看的话 ----

func uniqueHoldPlans(in []SpecHoldPlan) []SpecHoldPlan {
	seen := map[int64]bool{}
	var out []SpecHoldPlan
	for _, p := range in {
		if !seen[p.PlanID] {
			seen[p.PlanID] = true
			out = append(out, p)
		}
	}
	return out
}

func holdPlansText(ps []SpecHoldPlan) string {
	parts := make([]string, 0, len(ps))
	for _, p := range ps {
		name := (&pricePlan{name: p.PlanName, cycle: cycleKeyOf(p.CycleName)}).label()
		parts = append(parts, name+"，"+p.Reason)
	}
	return strings.Join(parts, "；")
}

func cycleKeyOf(cycleName string) string {
	for no, n := range localCycleNames {
		if n == cycleName {
			return localCycleKeys[no]
		}
	}
	return ""
}

// holdAdvice 先没放开的怎么办。
func holdAdvice(retry bool, todo string) string {
	if retry {
		return "处理好以后再同步一次，就会按上游成本价补上"
	}
	return "请到计价页" + todo + "，或停用这个方案，再同步一次"
}

// holdValues 补价时「起始数量」「结束数量」各填多少。
func holdValues(h SpecHold) string {
	end := "留空"
	if h.ValueEnd != "" {
		end = "填 " + h.ValueEnd
	}
	return "起始数量填 " + h.Value + "、结束数量" + end
}

// heldMessages 没放开的：没读到价的合成一句（一次可能扣下几十个镜像），其余一处一句。
func (s *customPriceSync) heldMessages() []string {
	var out []string
	var names []string
	at := map[string]int{}
	var ranges [][]string
	for _, h := range s.held {
		if h.Retry {
			i, ok := at[h.SpecName]
			if !ok {
				i = len(names)
				at[h.SpecName] = i
				names, ranges = append(names, h.SpecName), append(ranges, nil)
			}
			if h.Range != "" {
				ranges[i] = append(ranges[i], h.Range)
			}
			continue
		}
		what, todo := "上游新增的「"+h.SpecName+"」", "给这个方案加上这一项的价"
		if h.Range != "" {
			what, todo = "「"+h.SpecName+"」新增的 "+h.Range+" ", "给这个方案的「"+h.SpecName+"」加一档"
			if h.Value != "" {
				todo += "（" + holdValues(h) + "）"
			}
		}
		out = append(out, fmt.Sprintf("%s先没放开（放开就会按 0 元或低一档卖），有方案定不了它的价：%s。%s", what, holdPlansText(h.Plans), holdAdvice(false, todo)))
	}
	if len(names) > 0 {
		for i := range names {
			names[i] = "「" + names[i] + "」" + strings.Join(ranges[i], "、")
		}
		out = append(out, fmt.Sprintf("这次没读到上游的价（%s），本地没有的先没放开：%s。%s。已经在卖的不受影响",
			s.unreadWhy, strings.Join(names, "；"), holdAdvice(true, "")))
	}
	return out
}

// duplicateMessages 写重了的价。
func (s *customPriceSync) duplicateMessages() []string {
	var out []string
	for _, d := range s.dups {
		what := "「" + d.SpecName + "」"
		if d.Range != "" {
			what += d.Range + " "
		}
		plan := (&pricePlan{name: d.PlanName, cycle: cycleKeyOf(d.CycleName)}).label()
		removed := strings.Join(d.Removed, "；")
		switch {
		case !d.Resolved:
			out = append(out, fmt.Sprintf("%s在方案%s里写了不止一条价，分不出哪条是你定的，没有动：现在按 %s 卖，另外还有 %s。请到计价页留一条、删掉多余的", what, plan, d.Kept, removed))
		case removed == "":
			out = append(out, fmt.Sprintf("%s在方案%s里写重了，几条一样，已合成一条，价没变", what, plan))
		default:
			out = append(out, fmt.Sprintf("%s在方案%s里写重了，已合成一条：留下你改过的 %s，删掉 %s。请到计价页核对", what, plan, d.Kept, removed))
		}
	}
	return out
}

// messages 把点名写成提示（结构化的在 priced / held / below / dups 里，老版本页面只认提示）。
// 先说没放开的、写重了的、低于成本的，再说补了价的。
func (s *customPriceSync) messages() []string {
	out := append(s.heldMessages(), s.duplicateMessages()...)
	for _, b := range s.below {
		out = append(out, fmt.Sprintf("「%s」%s 是这次放开的，在方案%s里按你写的价卖低于上游成本：选 %s 收 %s，成本 %s。价没有替你改，请到计价页核对",
			b.SpecName, b.Range, (&pricePlan{name: b.PlanName, cycle: cycleKeyOf(b.CycleName)}).label(), b.Quantity, b.Price, b.Cost))
	}
	if len(s.local) == 0 {
		return append(out, s.warns...) // 第一次同步，全都是新的，不用一条条点名
	}
	type key struct{ kind, spec, rng string }
	var order []key
	where := map[key][]string{}
	for _, n := range s.priced {
		k := key{n.Kind, n.SpecName, n.Range}
		name := (&pricePlan{name: n.PlanName, cycle: cycleKeyOf(n.CycleName)}).label()
		if n.Kind == priceNotePlanEmpty {
			k = key{n.Kind, "", ""}
		} else if n.OldPrice != "" {
			name += "（原来的价：" + n.OldPrice + "）"
		} else if n.Price != "" {
			name += " " + n.Price
		}
		if where[k] == nil {
			order = append(order, k)
		}
		where[k] = append(where[k], name)
	}
	for _, k := range order {
		plans := strings.Join(uniqueStrings(where[k]), "、")
		switch k.kind {
		case priceNoteNewOption:
			out = append(out, fmt.Sprintf("「%s」%s 是上游新增的，已按上游成本价写进方案%s，请到计价页改成你的售价", k.spec, k.rng, plans))
		case priceNoteRange:
			out = append(out, fmt.Sprintf("「%s」%s 是上游放大出来的范围，已按上游成本价写进方案%s，请到计价页改成你的售价", k.spec, k.rng, plans))
		case priceNoteNewSpec:
			out = append(out, fmt.Sprintf("「%s」已按上游成本价写进方案%s，请到计价页改成你的售价", k.spec, plans))
		case priceNotePlanEmpty:
			out = append(out, fmt.Sprintf("方案%s原来一条计价项都没有，已按上游成本价整套生成，请到计价页改成你的售价", plans))
		case priceNoteRewritten:
			out = append(out, fmt.Sprintf("「%s」原来的价是旧版插件按旧规格写的，和现在的规格对不上，已在方案%s里整项按上游成本价重写。你在这一项上改过的售价没有保留，请照括号里原来的价到计价页核对", k.spec, plans))
		}
	}
	return append(out, s.warns...)
}
