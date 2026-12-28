package product_service

// 自定价商品同步规格时，动手补价之前先把方案里现有的价理一遍（补价本身在 custom_price_fill.go）：
//
//   - 写重了的收成一条：以前两次同步撞在一起会把同一项、同一档写两遍，站长改的那条可能不是引擎用的那条；
//   - 站长照提示给新档位配了价、前一段却还盖着它的，把前一段收到它为止；
//   - 不封顶的阶梯（魔方 V10 的最后一段）遇上上限放大：多出来的数量不能不看成本就按老价卖。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// SpecPriceDuplicate 方案里同一项（同一档）写了不止一条价。
type SpecPriceDuplicate struct {
	PlanID    int64  `json:"plan_id"`
	PlanName  string `json:"plan_name"`
	CycleName string `json:"cycle_name"`
	SpecCode  string `json:"spec_code"`
	SpecName  string `json:"spec_name"`
	// Range 写重的是哪一档；空 = 整个规格写了几条
	Range string `json:"range,omitempty"`
	// Resolved 已收成一条；false = 分不出哪条是站长定的，一条没动，要站长到计价页删掉多余的
	Resolved bool `json:"resolved"`
	// Kept 留下的价（没收的是现在正在用的）；Removed 删掉的价（没收的是另外几条的）。几条一样时 Removed 为空
	Kept    string   `json:"kept"`
	Removed []string `json:"removed,omitempty"`
}

// SpecBelowCost 这次放开的档位 / 数量落在站长自己写的价里，按它卖低于上游成本。价没有替站长改，只点名。
type SpecBelowCost struct {
	PlanID    int64  `json:"plan_id"`
	PlanName  string `json:"plan_name"`
	CycleName string `json:"cycle_name"`
	SpecCode  string `json:"spec_code"`
	SpecName  string `json:"spec_name"`
	Range     string `json:"range"`
	// Quantity 举一个低于成本的数量，Price / Cost 是它这一项的售价和成本（方案的币种）
	Quantity string `json:"quantity"`
	Price    string `json:"price"`
	Cost     string `json:"cost"`
}

// lockProductForSync 同步规格、跟随价的事务第一句：锁住商品这一行，两次同步一个写完另一个才读本地的规格和方案，
// 不然两边都看到「没有」、各写一份。返回锁到以后的 extra。
// NO KEY：下单这类只引用商品的外键锁不受影响，照常进行。
func lockProductForSync(ctx context.Context, tx pgx.Tx, productID int64) (map[string]any, error) {
	extra := map[string]any{}
	err := tx.QueryRow(ctx, `SELECT COALESCE(extra, '{}'::jsonb) FROM products WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`, productID).Scan(&extra)
	if err == pgx.ErrNoRows {
		return nil, fmt.Errorf("商品不存在")
	}
	return extra, err
}

// itemMeta 自动写的计价项在 metadata 里记下的上游原价（上游的币种，见 insertFollowItems）。
type itemMeta struct {
	Options    map[string]string `json:"upstream"`
	StdOptions map[string]string `json:"upstream_std"`
	Tiers      []FollowTier      `json:"upstream_tiers"`
	StdTiers   []FollowTier      `json:"upstream_std_tiers"`
	Unit       string            `json:"upstream_unit_price"`
	StdUnit    string            `json:"upstream_std_unit_price"`
}

