package migration_service

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 商品规格与规格计价的迁移。
//
// 魔方财务 3.x 把商品的一切可变部分都放在「可配置选项」里：子项是「机器值|显示名」
// （2048|2G、1|CN^十堰），每个子项在 shd_pricing 里有各周期的价格。整机价 = 商品周期价
// + Σ 选中子项的价。本平台的计价方案是同一个形状：base_price + Σ 计价项，档位型规格用
// 「tiered 计价项 + 阶梯（区间 [本档值, 下一档值) 的固定费 = 本档价）」表达——与跟随上游
// 落库的口径一致（product_service.insertFollowItems），购买页、询价、下单都直接认。
//
// 走魔方云（mofang 插件）开通的商品还要把配置项翻成插件认的口径（见 mofangSpecRule）：
// 区域/节点这类只有一个取值的进商品开通参数；内存 MB → memory_gb；盘性能档位 → 1/2/3 级…
// 实例（host）身上的规格快照按同一张映射表翻译，保证变配/续费时键和值都对得上。

// specOption 一个可选值。
type specOption struct {
	Label  string
	Value  string
	Hidden bool
	Prices map[string]string // 本平台周期（monthly…）→ 价格；缺的周期按 0
}

// specDef 一个规格模板。
type specDef struct {
	Code      string
	Name      string
	InputType string // select / number / slider
	Unit      string
	Hidden    bool
	Options   []specOption
	// 数量型的取值范围（来源 qty_minimum / qty_maximum）；HasRange=false 表示来源没设
	Min, Max int64
	HasRange bool
	// 数量型的价：来源子项是一段段数量区间，各段每单位价按段累进（见 rangeTiers）
	Stages []priceStage
}

// priceStage 数量型配置项的一段：[Start, End] 里每单位 Prices[周期]；End=0 表示不封顶。
type priceStage struct {
	Start, End int64
	Prices     map[string]string
}

// defaultValue 魔方下单页的默认值：下拉是按显示顺序第一个没隐藏的子项，拖动条是最小值。
func (sd specDef) defaultValue() string {
	if sd.HasRange { // 拖动条默认停在最小值
		return strconv.FormatInt(sd.Min, 10)
	}
	for _, o := range sd.Options {
		if !o.Hidden {
			return o.Value
		}
	}
	if len(sd.Options) > 0 {
		return sd.Options[0].Value
	}
	return ""
}

// specTranslate 来源规格键 → 本地规格键 + 取值翻译（实例规格快照用）。
type specTranslate struct {
	Code    string            // 新键；空 = 这一项不再是规格（进了开通参数或被丢弃）
	Values  map[string]string // 来源机器值 → 本地值；没有的原样
	ToParam string            // 非空：单值规格改进开通参数用的键
	// BySubID 本地取值是来源子项 id（机器值重复或带价却不是数字时）：实例按它选中的子项 id 取值
	BySubID bool
}

// mofangConsumed 魔方云插件开通/变配时真正读取取值的配置项：这些必须保留机器值。
var mofangConsumed = map[string]bool{
	"area": true, "node": true, "os": true, "cpu": true, "memory": true, "bw": true, "in_bw": true, "out_bw": true,
	"ip_num": true, "data_disk_size": true, "system_disk_size": true, "snap_num": true, "backup_num": true,
	"network_type": true, "system_disk_io_limit": true, "data_disk_io_limit": true, "flow": true,
}

// specPlan 一个商品的规格迁移方案。
type specPlan struct {
	Specs     []specDef
	Params    map[string]any // 合并进 products.provision_params（已有的键不覆盖）
	Translate map[string]specTranslate
	Warnings  []string
}

func (pl *specPlan) warn(format string, a ...any) {
	pl.Warnings = append(pl.Warnings, fmt.Sprintf(format, a...))
}

