package provisioner

// 从老财务上游商品拉可选配置项（`GET cart/set_config?pid=`），供本地商品建规格模板。
//
// 上游返回 option[]：{id, option_name, option_type, qty_minimum, qty_maximum, qty_stage, unit, sub[]}。
// 下单时 configoption[配置项id] 要传什么随类型而定（照 V10 自己的老财务对接页 remf_finance.js）：
//
//   - 数量型（4/7/9/11/14–19：IP 数量、数据盘、带宽…）：传**数量**，范围 qty_minimum..qty_maximum，
//     V10 渲染成拖动条、默认取最小值；qty_maximum 为 0 的整项不显示（V10 同样过滤掉）
//   - 是否（3）：传 0 / 1
//   - 区域（12）：传子项里的 area[0].id，不是子项 id
//   - 操作系统（5）：sub 是按系统族分组的对象，传 child[].id
//   - 级联（20）：要逐级拉子项，本站暂不支持，跳过并在同步结果里提示
//   - 其余（下拉 / 单选 / 点选…）：传子项 id
//
// 本地规格的取值就是要发给上游的值，开通时 applySpecMap 原样透传，不再翻译
// （升级前留下的是否 / 区域旧取值除外，见 checkFinanceConfigOptions）。
// 2.3.0 之前一律当下拉、取值是子项 id，数量型配置项于是把子项 id（87529）当数量发给了上游。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

// 老财务配置项类型（shd_product_config_options.option_type）
const (
	finTypeYesNo   = 3
	finTypeOS      = 5
	finTypeArea    = 12
	finTypeCascade = 20
)

// finQuantityType 数量型配置项：下单传数量，V10 一律渲染成拖动条。
func finQuantityType(t int) bool {
	switch t {
	case 4, 7, 9, 11, 14, 15, 16, 17, 18, 19:
		return true
	}
	return false
}

// finOption set_config 的 option[] 一条。
type finOption struct {
	ID, Name, Unit  string
	Type            int
	Min, Max, Stage float64 // 数量型的范围与拖动步长
	Subs            []finSub
}

// finSub 配置项的一个子项；操作系统的 child[] 也展平成子项（Group 是系统族）。
type finSub struct {
	ID, Name, Group string
	Min, Max        float64 // 数量型：这一段覆盖的数量区间，各段各自单价
	AreaID          string  // 区域型：下单要传的区域 id
	// Pricing 选它要加的钱（数量型是每单位的价）。带 billingcycle 查询时是该周期的价。
	Pricing string
}

// finDisplayName 老财务库里名字存成「机器值|显示名」（区域还有「国家^城市」）。set_config 一般
// 已经只回显示名；万一原样给了，取给人看的那一截。
func finDisplayName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "|"); i >= 0 && i+1 < len(s) {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "^"); i >= 0 && i+1 < len(s) {
		s = s[i+1:]
	}
	return strings.TrimSpace(s)
}

// finMoney 子项价：上游多半给字符串 "10.00"，给成数字时也不能截掉小数（anyToStr 会）。
func finMoney(v any) string {
	return money.Normalize(mfapi.ToString(v))
}