// at 记下的原价里取值 v 的那一份；成本价、标准价两套都给。
func (m itemMeta) at(v decimal.Decimal) (out []FollowTier) {
	for _, opts := range []map[string]string{m.Options, m.StdOptions} {
		if p, ok := opts[v.String()]; ok {
			out = append(out, FollowTier{Unit: "0", Flat: p})
		}
	}
	for _, ts := range [][]FollowTier{m.Tiers, m.StdTiers} {
		for _, t := range ts {
			if !v.LessThan(money.Parse(t.Start)) && (t.End == "" || v.LessThan(money.Parse(t.End))) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

func followItemID(items []*planItem) []int64 {
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.id)
	}
	return ids
}

// samePrice 上游价（本位币）按方案币种落库以后是不是就是这个价。落库单价 4 位、固定费 2 位。
func samePrice(p *pricePlan, unit, flat string, u, f decimal.Decimal) bool {
	return money.Parse(p.money(unit)).Round(4).Equal(u.Round(4)) && money.Parse(p.money(flat)).Round(2).Equal(f.Round(2))
}

// autoTier 这一档还是同步自动写的价：和上游现在的成本价一样，或者和写进去时记下的原价一样。
func (s *customPriceSync) autoTier(p *pricePlan, it *planItem, fs *FollowSpec, t planTier) bool {
	if u, f, ok := costAt(fs, p.cycleNo, t.start.String(), t.start); ok && samePrice(p, u, f, t.unit, t.flat) {
		return true
	}
	if s.conv == nil {
		return false
	}
	for _, m := range it.meta.at(t.start) {
		for _, mk := range s.markups {
			if samePrice(p, mk.Component(s.conv(m.Unit), 4), mk.Component(s.conv(m.Flat), 2), t.unit, t.flat) {
				return true
			}
		}
	}
	return false
}

// autoItem 整项都还是同步自动写的价，站长没改过。
func (s *customPriceSync) autoItem(p *pricePlan, it *planItem, fs *FollowSpec) bool {
	if !it.setup.IsZero() || it.maxQty > 0 {
		return false
	}
	if it.ptype == "per_unit" {
		if fs != nil && fs.PerUnit {
			if u, ok := fs.UnitPrices[strconv.Itoa(int(p.cycleNo))]; ok && samePrice(p, u, "0", it.unit, decimal.Zero) {
				return true
			}
		}
		for _, raw := range []string{it.meta.Unit, it.meta.StdUnit} {
			if raw == "" || s.conv == nil {
				continue
			}
			for _, mk := range s.markups {
				if samePrice(p, mk.Component(s.conv(raw), 4), "0", it.unit, decimal.Zero) {
					return true
				}
			}
		}
		return false
	}
	if !it.tiered || !it.unit.IsZero() || len(it.tiers) == 0 {
		return false
	}
	for _, t := range it.tiers {
		if !s.autoTier(p, it, fs, t) {
			return false
		}
	}
	return true
}

// ---- 提示里怎么写一项的价 ----

// tierLabel 一档在提示里怎么叫：下拉用档位的名字，数量写成范围。
func (s *customPriceSync) tierLabel(code string, t planTier) string {
	loc := s.local[code]
	unit := ""
	for _, sp := range s.specs {
		if sp.Code != code {
			continue
		}
		unit = sp.Unit
		if loc == nil && sp.Type != "number" {
			for _, o := range sp.Options {
				if v, ok := numOption(o.Value); ok && v.Equal(t.start) && o.Label != "" {
					return o.Label
				}
			}
			return "取值 " + t.start.String()
		}
	}
	if loc != nil {
		unit = loc.unit
		if !loc.number {
			for v, label := range loc.labels {
				if d, ok := numOption(v); ok && d.Equal(t.start) && label != "" {
					return label
				}
			}
			return "取值 " + t.start.String()
		}
	}
	return rangeLabel(t.start, t.end, unit)
}

func (s *customPriceSync) unitName(code string) string {
	if loc := s.local[code]; loc != nil {
		return loc.unit
	}
	for _, sp := range s.specs {
		if sp.Code == code {
			return sp.Unit
		}
	}
	return ""
}

func sameTier(a, b planTier) bool {
	return a.start.Equal(b.start) && a.unit.Equal(b.unit) && a.flat.Equal(b.flat) &&
		(a.end == nil) == (b.end == nil) && (a.end == nil || a.end.Equal(*b.end))
}

// itemText 一项的价一档一档写出来：「2核 25.00、4核 60.00」。给了 other 时只写和它不一样的几档。
func (s *customPriceSync) itemText(p *pricePlan, code string, it, other *planItem) string {
	unit := s.unitName(code)
	var parts []string
	switch it.ptype {
	case "tiered":
		for _, t := range it.tiers {
			same := false
			if other != nil {
				for _, o := range other.tiers {
					same = same || sameTier(t, o)
				}
			}
			if !same {
				parts = append(parts, s.tierLabel(code, t)+" "+priceText(p, t.unit, t.flat, unit))
			}
		}
		if !it.unit.IsZero() {
			parts = append(parts, "其余 "+priceText(p, it.unit, decimal.Zero, unit))
		}
	case "fixed":
		parts = append(parts, "固定 "+priceText(p, decimal.Zero, it.unit, unit))
	default:
		parts = append(parts, priceText(p, it.unit, decimal.Zero, unit))
	}
	if !it.setup.IsZero() {
		parts = append(parts, "开通费 "+priceText(p, decimal.Zero, it.setup, unit))
	}
	if len(parts) == 0 {
		if other != nil {
			return s.itemText(p, code, it, nil)
		}
		return "没有价"
	}
	return strings.Join(parts, "、")
}

// ---- 写重了的 ----

func (it *planItem) sameAs(o *planItem) bool {
	if it.ptype != o.ptype || !it.unit.Equal(o.unit) || !it.setup.Equal(o.setup) || it.minQty != o.minQty || it.maxQty != o.maxQty || len(it.tiers) != len(o.tiers) {
		return false
	}
	for i := range it.tiers {
		if !sameTier(it.tiers[i], o.tiers[i]) {
			return false
		}
	}
	return true
}

// mergeDuplicates 把写重了的价收成一条。几条一样的留引擎正在用的那条；不一样的，恰好只有一种价是站长改过的就留它；
// 分不出来的（都改过、都没改过、这次没读到价比不了）一条不动，点名让站长自己删。
func (s *customPriceSync) mergeDuplicates(ctx context.Context, tx pgx.Tx) error {
	known := map[string]string{}
	for _, sp := range s.specs {
		known[sp.Code] = sp.Name
	}
	for _, p := range s.plans {
		codes := make([]string, 0, len(p.items))
		for code, it := range p.items {
			if _, ok := known[code]; ok || s.local[code] != nil {
				codes = append(codes, code)
				if known[code] == "" {
					known[code] = it.name
				}
			}
		}
		sort.Strings(codes)
		for _, code := range codes {
			note := SpecPriceDuplicate{PlanID: p.id, PlanName: p.name, CycleName: p.cycleName(), SpecCode: code, SpecName: known[code]}
			if err := s.mergeItems(ctx, tx, p, code, note); err != nil {
				return err
			}
			if err := s.mergeTiers(ctx, tx, p, code, note); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *customPriceSync) mergeItems(ctx context.Context, tx pgx.Tx, p *pricePlan, code string, note SpecPriceDuplicate) error {
	all := p.dups[code]
	if len(all) < 2 {
		return nil
	}
	fs, using := s.followSpec(code), p.items[code]
	// 不一样的价各取一条（同价的取引擎排在后面、正在用的那条）
	var kinds []*planItem
	for i := len(all) - 1; i >= 0; i-- {
		dup := false
		for _, k := range kinds {
			dup = dup || k.sameAs(all[i])
		}
		if !dup {
			kinds = append(kinds, all[i])
		}
	}
	keep := using
	if len(kinds) > 1 {
		keep = nil
		n := 0
		for _, k := range kinds {
			if !s.autoItem(p, k, fs) {
				keep, n = k, n+1
			}
		}
		if n != 1 {
			note.Kept = s.itemText(p, code, using, kinds[1])
			for _, k := range kinds[1:] {
				note.Removed = append(note.Removed, s.itemText(p, code, k, using))
			}
			s.dups = append(s.dups, note)
			return nil
		}
		for _, k := range kinds {
			if k != keep {
				note.Kept = s.itemText(p, code, keep, k)
				note.Removed = append(note.Removed, s.itemText(p, code, k, keep))
			}
		}
	} else {
		note.Kept = s.itemText(p, code, keep, nil)
	}
	var gone []*planItem
	for _, it := range all {
		if it != keep {
			gone = append(gone, it)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM pricing_items WHERE id = ANY($1)`, followItemID(gone)); err != nil {
		return err
	}
	p.items[code] = keep
	delete(p.dups, code)
	if keep != using {
		// 后来的同步只把新档位补进引擎正在用的那条：留下的这条没有的，从那条搬过来，不然新档位会落回低一档的价
		if err := s.adoptTiers(ctx, tx, code, keep, using); err != nil {
			return err
		}
	}
	note.Resolved = true
	s.dups = append(s.dups, note)
	return nil
}

// adoptTiers 把 from 里有、it 里没有的档位搬进 it（it 已有的价不动）。
func (s *customPriceSync) adoptTiers(ctx context.Context, tx pgx.Tx, code string, it, from *planItem) error {
	if !it.tiered || it.covered() || !from.tiered {
		return nil
	}
	loc := s.local[code]
	sel := loc != nil && !loc.number
	for i := len(from.tiers) - 1; i >= 0; i-- {
		t := from.tiers[i]
		if it.startsAt(t.start) || (!sel && it.hit(t.start) != nil) {
			continue
		}
		if sel {
			if h := it.hit(t.start); h != nil && !h.unit.IsZero() {
				continue // 站长在这一段写的是单价公式，这个档位也按它算；插进去就把公式切碎了
			}
			if err := it.insertOption(ctx, tx, t.start, nextValue(t.start, plugin.ProductSpec{}, loc), t.unit, t.flat); err != nil {
				return err
			}
			continue
		}
		end := t.end
		for j := range it.tiers {
			if st := it.tiers[j].start; st.GreaterThan(t.start) && (end == nil || st.LessThan(*end)) {
				end = &st
			}
		}
		if err := it.insert(ctx, tx, t.start, end, t.unit, t.flat); err != nil {
			return err
		}
		it.sortTiers()
	}
	return nil
}

// mergeTiers 同一项里同一个起点写了几档的，收成一档。
func (s *customPriceSync) mergeTiers(ctx context.Context, tx pgx.Tx, p *pricePlan, code string, note SpecPriceDuplicate) error {
	it, fs := p.items[code], s.followSpec(code)
	unit := s.unitName(code)
	kept := make([]planTier, 0, len(it.tiers))
	for i := 0; i < len(it.tiers); {
		j := i + 1
		for j < len(it.tiers) && it.tiers[j].start.Equal(it.tiers[i].start) {
			j++
		}
		group := it.tiers[i:j] // 起点相同的，引擎用第一条
		i = j
		if len(group) == 1 {
			kept = append(kept, group[0])
			continue
		}
		var kinds []planTier // 不一样的价各一条
		end := group[0].end
		for _, t := range group {
			dup := false
			for _, k := range kinds {
				dup = dup || (k.unit.Equal(t.unit) && k.flat.Equal(t.flat))
			}
			if !dup {
				kinds = append(kinds, t)
			}
			if end != nil && (t.end == nil || t.end.GreaterThan(*end)) {
				end = t.end
			}
		}
		keep, n := kinds[0], 1
		if len(kinds) > 1 {
			n = 0
			for _, k := range kinds {
				if !s.autoTier(p, it, fs, k) {
					keep, n = k, n+1
				}
			}
			if n != 1 {
				keep = kinds[0]
			}
		}
		d := note
		d.Resolved, d.Range, d.Kept = n == 1, s.tierLabel(code, keep), priceText(p, keep.unit, keep.flat, unit)
		for _, k := range kinds {
			if k.id != keep.id {
				d.Removed = append(d.Removed, priceText(p, k.unit, k.flat, unit))
			}
		}
		s.dups = append(s.dups, d)
		if !d.Resolved {
			kept = append(kept, group...)
			continue
		}
		var gone []int64
		for _, t := range group {
			if t.id != keep.id {
				gone = append(gone, t.id)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pricing_tiers WHERE id = ANY($1)`, gone); err != nil {
			return err
		}
		if err := setTierEnd(ctx, tx, &keep, end); err != nil {
			return err
		}
		kept = append(kept, keep)
	}
	it.tiers = kept
	return nil
}

func setTierEnd(ctx context.Context, tx pgx.Tx, t *planTier, end *decimal.Decimal) error {
	if (t.end == nil) == (end == nil) && (end == nil || t.end.Equal(*end)) {
		return nil
	}
	var v any
	if end != nil {
		v = end.String()
	}
	t.end = end
	_, err := tx.Exec(ctx, `UPDATE pricing_tiers SET tier_end = $2 WHERE id = $1`, t.id, v)
	return err
}

// ---- 站长照提示补的价被前一段盖住 ----

// uncover 站长给还没放开的档位、数量段配了自己的一段，前一段的「结束数量」却没跟着改（计价页上老档位那一行改不了）：
// 引擎按起点从小到大取第一段，放开以后还会按前一段卖。把前一段收到它为止。
// 只动还没放开的取值，已经在卖的价不变：前一段原来还管着更大的老档位的，那一截接着按原价。
func (s *customPriceSync) uncover(ctx context.Context, tx pgx.Tx) error {
	for _, sp := range s.specs {
		loc := s.before(sp)
		if loc == nil {
			continue
		}
		fresh := map[string]bool{}
		for _, o := range sp.Options {
			if v, ok := numOption(o.Value); ok && !loc.has(o.Value, v) {
				fresh[v.String()] = true
			}
		}
		for _, p := range s.plans {
			it := p.items[sp.Code]
			if it == nil || !it.tiered || len(p.dups[sp.Code]) > 1 {
				continue
			}
			var starts []decimal.Decimal
			for _, t := range it.tiers {
				if sp.Type == "number" {
					if loc.number && loc.max != nil && t.start.GreaterThan(*loc.max) {
						starts = append(starts, t.start)
					}
				} else if fresh[t.start.String()] {
					starts = append(starts, t.start)
				}
			}
			for i := len(starts) - 1; i >= 0; i-- {
				if err := it.uncoverAt(ctx, tx, starts[i], sp, loc); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (it *planItem) uncoverAt(ctx context.Context, tx pgx.Tx, v decimal.Decimal, sp plugin.ProductSpec, loc *localSpec) error {
	var next *decimal.Decimal
	if sp.Type != "number" {
		next = nextValue(v, sp, loc)
	}
	moved := false
	for {
		t := it.hit(v)
		if t == nil || !t.start.LessThan(v) {
			break
		}
		oldEnd, unit, flat := t.end, t.unit, t.flat
		cut := v
		if err := setTierEnd(ctx, tx, t, &cut); err != nil {
			return err
		}
		if !moved && next != nil && !it.startsAt(*next) && (oldEnd == nil || next.LessThan(*oldEnd)) {
			if err := it.insert(ctx, tx, *next, oldEnd, unit, flat); err != nil {
				return err
			}
			it.sortTiers()
		}
		moved = true
	}
	if !moved || next == nil {
		return nil
	}
	for i := range it.tiers {
		if t := &it.tiers[i]; t.start.Equal(v) && (t.end == nil || t.end.GreaterThan(*next)) {
			return setTierEnd(ctx, tx, t, next)
		}
	}
	return nil
}

// ---- 和成本比 ----

// charge 数量 q 按这一项收多少（和计价引擎同一口径）；没配到价返回 false。
func (it *planItem) charge(q decimal.Decimal) (decimal.Decimal, bool) {
	switch {
	case it.ptype == "fixed":
		return it.unit, true
	case it.tiered:
		if t := it.hit(q); t != nil {
			return t.unit.Mul(q).Add(t.flat), true
		}
		return it.unit.Mul(q), !it.unit.IsZero()
	}
	return it.unit.Mul(q), true
}

// firstBelow 数量段 [lo, hi) 里按现在的价卖低于成本的一个数量（各段都是「单价×数量+固定费」，只看每段两头就够）。
func (p *pricePlan) firstBelow(it *planItem, cost []FollowTier, lo decimal.Decimal, hi *decimal.Decimal) (q, price, want decimal.Decimal, found bool) {
	one := decimal.NewFromInt(1)
	last := lo.Add(decimal.NewFromInt(1000000)) // 不封顶的看到这么大为止
	if hi != nil {
		last = hi.Sub(one)
	}
	points := []decimal.Decimal{lo, last}
	add := func(d decimal.Decimal) { points = append(points, d.Sub(one), d) }
	for _, t := range it.tiers {
		add(t.start)
		if t.end != nil {
			add(*t.end)
		}
	}
	for _, c := range cost {
		add(money.Parse(c.Start))
	}
	sort.Slice(points, func(i, j int) bool { return points[i].LessThan(points[j]) })
	for _, q := range points {
		if q.LessThan(lo) || q.GreaterThan(last) {
			continue
		}
		price, ok := it.charge(q)
		if !ok {
			continue
		}
		for _, c := range cost {
			if q.LessThan(money.Parse(c.Start)) || (c.End != "" && !q.LessThan(money.Parse(c.End))) {
				continue
			}
			want := money.Parse(p.money(c.Unit)).Round(4).Mul(q).Add(money.Parse(p.money(c.Flat)).Round(2))
			if want.Sub(price).GreaterThan(decimal.New(1, -2)) { // 差一分以内是折算的零头
				return q, price, want, true
			}
		}
	}
	return q, price, want, false
}

// gaps 规格 sp 在方案里缺价的地方：gapsOf 的那些，加上「放大出来的数量落在不封顶的老阶梯里、按它卖不够本」的一段。
func (s *customPriceSync) gaps(p *pricePlan, sp plugin.ProductSpec, loc *localSpec, fs *FollowSpec) []priceGap {
	it := p.items[sp.Code]
	return append(gapsOf(it, sp, loc), s.grown(p, it, sp, loc, fs)...)
}

// grown 上限放大出来的数量正好落在一条老阶梯里：魔方 V10 的最后一段没有上界，不补价也有价，但那是原来的数量的价。
// 自动写的、不封顶的固定费，拿成本比，不够本（或者没有成本可比）的切出来补价。
// 站长自己写的单价是他的公式，不切，低于成本的由 checkCost 点名。
func (s *customPriceSync) grown(p *pricePlan, it *planItem, sp plugin.ProductSpec, loc *localSpec, fs *FollowSpec) []priceGap {
	if it == nil || it.covered() || sp.Type != "number" || loc == nil || !loc.number || loc.max == nil {
		return nil
	}
	edge := loc.max.Add(decimal.NewFromInt(1))
	_, hi := numberSpan(sp)
	if hi != nil && !edge.LessThan(*hi) {
		return nil
	}
	t := it.hit(edge)
	if t == nil || !t.start.LessThan(edge) || (!s.autoTier(p, it, fs, *t) && !(t.unit.IsZero() && t.end == nil)) {
		return nil
	}
	if fs != nil && !fs.Priced && !fs.NeedsManualPrice {
		return nil // 上游这一项不收钱
	}
	if t.end != nil && (hi == nil || t.end.LessThan(*hi)) {
		hi = t.end
	}
	if cost := costRange(fs, p.cycleNo, edge, hi); cost != nil {
		if _, _, _, below := p.firstBelow(it, cost, edge, hi); !below {
			return nil
		}
	}
	return []priceGap{{lo: edge, hi: hi, label: rangeLabel(edge, hi, sp.Unit), fresh: true, upper: true, cut: t.id}}
}

// checkCost 这次放开的档位、数量里，落在站长自己的价里又低于成本的，点名。只看新放开的，不每次同步都念一遍。
func (s *customPriceSync) checkCost(p *pricePlan, sp plugin.ProductSpec, loc *localSpec, fs *FollowSpec) {
	it := p.items[sp.Code]
	if it == nil || loc == nil || !p.enabled || p.skip != "" {
		return
	}
	add := func(rng string, q, price, cost decimal.Decimal) {
		s.below = append(s.below, SpecBelowCost{PlanID: p.id, PlanName: p.name, CycleName: p.cycleName(), SpecCode: sp.Code, SpecName: sp.Name,
			Range: rng, Quantity: q.String(), Price: priceText(p, decimal.Zero, price, ""), Cost: priceText(p, decimal.Zero, cost, "")})
	}
	if sp.Type != "number" {
		for _, o := range sp.Options {
			v, ok := numOption(o.Value)
			if !ok || loc.has(o.Value, v) {
				continue
			}
			unit, flat, ok := costAt(fs, p.cycleNo, o.Value, v)
			if !ok {
				continue
			}
			if q, price, cost, below := p.firstBelow(it, []FollowTier{{Start: v.String(), Unit: unit, Flat: flat}}, v, ptr(v.Add(decimal.NewFromInt(1)))); below {
				label := o.Label
				if label == "" {
					label = o.Value
				}
				add(label, q, price, cost)
			}
		}
		return
	}
	if !loc.number {
		return
	}
	lo, hi := numberSpan(sp)
	check := func(lo decimal.Decimal, hi *decimal.Decimal) {
		if hi != nil && !lo.LessThan(*hi) {
			return
		}
		cost := costRange(fs, p.cycleNo, lo, hi)
		if cost == nil {
			return
		}
		if q, price, want, below := p.firstBelow(it, cost, lo, hi); below {
			add(rangeLabel(lo, hi, sp.Unit), q, price, want)
		}
	}
	if loc.min != nil && loc.min.IsPositive() {
		end := *loc.min
		if hi != nil && hi.LessThan(end) {
			end = *hi
		}
		check(lo, &end)
	}
	if loc.max != nil {
		if edge := loc.max.Add(decimal.NewFromInt(1)); edge.GreaterThan(lo) {
			lo = edge
		}
		check(lo, hi)
	}
}

func ptr[T any](v T) *T { return &v }

// ---- 这次没读到价 ----

// unread 这个规格的价这次读不到（临时的）：返回原因，空 = 读到了或者本来就没有价可读。
func (s *customPriceSync) unread(code string) string {
	if s.unreadAll || s.charged[code] {
		return s.unreadWhy
	}
	return ""
}

// unseen 没读到价时，本地没有、站长也没单独给它配过价的部分。
func unseen(it *planItem, sp plugin.ProductSpec, loc *localSpec) []priceGap {
	if loc == nil {
		if it != nil && len(gapsOf(it, sp, nil)) == 0 {
			return nil // 站长已经给整项配好了价
		}
		return []priceGap{{fresh: true}}
	}
	var out []priceGap
	if sp.Type != "number" {
		for _, o := range sp.Options {
			v, numeric := numOption(o.Value)
			if loc.has(o.Value, v) {
				continue
			}
			if numeric && it != nil {
				if t := it.hit(v); t != nil && t.start.Equal(v) {
					continue
				}
			}
			g := priceGap{option: true, value: o.Value, label: o.Label, lo: v, fresh: true}
			if g.label == "" {
				g.label = o.Value
			}
			out = append(out, g)
		}
		return out
	}
	lo, hi := numberSpan(sp)
	priced := func(from decimal.Decimal, upper bool) bool {
		if it == nil {
			return false
		}
		if t := it.hit(from); t == nil || (upper && t.start.LessThan(from)) {
			return false
		}
		for _, g := range gapsOf(it, sp, loc) {
			if g.fresh && g.upper == upper {
				return false
			}
		}
		return true
	}
	if loc.min != nil && lo.LessThan(*loc.min) && !priced(lo, false) {
		end := *loc.min
		if hi != nil && hi.LessThan(end) {
			end = *hi
		}
		out = append(out, priceGap{lo: lo, hi: &end, fresh: true, lower: true})
	}
	if loc.max != nil {
		edge := loc.max.Add(decimal.NewFromInt(1))
		if edge.LessThan(lo) {
			edge = lo
		}
		if (hi == nil || edge.LessThan(*hi)) && !priced(edge, true) {
			out = append(out, priceGap{lo: edge, hi: hi, fresh: true, upper: true})
		}
	}
	return out
}