// buildSpecPlan 从来源商品的可配置项生成规格方案。mofang=true 时按魔方云插件的口径翻译。
func buildSpecPlan(p *migrate.Product, mofang bool) *specPlan {
	pl := &specPlan{Params: map[string]any{}, Translate: map[string]specTranslate{}}
	// 规格编码在商品内唯一（库里有 uk_st_product_code）：中文名的配置项编码由英数字拼出，
	// 「独立IP(100G)」「赠送IP(100G)」都会成 ip100g，撞了就带上来源 id
	used := map[string]bool{}
	unique := func(code string, srcID int64) string {
		if used[code] {
			code = trunc(code, 40) + "_" + strconv.FormatInt(srcID, 10)
		}
		used[code] = true
		return code
	}
	aliases := map[string][]specTranslate{}
	for _, co := range p.ConfigOptions {
		field, name := migrate.SplitLabel(co.Name)
		if name == "" {
			name, field = field, ""
		}
		if name == "" {
			continue
		}
		code := field
		if _, err := strconv.Atoi(code); err == nil {
			code = "" // 纯数字不是字段名
		}
		srcCode, hasCode := code, code != ""
		if !hasCode {
			code = specCode(name, co.SrcID)
			srcCode = code
		}
		// register 登记这一项的翻译。实例快照里的键不一定是 srcCode：没有字段名的配置项，来源读取器写的是
		// 显示名（「独立IP(100G)」）或竖线前那串数字；V10 写的是没拆开的整串「字段|显示名」。
		register := func(tr specTranslate) {
			key := srcCode
			if hasCode {
				pl.Translate[srcCode] = tr
			} else {
				key = firstNonBlank(field, name)
				aliases[key] = append(aliases[key], tr)
			}
			if co.Name != key {
				aliases[co.Name] = append(aliases[co.Name], tr)
			}
		}
		sd := specDef{Code: code, Name: name, InputType: "select", Hidden: co.Hidden}
		if co.Type == "quantity" {
			quantitySpec(&sd, co, mofang)
			sd.Code = unique(sd.Code, co.SrcID)
			pl.Specs = append(pl.Specs, sd)
			register(specTranslate{Code: sd.Code})
			continue
		}
		// 来源里同一配置项下的子项可以共用一个机器值（「1|E5-2650V2*2」「1|E5-2696V2*2」），
		// 也可以带价却不是数字（「SSD|固态盘」）：本平台取值要唯一、要数字才能按档计价。
		// 渠道不读这个取值时（手动/转售商品，或魔方云不认的项）改用来源子项 id 作取值，
		// 一个子项都不丢；魔方云要读的项保留机器值，重复的只留第一个。
		useIDs := false
		if !mofang || !mofangConsumed[srcCode] {
			useIDs = needSubIDs(co.Options)
		}
		tr := specTranslate{Code: code, BySubID: useIDs}
		if useIDs {
			tr.Values = map[string]string{}
		}
		seen := map[string]bool{}
		whole := map[string]string{} // 没拆开的整串子项名 → 竖线前那段（useIDs 时是子项 id）
		for _, sub := range co.Options {
			// 子项是「机器值|显示名」：2|2核、2048|2G、normal|经典网络、3|CN^十堰。
			// 竖线前那段是渠道真正用的值，必须留作 value。
			machine, display := migrate.SplitLabel(sub.Name)
			if display == "" {
				display = machine
			}
			if display == "" {
				continue
			}
			value := machine
			if value == "" {
				value = display
			}
			if useIDs {
				id := strconv.FormatInt(sub.SrcID, 10)
				if _, ok := whole[sub.Name]; !ok {
					whole[sub.Name] = id
				}
				if _, ok := tr.Values[value]; !ok {
					tr.Values[value] = id // 实例缺子项 id 时按机器值兜底到第一个
				}
				sd.Options = append(sd.Options, specOption{Label: migrate.DisplayLabel(display), Value: id, Hidden: sub.Hidden, Prices: priceMap(sub.Prices)})
				continue
			}
			whole[sub.Name] = value
			if seen[value] {
				if hasNonZeroPrice(sub.Prices) {
					pl.warn("「%s」有两个子项的取值都是 %s（「%s」），本平台同一规格的取值不能重复，只保留第一个；它的价格请在计价页核对", name, value, migrate.DisplayLabel(display))
				}
				continue
			}
			seen[value] = true
			sd.Options = append(sd.Options, specOption{Label: migrate.DisplayLabel(display), Value: value, Hidden: sub.Hidden, Prices: priceMap(sub.Prices)})
		}
		if mofang {
			if !mofangSpecRule(pl, &sd, &tr) {
				register(tr)
				continue // 进了开通参数，不再作为规格
			}
		}
		for raw, value := range whole {
			if v, ok := tr.Values[value]; ok && !useIDs {
				value = v
			}
			if _, ok := tr.Values[raw]; !ok && raw != value {
				if tr.Values == nil {
					tr.Values = map[string]string{}
				}
				tr.Values[raw] = value
			}
		}
		sd.Code = unique(sd.Code, co.SrcID)
		tr.Code = sd.Code
		pl.Specs = append(pl.Specs, sd)
		register(tr)
	}
	keys := make([]string, 0, len(aliases))
	for k := range aliases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := pl.Translate[k]; ok {
			continue // 有真字段名就叫这个的，以它为准
		}
		if n := len(aliases[k]); n > 1 {
			pl.warn("有 %d 个配置项都叫「%s」，机器上选的是哪一个分不清，这一项没有对到规格上，请核对", n, k)
			continue
		}
		pl.Translate[k] = aliases[k][0]
	}
	return pl
}