// parseFinanceOptions 把 set_config 的 option[] 解析成配置项列表（顺序同上游）。
func parseFinanceOptions(list []any) []finOption {
	out := make([]finOption, 0, len(list))
	for _, oAny := range list {
		o, _ := oAny.(map[string]any)
		if o == nil {
			continue
		}
		opt := finOption{
			ID:    mfapi.ToString(o["id"]),
			Name:  finDisplayName(anyToStr(o["option_name"])),
			Unit:  strings.TrimSpace(anyToStr(o["unit"])),
			Type:  int(anyToFloat(o["option_type"])),
			Min:   anyToFloat(o["qty_minimum"]),
			Max:   anyToFloat(o["qty_maximum"]),
			Stage: anyToFloat(o["qty_stage"]),
		}
		switch subs := o["sub"].(type) {
		case []any: // 普通配置项：一列子项
			for _, sAny := range subs {
				s, _ := sAny.(map[string]any)
				if s == nil {
					continue
				}
				sub := finSub{
					ID:      mfapi.ToString(s["id"]),
					Name:    finDisplayName(anyToStr(s["option_name"])),
					Min:     anyToFloat(s["qty_minimum"]),
					Max:     anyToFloat(s["qty_maximum"]),
					Pricing: finMoney(s["pricing"]),
				}
				if areas, ok := s["area"].([]any); ok && len(areas) > 0 {
					if a, ok := areas[0].(map[string]any); ok {
						sub.AreaID = mfapi.ToString(a["id"])
						if sub.Name == "" {
							sub.Name = finDisplayName(firstNonEmptyStr(anyToStr(a["name"]), anyToStr(a["area_name"]), anyToStr(a["option_name"])))
						}
					}
				}
				opt.Subs = append(opt.Subs, sub)
			}
		case map[string]any: // 操作系统：按系统族分组，子项在 child 里（族按名字排，Go 的 map 不保序）
			families := make([]string, 0, len(subs))
			for family := range subs {
				families = append(families, family)
			}
			sort.Strings(families)
			for _, family := range families {
				g, _ := subs[family].(map[string]any)
				children, _ := g["child"].([]any)
				for _, cAny := range children {
					ch, _ := cAny.(map[string]any)
					if ch == nil {
						continue
					}
					opt.Subs = append(opt.Subs, finSub{
						ID:      mfapi.ToString(ch["id"]),
						Name:    firstNonEmptyStr(anyToStr(ch["version"]), finDisplayName(anyToStr(ch["option_name"]))),
						Group:   family,
						Pricing: finMoney(ch["pricing"]),
					})
				}
			}
		}
		out = append(out, opt)
	}
	return out
}

// value 子项对应的本地规格取值（= 下单要发给上游的值）。
func (s finSub) value(optType int) string {
	if optType == finTypeArea && s.AreaID != "" {
		return s.AreaID
	}
	return s.ID
}

// financeSpecs 配置项 → 本地规格。返回的提示是跳过了的配置项（级联、范围不对）。
func financeSpecs(opts []finOption) ([]plugin.ProductSpec, []string) {
	var out []plugin.ProductSpec
	var warns []string
	for _, o := range opts {
		if o.ID == "" || o.Name == "" {
			continue
		}
		if o.Type == finTypeCascade {
			warns = append(warns, fmt.Sprintf("「%s」是级联配置项，本站暂不支持，已跳过（下单时上游按它的默认值处理；必须指定的话在商品参数「固定配置项」里填 {\"%s\":\"末级子项 id\"}）", o.Name, o.ID))
			continue
		}
		if finQuantityType(o.Type) {
			if o.Max <= 0 {
				continue // 上游把范围设成 0–0 等于不让选，V10 也不显示
			}
			if o.Min < 0 || o.Min > o.Max {
				warns = append(warns, fmt.Sprintf("「%s」的数量范围 %s–%s 不对，已跳过，请检查上游配置", o.Name, fmtNum(o.Min), fmtNum(o.Max)))
				continue
			}
			out = append(out, finNumberSpec(o))
			continue
		}
		sp := plugin.ProductSpec{Code: o.ID, Name: o.Name, Type: "select"}
		switch o.Type {
		case finTypeYesNo:
			if len(o.Subs) == 0 {
				continue
			}
			// 默认「否」（V10 的开关默认关）
			sp.Options = []plugin.ProductSpecOption{{Label: "否", Value: "0"}, {Label: "是", Value: "1"}}
		default:
			seen := map[string]bool{}
			for _, s := range o.Subs {
				v := s.value(o.Type)
				if v == "" || seen[v] {
					continue
				}
				seen[v] = true
				label := s.Name
				if o.Type == finTypeOS {
					label = strings.TrimSpace(s.Group + " " + s.Name)
				}
				sp.Options = append(sp.Options, plugin.ProductSpecOption{Label: label, Value: v})
			}
		}
		if len(sp.Options) > 0 {
			sp.Default = sp.Options[0].Value
			out = append(out, sp)
		}
	}
	return out, warns
}

// finNumberSpec 数量型配置项 → number 规格：滑块 + 数字框，默认最小值，子项区间记成 Segments。
func finNumberSpec(o finOption) plugin.ProductSpec {
	step := o.Stage
	if step < 1 {
		step = 1
	}
	sp := plugin.ProductSpec{
		Code: o.ID, Name: o.Name, Unit: o.Unit, Type: "number", Input: "slider",
		Min: o.Min, Max: o.Max, Step: step, Default: fmtNum(o.Min),
	}
	for _, s := range finSegments(o.Subs) {
		sp.Segments = append(sp.Segments, plugin.SpecSegment{Min: s.Min, Max: s.Max, Step: step})
	}
	return sp
}

