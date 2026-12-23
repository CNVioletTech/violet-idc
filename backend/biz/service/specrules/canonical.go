package specrules

// 规格提交值的整理：统一写法、补上该交却没交的。计算在 pkg/specrule，这里管「哪些规格要收费、按不按数量收」。

import (
	"context"
	"slices"
	"sort"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/specrule"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"google.golang.org/protobuf/types/known/structpb"
)

// Charge 一张计价方案怎么对规格收费。
type Charge struct {
	Paid    map[string]bool // 要收费的规格：有计价项，或选项带加价系数
	Counted map[string]bool // 其中按数量收费的（按单价、按阶梯），取值必须认得出是多少
	// Floor 没有规格模板、又要收费的计价项 → 最少买几份。选购页上没有这一项可选，没交就按最少的收
	// （目录上的起价也是这么算的）。
	Floor map[string]int64
}

// LoadCharge 方案 planID 对商品 productID 各规格的收费方式。
//
// Floor 不收这几种：按用量出账的计价项（用量指标，或配了免费额度），用多少收多少，不在购买时收；不要钱的；
// 最小数量配成 0 的（不要就是 0 份）；有规格模板、只是停用或删掉了的（站长不卖这一项了）。
func LoadCharge(ctx context.Context, productID, planID int64) (Charge, error) {
	ch := Charge{Paid: map[string]bool{}, Counted: map[string]bool{}, Floor: map[string]int64{}}
	if globals.DB == nil || globals.DB.Pool == nil {
		return ch, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT pi.spec_code, COALESCE(pi.price_type,'') <> 'fixed',
		       CASE WHEN COALESCE(pi.free_quota, 0) = 0
		             AND NOT EXISTS (SELECT 1 FROM spec_templates t WHERE t.product_id = $2 AND t.code = pi.spec_code)
		             AND (pi.unit_price > 0 OR COALESCE(pi.setup_fee, 0) > 0
		                  OR EXISTS (SELECT 1 FROM pricing_tiers r WHERE r.pricing_item_id = pi.id AND (r.unit_price > 0 OR r.flat_fee > 0)))
		            THEN COALESCE(pi.min_quantity, 1) ELSE 0 END
		  FROM pricing_items pi WHERE pi.plan_id = $1 AND COALESCE(pi.spec_code,'') <> ''
		UNION ALL
		SELECT t.code, false, 0 FROM spec_options o JOIN spec_templates t ON t.id = o.template_id
		 WHERE t.product_id = $2 AND t.status = 1 AND o.status = 1 AND t.deleted_at IS NULL
		   AND o.price_factor > 0 AND o.price_factor <> 1`, planID, productID)
	if err != nil {
		return ch, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var counted bool
		var floor int64
		if err := rows.Scan(&code, &counted, &floor); err != nil {
			return ch, err
		}
		ch.Paid[code] = true
		if counted {
			ch.Counted[code] = true
		}
		if floor > 0 && !repo.IsSupportedMetricCode(code) {
			ch.Floor[code] = floor
		}
	}
	return ch, rows.Err()
}

// DropEmpty 规格的取值是空（null、空串）等于没提交，删掉。只管商品自己的规格，插件的客户参数不动。
func DropEmpty(specs []specrule.Spec, ch Charge, m map[string]any) {
	known := map[string]bool{}
	for _, sp := range specs {
		known[sp.Code] = true
	}
	for k, v := range m {
		if (known[k] || ch.Paid[k]) && specrule.Str(v) == "" {
			delete(m, k)
		}
	}
}

// Canonicalize 把 m 里的规格取值统一成规范写法（就地改），返回认不出来的规格编码（按字母序）。
// 只处理商品自己的规格和按数量收费的计价项；镜像、插件的客户参数原样留着。
func Canonicalize(specs []specrule.Spec, ch Charge, m map[string]any) (bad []string) {
	byCode := map[string]specrule.Spec{}
	for _, sp := range specs {
		byCode[sp.Code] = sp
	}
	for k, v := range m {
		s := specrule.Str(v)
		if s == "" {
			continue
		}
		sp, known := byCode[k]
		var canon string
		var ok bool
		switch {
		case known && !sp.Free:
			canon, ok = specrule.Canonical(sp, s)
		case ch.Counted[k]:
			canon, ok = specrule.PlainNumber(s)
		default:
			continue
		}
		if !ok {
			bad = append(bad, k)
			continue
		}
		m[k] = specrule.WithCanonical(v, canon)
	}
	sort.Strings(bad)
	return bad
}

// PreparePurchase 新购提交的规格先过这一道（就地改 m）：空值当没交，取值统一写法，要收费的、必填的没交就补默认值，
// 显示条件不满足的当没提交（没选中的线路对应的带宽档之类）。计价、快照、开通用的都是整理后的这一份。
// 补不了的返回 InvalidSpecs，缺哪几项记进 errdetail。planID 是本次成交的那张方案。
func PreparePurchase(ctx context.Context, productID, planID int64, m map[string]any) int {
	specs, ch, rc := loadForCharge(ctx, productID, planID)
	if rc != code.Success {
		return rc
	}
	missing, dropped := arrangePurchase(specs, ch, m)
	if len(dropped) > 0 {
		hlog.CtxInfof(ctx, "specrules: product=%d 忽略显示条件不满足的规格 %v", productID, dropped)
	}
	if len(missing) == 0 {
		return code.Success
	}
	rejectMissing(ctx, productID, specs, missing)
	return code.InvalidSpecs
}

// FillForQuote 选购试算用：和下单一样整理，补不了的不拦。
func FillForQuote(ctx context.Context, productID, planID int64, m map[string]any) {
	specs, ch, rc := loadForCharge(ctx, productID, planID)
	if rc != code.Success {
		return
	}
	arrangePurchase(specs, ch, m)
}

func arrangePurchase(specs []specrule.Spec, ch Charge, m map[string]any) (missing, dropped []string) {
	DropEmpty(specs, ch, m)
	// 先统一写法再看显示条件：条件是按父项的取值比的。认不出来的留着，后面的校验会说清楚哪里不对
	Canonicalize(specs, ch, m)
	missing = specrule.FillDefaults(specs, m, ch.Paid)
	for c, n := range ch.Floor {
		if _, has := m[c]; !has {
			m[c] = float64(n)
		}
	}
	return missing, prune(specs, m, specrule.Visible(specs, specrule.SelectionOf(m)))
}

func rejectMissing(ctx context.Context, productID int64, specs []specrule.Spec, missing []string) {
	msgs := make([]string, 0, len(missing))
	for _, c := range missing {
		msgs = append(msgs, specrule.ValueIssueText(specs, specrule.ValueIssue{Code: c, Reason: specrule.ReasonMissing}))
	}
	hlog.CtxInfof(ctx, "specrules: product=%d 该交的规格没交，也没有默认值 %v", productID, missing)
	errdetail.Set(ctx, firstProblems(msgs))
}

// NormalizeValues 把 m 里的规格取值统一成规范写法（就地改），认不出来的返回 InvalidSpecs。
// 计价、快照、开通都用改写后的这一份。
func NormalizeValues(ctx context.Context, productID, planID int64, m map[string]any) int {
	specs, ch, rc := loadForCharge(ctx, productID, planID)
	if rc != code.Success {
		return rc
	}
	bad := Canonicalize(specs, ch, m)
	if len(bad) == 0 {
		return code.Success
	}
	RejectValues(ctx, productID, specs, m, bad)
	return code.InvalidSpecs
}

// Change 变配整理后的结果。
type Change struct {
	Specs   map[string]any  // 改完以后机器上的整份规格。计价、订单快照、写回机器、发给上游用的都是它
	Dropped []string        // 机器上现有、改完以后不再生效的规格，要从机器上去掉（写回是合并，不去掉会留在那里）
	Kept    map[string]bool // 机器上本来就有、这次没动的规格
	// Stale 在 Dropped 里，但不是这次改动弄没的：要收费、改之前就已经不满足显示条件了。可能是以前换线路时留下来的
	// （没收过钱），也可能是买完以后站长才加的条件（一直在收钱）。看机器的现价里有没有它才知道，见 KeepStale
	Stale []string
}

// KeepStale 把 Stale 那几项留在机器上：客户一直在为它们付钱。
func (c *Change) KeepStale(current map[string]any) {
	for _, k := range c.Stale {
		c.Specs[k], c.Kept[k] = current[k], true
		c.Dropped = slices.DeleteFunc(c.Dropped, func(d string) bool { return d == k })
	}
	c.Stale = nil
}

// ArrangeChange 把变配提交的规格整理好，叠加到实例当前规格上。submitted 就地改成这次真正生效的改动：
//
//   - 空值当没提交；和实例现在的值相同的沿用实例现有写法（变配弹窗会把整份规格原样带回来，早就下架的档位也在里面）；
//     真正改了的统一成规范写法，认不出来的返回 InvalidSpecs；
//   - 这次改动才出现的规格（换了线路，新线路有自己的带宽档），要收费、必填又没交的，和新购一样补默认值，补不了的拒；
//   - 改完以后显示条件不满足的规格，提交里的不算，机器上现有的去掉：没算钱的就不能留在机器上。
//     改之前就已经不满足条件的，不要钱的不动它，要钱的见 Change.Stale。
//
// 机器上现在的规格取不到（老数据、类型不是 map）时只按提交的算，不能把变配整个卡死。
func ArrangeChange(ctx context.Context, productID, planID int64, current map[string]any, submitted *structpb.Struct) (*Change, int) {
	specs, ch, rc := loadForCharge(ctx, productID, planID)
	if rc != code.Success {
		return nil, rc
	}
	out, changed := map[string]any{}, map[string]any{}
	for k, v := range submitted.AsMap() {
		if old, ok := current[k]; ok && specrule.Str(v) != "" && specrule.SameValue(specrule.Str(old), specrule.Str(v)) {
			out[k] = old
			continue
		}
		changed[k] = v
	}
	DropEmpty(specs, ch, changed)
	// 取值不合法的（没有这一档、超过上限）留给后面的 CheckChange 说清楚哪里不对，这里只统一写法
	var unknown []string
	for _, c := range Canonicalize(specs, ch, changed) {
		if !hasSpec(specs, c) {
			unknown = append(unknown, c)
		}
	}
	if len(unknown) > 0 {
		RejectValues(ctx, productID, specs, changed, unknown)
		return nil, code.InvalidSpecs
	}

	res := &Change{Specs: map[string]any{}, Kept: map[string]bool{}}
	onMachine, before := map[string]bool{}, map[string]any{}
	for k, v := range current {
		res.Specs[k], before[k] = v, v
		onMachine[k] = specrule.Str(v) != ""
	}
	for k, v := range changed {
		out[k], res.Specs[k] = v, v
	}
	shown := func(m map[string]any) map[string]bool {
		canon := make(map[string]any, len(m))
		for k, v := range m {
			canon[k] = v
		}
		Canonicalize(specs, ch, canon) // 只为了比条件：机器上没动过的旧写法原样留着
		return specrule.VisibleOnMachine(specs, specrule.SelectionOf(canon), onMachine)
	}
	was := shown(before)
	missing := specrule.FillRevealed(specs, res.Specs, ch.Paid, was, onMachine)
	if len(missing) > 0 {
		rejectMissing(ctx, productID, specs, missing)
		return nil, code.InvalidSpecs
	}
	for _, sp := range specs {
		if v, has := res.Specs[sp.Code]; has && !onMachine[sp.Code] {
			out[sp.Code] = v
		}
	}
	for _, c := range prune(specs, res.Specs, shown(res.Specs)) {
		delete(out, c)
		old, has := current[c]
		switch {
		case !has:
		case !was[c] && !ch.Paid[c]:
			res.Specs[c] = old
		default:
			res.Dropped = append(res.Dropped, c)
			if !was[c] {
				res.Stale = append(res.Stale, c)
			}
		}
	}
	sort.Strings(res.Dropped)
	for k := range res.Specs {
		if _, touched := changed[k]; !touched && onMachine[k] {
			res.Kept[k] = true
		}
	}
	st, err := structpb.NewStruct(out)
	if err != nil {
		return nil, code.InvalidSpecs
	}
	submitted.Fields = st.Fields
	return res, code.Success
}

func hasSpec(specs []specrule.Spec, code string) bool {
	for _, sp := range specs {
		if sp.Code == code && !sp.Free {
			return true
		}
	}
	return false
}

// RejectValues 把认不出来的取值记进日志和 errdetail。
func RejectValues(ctx context.Context, productID int64, specs []specrule.Spec, m map[string]any, bad []string) {
	msgs := make([]string, 0, len(bad))
	for _, c := range bad {
		msgs = append(msgs, specrule.ValueIssueText(specs, specrule.ValueIssue{Code: c, Value: clip(specrule.Str(m[c]))}))
	}
	hlog.CtxInfof(ctx, "specrules: product=%d 规格取值认不出来 %v", productID, msgs)
	errdetail.Set(ctx, firstProblems(msgs))
}

func clip(s string) string {
	if r := []rune(s); len(r) > 32 {
		return string(r[:32]) + "…"
	}
	return s
}

// loadForCharge 规格定义和收费方式。读不出来就不能放行：这一步决定收多少钱。
func loadForCharge(ctx context.Context, productID, planID int64) ([]specrule.Spec, Charge, int) {
	if productID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return nil, Charge{}, code.Success
	}
	specs, err := LoadSpecs(ctx, productID)
	if err != nil {
		hlog.CtxErrorf(ctx, "specrules: 读商品 %d 的规格失败: %v", productID, err)
		return nil, Charge{}, code.SystemError
	}
	ch, err := LoadCharge(ctx, productID, planID)
	if err != nil {
		hlog.CtxErrorf(ctx, "specrules: 读方案 %d 的计价项失败: %v", planID, err)
		return nil, Charge{}, code.SystemError
	}
	return specs, ch, code.Success
}