// quantitySpec 数量型（魔方的拖动条）：取值范围、单位、各段单价。实例里存的是数量本身。
func quantitySpec(sd *specDef, co migrate.ConfigOption, mofang bool) {
	sd.InputType = "number"
	if co.QtyMax > 0 {
		sd.Min, sd.Max, sd.HasRange = co.QtyMin, co.QtyMax, true
		if co.QtyMax > co.QtyMin {
			sd.InputType = "slider"
		}
	}
	if u := co.Unit; u != "" && len([]rune(u)) <= 8 {
		sd.Unit = u
	}
	if mofang {
		// 插件读 data_disk / system_disk（GB）、bw（Mbps）、ip_num（个），与下拉型同一套键
		switch sd.Code {
		case "data_disk_size":
			sd.Code, sd.Unit = "data_disk", "GB"
		case "system_disk_size":
			sd.Code, sd.Unit = "system_disk", "GB"
		case "bw", "in_bw", "out_bw":
			sd.Unit = "Mbps"
		}
	}
	for _, sub := range co.Options {
		st := priceStage{Start: sub.QtyMin, End: sub.QtyMax, Prices: priceMap(sub.Prices)}
		if st.Start == 0 && st.End == 0 {
			// 只有这一个子项：没写区间 = 整段同价。
			// 还有别的子项：按魔方的累进算法 [0,0] 这段贡献 0 个单位，直接不要。
			// 扩成整段的话它排在最前，计价按段首取第一个命中的段，后面收费的段永远轮不到，整条变免费。
			if len(co.Options) > 1 {
				continue
			}
			if sd.HasRange {
				st.Start, st.End = sd.Min, sd.Max
			}
		}
		sd.Stages = append(sd.Stages, st)
	}
	sort.SliceStable(sd.Stages, func(a, b int) bool { return sd.Stages[a].Start < sd.Stages[b].Start })
}

// tierRow 写 pricing_tiers 的一行：[Start, End)（End=nil 不封顶），价 = Unit × 数量 + Flat。
type tierRow struct {
	Start int64
	End   *int64
	Unit  string
	Flat  string
}

// rangeTiers 数量型规格某周期的计价。魔方按段**累进**：每段 [s, e] 里的每单位按该段价，
// 段内单位数 = min(q, e) − max(s−1, 0)（拿真实备份的升降级记录核对过：IP 1→254 每月 +7590 = 253×30，
// 数据盘 30→500 +117.5 = 470×0.25）。本平台的阶梯是「命中段的单价 × 数量 + 固定费」，
// 所以每段固定费 = 前面各段累计 − 本段价 × max(s−1, 0)（可为负，计价页支持负固定费）；
// 段与段之间的空档单独一段：单价 0、固定费 = 累计。
// 只有一段且从 0/1 起时就是普通的按量单价：perUnit 非空、tiers 为空。priced=false：这个周期全是 0。
func rangeTiers(sd specDef, cycle string) (perUnit string, tiers []tierRow, priced bool) {
	for _, st := range sd.Stages {
		if !money.Parse(st.Prices[cycle]).IsZero() {
			priced = true
		}
	}
	if !priced {
		return "", nil, false
	}
	if len(sd.Stages) == 1 && sd.Stages[0].Start <= 1 {
		return money.Normalize(sd.Stages[0].Prices[cycle]), nil, true
	}
	cum := decimal.Zero
	var prevEnd int64 = -1
	for i, st := range sd.Stages {
		p := money.Parse(st.Prices[cycle])
		base := st.Start - 1
		if base < 0 {
			base = 0
		}
		if prevEnd >= 0 && st.Start > prevEnd+1 {
			gapEnd := st.Start
			tiers = append(tiers, tierRow{Start: prevEnd + 1, End: &gapEnd, Unit: "0", Flat: money.Format(cum)})
		}
		row := tierRow{Start: st.Start, Unit: money.Format4(p), Flat: money.Format(cum.Sub(p.Mul(decimal.NewFromInt(base))))}
		if i+1 < len(sd.Stages) && st.End > 0 {
			end := st.End + 1
			row.End = &end
		}
		tiers = append(tiers, row)
		if st.End <= 0 { // 不封顶的段之后不再有段
			break
		}
		cum = cum.Add(p.Mul(decimal.NewFromInt(st.End - base)))
		prevEnd = st.End
	}
	return "", tiers, true
}