// finSegments 数量型配置项的各段（区间合法的子项，按起点排）。
func finSegments(subs []finSub) []finSub {
	segs := make([]finSub, 0, len(subs))
	for _, s := range subs {
		if s.Max >= s.Min && s.Min >= 0 {
			segs = append(segs, s)
		}
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].Min < segs[j].Min })
	return segs
}

// ListProductSpecs 实现 plugin.ProductSpecSource。
func (p *mofangFinancePlugin) ListProductSpecs(ctx context.Context, params map[string]any) ([]plugin.ProductSpec, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	pid := financePID(params)
	if pid == "" {
		return nil, fmt.Errorf("mofang_finance: 商品未配置上游商品 id")
	}
	r, err := c.Call(ctx, http.MethodGet, "cart/set_config", map[string]any{"pid": pid})
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 读取上游配置项失败")
	}
	specs, _ := financeSpecs(parseFinanceOptions(r.List("option")))
	return specs, nil
}

// financePID 商品参数里的上游商品 id（新旧两个键名都认）。
func financePID(params map[string]any) string {
	pid := strings.TrimSpace(anyToStr(params["upstream_pid"]))
	if pid == "" {
		pid = strings.TrimSpace(anyToStr(params["upstream_product_id"]))
	}
	return pid
}

// checkFinanceConfigOptions 下单 / 变配前核一遍按类型取值的配置项：数量型必须是上游范围内的数量，
// 是否只能 0 / 1，区域必须是上游的区域 id。
//
// 2.3.0 之前同步的商品，这几项本地取值还是子项 id（87529），原样发上去等于「要 87529 个 IP」——
// 上游要么拒单、要么照单扣我们的余额。宁可在这里报清楚原因停下。
// 是否 / 区域的旧子项 id 能一一对上新取值（是否只有「开启」一个子项 = 1；区域子项 ↔ area id），
// 就地翻译后照常发：商品同步过以后，实例快照里留着的旧值不该让升配「收了钱变不了」。
// 数量型的旧值（子项 id）对不出原本要几个，只能拦下交给运营改实例配置。
// 读不到上游配置（网络抖动、上游没这个接口）不拦，交给上游自己校验。
func checkFinanceConfigOptions(ctx context.Context, c *mfapi.Client, pid any, configOpt map[string]any) error {
	if len(configOpt) == 0 {
		return nil
	}
	r, err := c.Call(ctx, http.MethodGet, "cart/set_config", map[string]any{"pid": pid})
	if err != nil || !r.OK() {
		return nil
	}
	bad := func(o finOption, want, got string) error {
		return fmt.Errorf("mofang_finance: 上游配置项「%s」要的是%s，本单传的是 %q。"+
			"这是升级前的旧取值（子项 id）：商品还没「同步上游」的先同步；已经同步过的，是这台实例 / 这张订单的规格还是旧值，"+
			"请在商品列表的「需要重新同步」清单里找到它，改好实例配置再处理",
			o.Name, want, got)
	}
	for _, o := range parseFinanceOptions(r.List("option")) {
		v, ok := configOpt[o.ID]
		if !ok {
			continue
		}
		s := strings.TrimSpace(mfapi.ToString(v))
		switch {
		case finQuantityType(o.Type):
			if o.Max <= 0 {
				continue
			}
			if f, perr := strconv.ParseFloat(s, 64); perr != nil || f < o.Min || f > o.Max {
				return bad(o, fmt.Sprintf("数量（%s–%s%s）", fmtNum(o.Min), fmtNum(o.Max), o.Unit), s)
			}
		case o.Type == finTypeYesNo:
			if s == "0" || s == "1" {
				continue
			}
			if len(o.Subs) > 0 && s == o.Subs[0].ID {
				configOpt[o.ID] = "1" // 旧版只有「开启」这一个子项可选
				continue
			}
			return bad(o, "0 / 1（否 / 是）", s)
		case o.Type == finTypeArea:
			known, hasArea, mapped := false, false, ""
			for _, sub := range o.Subs {
				if sub.AreaID != "" {
					hasArea = true
					known = known || sub.AreaID == s
					if sub.ID == s {
						mapped = sub.AreaID
					}
				}
			}
			switch {
			case !hasArea || known:
			case mapped != "":
				configOpt[o.ID] = mapped // 旧版存的是子项 id，换成它对应的区域 id
			default:
				return bad(o, "区域 id", s)
			}
		}
	}
	return nil
}