// needSubIDs 子项机器值有重复，或有带价的子项机器值不是数字。
func needSubIDs(subs []migrate.ConfigSubOption) bool {
	seen := map[string]bool{}
	for _, sub := range subs {
		machine, display := migrate.SplitLabel(sub.Name)
		v := machine
		if v == "" {
			v = display
		}
		if seen[v] {
			return true
		}
		seen[v] = true
		if _, err := strconv.ParseFloat(v, 64); err != nil && hasNonZeroPrice(sub.Prices) {
			return true
		}
	}
	return false
}

// mofangSpecRule 按魔方云插件（plugins/provisioner/mofang.go Provision）的口径翻译一项规格。
// 返回 false 表示这一项不再是规格（已写进 pl.Params）。
func mofangSpecRule(pl *specPlan, sd *specDef, tr *specTranslate) bool {
	single := len(sd.Options) == 1
	toParam := func(key string) bool {
		pl.Params[key] = sd.Options[0].Value
		tr.Code, tr.ToParam = "", key
		if mapHasNonZero(sd.Options[0].Prices) {
			pl.warn("「%s」只有一个取值（%s），已写进开通参数；它带的加价没有迁过来，请在计价页核对", sd.Name, sd.Options[0].Label)
		}
		return false
	}
	switch sd.Code {
	case "area":
		if single {
			return toParam("region")
		}
		pl.warn("「%s」有多个可选区域，魔方云插件按商品固定一个区域开通：请在商品开通参数里选区域，购买页这一项不起作用", sd.Name)
	case "node":
		if single {
			return toParam("node")
		}
		pl.warn("「%s」有多个可选节点，魔方云插件按商品固定一个节点开通：请在商品开通参数里选节点", sd.Name)
	case "in_bw":
		if single {
			return toParam("in_bw")
		}
	case "system_disk_size":
		// 3.x 的系统盘常见写法「lin:40,win:50」——按系统区分容量，本平台没有对应，取 Linux 的值
		if single {
			v := sd.Options[0].Value
			if n, ok := parseLinWin(v); ok {
				pl.Params["system_disk_size"] = n
				tr.Code, tr.ToParam = "", "system_disk_size"
				if strings.Contains(strings.ToLower(v), "win") {
					pl.warn("系统盘「%s」按系统区分容量，已按 Linux 的 %s GB 写进开通参数，Windows 镜像也会用这个容量", sd.Options[0].Label, n)
				}
				return false
			}
		}
		renameSpec(sd, tr, "system_disk")
		sd.Unit = "GB"
	case "data_disk_size":
		renameSpec(sd, tr, "data_disk")
		sd.Unit = "GB"
	case "memory":
		// 插件读 memory_gb（GB）再 ×1024 传给魔方云；来源存的是 MB
		renameSpec(sd, tr, "memory_gb")
		sd.Unit = "GB"
		for i := range sd.Options {
			mb, err := strconv.Atoi(sd.Options[i].Value)
			if err != nil {
				continue
			}
			if mb%1024 != 0 {
				pl.warn("内存「%s」是 %d MB，不是整 GB，魔方云插件按整 GB 开通，请核对", sd.Options[i].Label, mb)
				continue
			}
			nv := strconv.Itoa(mb / 1024)
			tr.Values[sd.Options[i].Value] = nv
			sd.Options[i].Value = nv
		}
	case "system_disk_io_limit", "data_disk_io_limit":
		// 来源是「读,写,读IOPS,写IOPS」限速串，插件认 1 普通 / 2 SSD / 3 NVMe 档位
		newCode := "system_disk_perf"
		if sd.Code == "data_disk_io_limit" {
			newCode = "data_disk_perf"
		}
		renameSpec(sd, tr, newCode)
		// 两个子项认成同一档（「SSD硬盘」「企业高效硬盘」都是 2）时往上找空档：
		// 下拉里两个同值的选项分不出来，选哪个都按第一个计价
		used := map[int]bool{}
		kept := sd.Options[:0]
		for i := range sd.Options {
			o := sd.Options[i]
			lvl, _ := strconv.Atoi(diskPerfLevel(o.Label, i))
			for used[lvl] && lvl < 3 {
				lvl++
			}
			tr.Values[o.Value] = strconv.Itoa(lvl) // 丢掉的子项：实例按同档翻译
			if used[lvl] {
				pl.warn("「%s」的「%s」没有空余的档位了（魔方云插件只认 1 普通 / 2 SSD / 3 NVMe），没有迁过来，选了它的实例按 %d 档", sd.Name, o.Label, lvl)
				continue
			}
			used[lvl] = true
			o.Value = strconv.Itoa(lvl)
			kept = append(kept, o)
		}
		sd.Options = kept
	case "cpu":
		sd.Unit = "核"
	case "bw":
		sd.Unit = "Mbps"
	}
	return true
}

func renameSpec(sd *specDef, tr *specTranslate, code string) {
	sd.Code = code
	tr.Code = code
	if tr.Values == nil {
		tr.Values = map[string]string{}
	}
}

// diskPerfLevel 盘性能子项 → 插件档位：名称含 NVMe → 3，含 SSD → 2，否则按顺序第一个 1、第二个 2…
func diskPerfLevel(label string, idx int) string {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "nvme"):
		return "3"
	case strings.Contains(l, "ssd"):
		return "2"
	case strings.Contains(label, "普通") || strings.Contains(l, "hdd"):
		return "1"
	}
	if idx > 2 {
		idx = 2
	}
	return strconv.Itoa(idx + 1)
}

// parseLinWin 「lin:40,win:50」→ 40；纯数字原样。
func parseLinWin(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if _, err := strconv.Atoi(v); err == nil {
		return v, true
	}
	for _, part := range strings.Split(v, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), ":", 2)
		if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "lin") {
			if _, err := strconv.Atoi(strings.TrimSpace(kv[1])); err == nil {
				return strings.TrimSpace(kv[1]), true
			}
		}
	}
	return "", false
}

// priceMap 配置项按周期的价，键用落库的周期写法（storeCycle，#116 R11），和计价方案的 billing_cycle 对得上。
func priceMap(ps []migrate.Price) map[string]string {
	m := map[string]string{}
	for _, pr := range ps {
		if pr.Cycle != "" {
			m[storeCycle(pr.Cycle)] = money.Normalize(pr.Price)
		}
	}
	return m
}

func mapHasNonZero(m map[string]string) bool {
	for _, v := range m {
		if !money.Parse(v).IsZero() {
			return true
		}
	}
	return false
}

func hasNonZeroPrice(ps []migrate.Price) bool {
	for _, pr := range ps {
		if !money.Parse(pr.Price).IsZero() {
			return true
		}
	}
	return false
}

// changesHostSpecs 这份映射可能会改动实例的规格快照（改键、翻译取值，或把没拆开的键对到编码上）。
func (pl *specPlan) changesHostSpecs() bool {
	for k, tr := range pl.Translate {
		if tr.Code != k || len(tr.Values) > 0 || tr.BySubID {
			return true
		}
	}
	return false
}

// hasQuantity 有没有数量型规格。
func (pl *specPlan) hasQuantity() bool {
	for _, sd := range pl.Specs {
		if sd.InputType != "select" {
			return true
		}
	}
	return false
}

// rebuildHostSpecs 重建规格时一台已导入实例的新规格。
//
// 先把库里现在那份按映射改键（memory→memory_gb 等，已翻过的不再变）。然后对这两类规格
// 按来源实例重新取值，结果和全新导入一致：
//   - 数量型：早期版本把魔方的拖动条（附加IP、数据盘…）当下拉读，实例里存的是子项值不是数量；
//   - 盘性能：2.3.3 把「SSD硬盘」「企业高效硬盘」都认成 2 档，现在第二个排到 3 档，
//     老实例还停在 2，显示成 SSD、变配按 SSD 计价。
//
// changedHere = 实例在本平台变配过（客户升降配会写 pricing_snapshots）：这时库里的值才是真的，
// 来源备份里的是迁移那一刻的旧值，不能拿来覆盖（会抹掉升级、让 current_price 和规格对不上），
// 只改键、不改值。返回的 notes 列出每一项被改或被保留的取值，写进迁移报告给管理员核对
// （后台手改规格不留记录，分辨不出，只能靠报告看）。
//
// last 是本平台每次升降配后各键的最新取值（按时间叠起来的；没变配过为空）。2.4.0.0 的重建
// 不分青红皂白用备份覆盖过：「现值 = 备份值、但不等于最近一次变配后的值」就是被它改回去的，
// 恢复成变配后的值。
func rebuildHostSpecs(cur, src map[string]any, optIDs map[string]int64, pl *specPlan, changedHere bool, last map[string]any) (map[string]any, []string) {
	next, clashes := mergeHostSpecs(cur, optIDs, pl)
	if pl == nil {
		return next, nil
	}
	if len(last) > 0 {
		// 变配时存的键可能还是改名前的（2.3.x 导入后、重建前变配的），只改键，不按来源值翻译
		lastCopy := make(map[string]any, len(last))
		for k, v := range last {
			lastCopy[k] = v
		}
		last = translateHostSpecs(lastCopy, nil, pl)
	}
	resync := map[string]bool{"system_disk_perf": true, "data_disk_perf": true}
	for _, sd := range pl.Specs {
		if sd.InputType != "select" {
			resync[sd.Code] = true
		}
	}
	srcCopy := make(map[string]any, len(src))
	for k, v := range src {
		srcCopy[k] = v
	}
	fresh := translateHostSpecs(srcCopy, optIDs, pl)
	var notes []string
	for _, c := range clashes {
		// 导入以后在本平台动过的才会两个数不一样，哪个对只有人知道：保持现状，也不按来源重新取值
		delete(resync, c.code)
		notes = append(notes, fmt.Sprintf("%s 是 %v，改名前的键「%s」是 %v，两个数不一样，都没动", c.code, c.cur, c.oldKey, c.old))
	}
	keys := make([]string, 0, len(pl.Translate))
	for k := range pl.Translate {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		code := pl.Translate[k].Code
		if code == "" || !resync[code] {
			continue
		}
		delete(resync, code) // 几个键可能指向同一项，只看一次
		fv, ok := fresh[code]
		if !ok {
			continue
		}
		nv, had := next[code]
		same := had && fmt.Sprint(nv) == fmt.Sprint(fv)
		shown := "（空）"
		if had {
			shown = fmt.Sprint(nv)
		}
		switch {
		case changedHere && same:
			// 和备份一样，但本平台变配后不是这个值：被 2.4.0.0 的重建改回去了
			if lv, ok := last[code]; ok && fmt.Sprint(lv) != shown {
				next[code] = lv
				notes = append(notes, fmt.Sprintf("%s %s → %v（恢复成本平台最近一次变配后的值）", code, shown, lv))
			}
		case changedHere:
			notes = append(notes, fmt.Sprintf("%s 保留 %s（来源 %v）", code, shown, fv))
		case !same:
			next[code] = fv
			notes = append(notes, fmt.Sprintf("%s %s → %v", code, shown, fv))
		}
	}
	return next, notes
}

// translateHostSpecs 实例规格快照按商品的映射表翻译；返回进了开通参数的项不再留在规格里。
// optIDs 是实例在来源里选中的子项 id（键同 specs），按子项 id 取值的项优先用它。
func translateHostSpecs(specs map[string]any, optIDs map[string]int64, pl *specPlan) map[string]any {
	out, _ := mergeHostSpecs(specs, optIDs, pl)
	return out
}

// specClash 改名前后两个键上都有值、又不一样。
type specClash struct {
	code, oldKey string
	cur, old     any
}

// mergeHostSpecs 改键 + 翻译取值。改名前后两个键都在时：新键是空的或 0 才用旧键的值；两边一样就去掉旧键；
// 都有值又不一样的，两个键都原样留着、列进 clashes。不能拿旧键盖新键：新键上的值多半是客户在本平台
// 加过配置、付了钱的，盖掉就是悄悄改小。
func mergeHostSpecs(specs map[string]any, optIDs map[string]int64, pl *specPlan) (map[string]any, []specClash) {
	if pl == nil || len(pl.Translate) == 0 {
		return specs, nil
	}
	out := make(map[string]any, len(specs))
	var renamed []string
	for k, v := range specs {
		switch tr, ok := pl.Translate[k]; {
		case !ok:
			out[k] = v
		case tr.Code == k:
			out[k] = translateSpecValue(tr, k, v, optIDs)
		default:
			renamed = append(renamed, k)
		}
	}
	sort.Strings(renamed) // map 顺序是随机的，几个旧键指向同一项时结果要固定
	var clashes []specClash
	for _, k := range renamed {
		tr := pl.Translate[k]
		if tr.Code == "" { // 区域/节点等已在商品开通参数上，实例这份不再重复
			continue
		}
		old, cur := translateSpecValue(tr, k, specs[k], optIDs), out[tr.Code]
		switch {
		case specUnset(cur):
			out[tr.Code] = old
		case !specUnset(old) && fmt.Sprint(old) != fmt.Sprint(cur):
			out[k] = specs[k]
			clashes = append(clashes, specClash{code: tr.Code, oldKey: k, cur: cur, old: old})
		}
	}
	return out, clashes
}

// specUnset 这一项等于没填：没有、空串或 0。
func specUnset(v any) bool {
	s := fmt.Sprint(v)
	return v == nil || s == "" || s == "0"
}

func translateSpecValue(tr specTranslate, key string, v any, optIDs map[string]int64) any {
	if tr.BySubID && optIDs[key] > 0 {
		return strconv.FormatInt(optIDs[key], 10)
	}
	if nv, ok := tr.Values[fmt.Sprint(v)]; ok {
		return nv
	}
	return v
}

// tieredOption 写阶梯用：数值化后的取值。
type tieredOption struct {
	value float64
	raw   string
	price string
}

// selectTiers 一个下拉规格在某周期的阶梯：按取值数值升序，第 i 档区间 [v_i, v_{i+1})，固定费 = 该档价。
// priced=false：这个周期各档都是 0，不用建计价项；nonNumeric=true：有带价的档取值不是数字，没法表达。
// minQty：计价引擎把非正数取值抬成 min_quantity 再命中阶梯，有「0」档时必须是 0，否则 1
// （-1 =「无」这类会被抬成 1，仍落在 [-1, 下一档) 里）。
func selectTiers(sd specDef, cycle string) (opts []tieredOption, minQty int, priced, nonNumeric bool) {
	minQty = 1
	for _, o := range sd.Options {
		price := o.Prices[cycle]
		if price == "" {
			price = "0.00"
		}
		nonZero := !money.Parse(price).IsZero()
		if nonZero {
			priced = true
		}
		f, err := strconv.ParseFloat(o.Value, 64)
		if err != nil {
			if nonZero {
				nonNumeric = true
			}
			continue
		}
		if f == 0 {
			minQty = 0
		}
		opts = append(opts, tieredOption{value: f, raw: o.Value, price: price})
	}
	sort.SliceStable(opts, func(a, b int) bool { return opts[a].value < opts[b].value })
	return opts, minQty, priced, nonNumeric
}

// retireSpecTemplates 让商品现有的规格模板退场：软删，并把编码改成「原编码~old<id>」腾出唯一键
// （uk_st_product_code 含软删行，不改名就没法按原编码重建）。不硬删：实例配置表可能还引用着它们。
func (w *writer) retireSpecTemplates(tx pgx.Tx, productID int64) error {
	return w.exec(tx, `UPDATE spec_templates SET code = left(code, 40) || '~old' || id,
		deleted_at = COALESCE(deleted_at, NOW()), updated_at = NOW()
		WHERE product_id = $1 AND code NOT LIKE '%~old%'`, productID)
}

// writeSpecPlan 写规格模板 + 选项，再按商品已有的每张计价方案写规格计价项。
// 计价项打 metadata.source=migration，重建时只删这些，不动运营手加的。
func (w *writer) writeSpecPlan(tx pgx.Tx, productID int64, pl *specPlan, srcID int64) error {
	for i, sd := range pl.Specs {
		status := 1
		if sd.Hidden {
			status = 2 // spec_templates.status: 1启用 2停用
		}
		var minV, maxV, step any
		if sd.HasRange {
			minV, maxV, step = sd.Min, sd.Max, 1
		}
		tplID, err := w.insertID(tx, `INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, step, default_value, sort_order, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, false, $6, $7, $8, NULLIF($9, ''), $10, $11, NOW(), NOW()) RETURNING id`,
			productID, trunc(sd.Name, 60), sd.Code, sd.InputType, sd.Unit, minV, maxV, step, trunc(sd.defaultValue(), 60), i, status)
		if err != nil {
			return err
		}
		for j, o := range sd.Options {
			st := 1
			if o.Hidden {
				st = 0
			}
			if err := w.exec(tx, `INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status, created_at, updated_at)
				VALUES ($1, $2, $3, 1, $4, $5, NOW(), NOW())`,
				tplID, trunc(o.Label, 60), trunc(o.Value, 60), j, st); err != nil {
				return err
			}
		}
	}
	if w.opt.DryRun || tx == nil {
		return nil
	}
	rows, err := tx.Query(w.ctx, `SELECT id, COALESCE(billing_cycle, '') FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL`, productID)
	if err != nil {
		return err
	}
	type planRow struct {
		id    int64
		cycle string
	}
	var plans []planRow
	for rows.Next() {
		var r planRow
		if err := rows.Scan(&r.id, &r.cycle); err != nil {
			rows.Close()
			return err
		}
		r.cycle = storeCycle(r.cycle) // 关了自动迁移、还没跑升级迁移的站，方案里可能还是 semiannually（#116 R11）
		plans = append(plans, r)
	}
	rows.Close()
	warned := map[string]bool{}
	for _, plan := range plans {
		for i, sd := range pl.Specs {
			if sd.InputType != "select" {
				perUnit, tiers, priced := rangeTiers(sd, plan.cycle)
				if !priced {
					continue
				}
				// 引擎把非正数取值抬成 min_quantity：范围从 0 起时必须是 0，否则不加也收一份
				minQty := sd.Min
				if minQty < 0 {
					minQty = 0
				}
				if perUnit != "" {
					if err := w.exec(tx, `INSERT INTO pricing_items
						(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
						VALUES ($1, $2, $3, 'per_unit', $4, '0', $5, NULLIF($6, ''), $7, '{"source":"migration"}'::jsonb)`,
						plan.id, sd.Code, sd.Name, perUnit, minQty, sd.Unit, i); err != nil {
						return err
					}
					continue
				}
				itemID, err := w.insertID(tx, `INSERT INTO pricing_items
					(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
					VALUES ($1, $2, $3, 'tiered', '0', '0', $4, NULLIF($5, ''), $6, '{"source":"migration"}'::jsonb) RETURNING id`,
					plan.id, sd.Code, sd.Name, minQty, sd.Unit, i)
				if err != nil {
					return err
				}
				for _, tr := range tiers {
					var end any
					if tr.End != nil {
						end = *tr.End
					}
					if err := w.exec(tx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
						VALUES ($1, $2, $3, $4, $5)`, itemID, tr.Start, end, tr.Unit, tr.Flat); err != nil {
						return err
					}
				}
				continue
			}
			opts, minQty, priced, nonNumeric := selectTiers(sd, plan.cycle)
			if !priced {
				continue
			}
			if nonNumeric {
				if !warned[sd.Code] {
					warned[sd.Code] = true
					w.report.issue("warn", "products", srcID, fmt.Sprintf("「%s」的取值不是数字，计价引擎没法按档收费，这一项的加价请在计价页手填", sd.Name))
				}
				continue
			}
			itemID, err := w.insertID(tx, `INSERT INTO pricing_items
				(plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
				VALUES ($1, $2, $3, 'tiered', '0', '0', $4, NULLIF($5, ''), $6, '{"source":"migration"}'::jsonb) RETURNING id`,
				plan.id, sd.Code, sd.Name, minQty, sd.Unit, i)
			if err != nil {
				return err
			}
			for j, o := range opts {
				var end any
				if j+1 < len(opts) {
					end = opts[j+1].raw
				}
				if err := w.exec(tx, `INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
					VALUES ($1, $2, $3, '0', $4)`, itemID, o.raw, end, o.price); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
