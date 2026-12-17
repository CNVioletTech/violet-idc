package provisioner

// 从 v10 上游商品拉可选配置项，供本地商品建规格模板。
//
// 云主机/物理机（mf_cloud / mf_dcim）的配置在下单页接口里：
//
//	GET console/v1/product/{pid}/re<模块>/order_page?is_downstream=1
//	  → data.cpu[{id,value}] / memory[] / system_disk[] / data_center[].city[].area[].line[]
//	GET console/v1/product/{pid}/re<模块>/image?data_center_id=&line_id=  → 镜像分组
//	POST console/v1/product/{pid}/re<模块>/duration                       → 计费周期
//	GET console/v1/product/{pid}/re<模块>/line/{line_id}                  → 该线路的带宽/IP 档位
//
// 通用产品（idcsmart_common）的配置项在 reserver 的 configoption 接口里。

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

// ListProductSpecs 实现 plugin.ProductSpecSource。
func (p *zjmfPlugin) ListProductSpecs(ctx context.Context, params map[string]any) ([]plugin.ProductSpec, error) {
	specs, _, err := p.listSpecs(ctx, params)
	return specs, err
}

// listSpecs 同 ListProductSpecs，顺带回上游的磁盘配置行（云主机才有），算价时按容量补磁盘类型用。
func (p *zjmfPlugin) listSpecs(ctx context.Context, params map[string]any) ([]plugin.ProductSpec, diskOptions, error) {
	c, err := p.api()
	if err != nil {
		return nil, diskOptions{}, err
	}
	pid := strings.TrimSpace(anyToStr(params["upstream_product_id"]))
	if pid == "" {
		return nil, diskOptions{}, fmt.Errorf("zjmf: 商品未配置上游商品 id")
	}
	mod := p.moduleFor(ctx, params, "")
	if !isVMModule(mod) {
		specs, err := p.commonProductSpecs(ctx, pid)
		return specs, diskOptions{}, err
	}
	base := "console/v1/product/" + pid + "/re" + mod
	page, err := c.Call(ctx, http.MethodGet, base+"/order_page", map[string]any{"is_downstream": 1})
	if err != nil {
		return nil, diskOptions{}, err
	}
	if !page.OK() {
		return nil, diskOptions{}, page.Error("zjmf: 读取上游下单页失败")
	}
	specs := p.vmSpecs(ctx, c, base, page)
	return specs, diskOptionsOf(page), nil
}

// vmSpecs 云主机/物理机下单页 → 规格。
func (p *zjmfPlugin) vmSpecs(ctx context.Context, c *mfapi.Client, base string, page *mfapi.Response) []plugin.ProductSpec {
	var out []plugin.ProductSpec

	// 区域与线路（区域藏在 data_center[].city[].area[]）
	areaOpts, lineOpts, firstArea, firstLine := []plugin.ProductSpecOption{}, []plugin.ProductSpecOption{}, "", ""
	for _, dcAny := range page.List("data", "data_center") {
		dc, _ := dcAny.(map[string]any)
		cities, _ := dc["city"].([]any)
		for _, cityAny := range cities {
			city, _ := cityAny.(map[string]any)
			areas, _ := city["area"].([]any)
			for _, areaAny := range areas {
				area, _ := areaAny.(map[string]any)
				id := anyToStr(area["id"])
				if id == "" {
					continue
				}
				label := strings.TrimSpace(anyToStr(city["name"]) + " " + anyToStr(area["name"]))
				areaOpts = append(areaOpts, plugin.ProductSpecOption{Label: label, Value: id})
				if firstArea == "" {
					firstArea = id
				}
				lines, _ := area["line"].([]any)
				for _, lnAny := range lines {
					ln, _ := lnAny.(map[string]any)
					lid := anyToStr(ln["id"])
					if lid == "" {
						continue
					}
					lineOpts = append(lineOpts, plugin.ProductSpecOption{Label: anyToStr(ln["name"]), Value: lid})
					if firstLine == "" {
						firstLine = lid
					}
				}
			}
		}
	}
	if len(areaOpts) > 0 {
		out = append(out, plugin.ProductSpec{Code: "data_center_id", Name: "区域", Type: "select", Options: areaOpts, Default: firstArea})
	}
	if len(lineOpts) > 0 {
		out = append(out, plugin.ProductSpec{Code: "line_id", Name: "线路", Type: "select", Options: lineOpts, Default: firstLine})
	}
	// CPU / 内存 / 系统盘。CPU 上游只有固定档位（{id,value}）；内存、系统盘和数据盘一样
	// 有三种形态（order_page 的 type）：radio 固定档位（value）、step / total 区间
	// （min_value / max_value / step，value 恒为 0）。此前只认 value，客户 V10 按区间配的
	// 系统盘同步下来成了一排「0GB」（内测反馈）。区间型给成数字输入。
	memUnit := strings.ToUpper(strings.TrimSpace(page.Str("data", "config", "memory_unit")))
	if memUnit == "" {
		memUnit = "GB"
	}
	// 上游开了「磁盘大小购买限制」时，区间型磁盘容量必须是这个值的整数倍
	diskMultiple := 0.0
	if page.Str("data", "config", "disk_range_limit_switch") == "1" {
		diskMultiple = anyToFloat(page.Get("data", "config", "disk_range_limit"))
	}
	for _, it := range []struct{ key, name, unit, upstream string }{
		{"cpu", "CPU", "核", ""}, {"memory", "内存", memUnit, ""},
		// 系统盘上游收的是嵌套结构 system_disk[size]，本地 code 单独取名避免歧义
		{"system_disk", "系统盘", "GB", "system_disk.size"},
	} {
		code := it.key
		if it.upstream != "" {
			code = strings.ReplaceAll(it.upstream, ".", "_")
		}
		sp, ok := rangeSpec(page.List("data", it.key), code, it.name, it.unit)
		if !ok {
			continue
		}
		sp.UpstreamKey = it.upstream
		if it.key == "system_disk" {
			alignDiskRange(&sp, diskMultiple)
		}
		out = append(out, sp)
	}
	// 数据盘：可加可不加。上游要的是数组 data_disk[0][size]；「不加」在下单时不发这个键
	// （见 applySpecMap 对 data_disk 的处理），发 0 上游会报「数据盘配置不存在」。
	// 上游数据盘配置有三种形态（order_page 的 data_disk[].type）：radio 固定档位（value）、
	// step / total 区间（min_value / max_value / step）。此前只认 radio，客户的 V10 用区间配的
	// 数据盘就"同步不到"（内测反馈）。区间型给成数字输入，0 = 不加。
	if sp, ok := rangeSpec(page.List("data", "data_disk"), "data_disk_size", "数据盘", "GB"); ok {
		sp.UpstreamKey = "data_disk.0.size"
		alignDiskRange(&sp, diskMultiple)
		if sp.Type == "select" {
			sp.Options = append([]plugin.ProductSpecOption{{Label: "不加", Value: "0"}}, sp.Options...)
			sp.Default = "0"
		} else {
			sp.Min = 0 // 0 = 不加数据盘（下单时不发这个键）
			sp.Default = "0"
		}
		out = append(out, sp)
	}
	// 镜像
	if firstArea != "" {
		img, err := c.Call(ctx, http.MethodGet, base+"/image", map[string]any{
			"is_downstream": 1, "data_center_id": firstArea, "line_id": firstLine,
		})
		if err == nil && img.OK() {
			var opts []plugin.ProductSpecOption
			for _, gAny := range img.List("data", "list") {
				g, _ := gAny.(map[string]any)
				imgs, _ := g["image"].([]any)
				for _, iAny := range imgs {
					im, _ := iAny.(map[string]any)
					id := anyToStr(im["id"])
					if id == "" {
						continue
					}
					opts = append(opts, plugin.ProductSpecOption{Label: anyToStr(im["name"]), Value: id})
				}
			}
			if len(opts) > 0 {
				def := opts[0].Value
				out = append(out, plugin.ProductSpec{Code: "image_id", Name: "操作系统", Type: "select", Options: opts, Default: def})
			}
		}
	}
	// 带宽 / 附加IP：按线路读档位。峰值带宽和独享带宽这类线路的带宽范围、
	// 单价都不一样，各线路的配置不同时每条线路各出一项，用 When{line_id} 标明
	// 只在选了该线路时显示（内测反馈：切到独享带宽，带宽档位纹丝不动、也加不上去）。
	out = append(out, p.lineSpecs(ctx, c, base, lineOpts)...)
	return out
}

// commonProductSpecs 通用产品（idcsmart_common）的配置项。
func (p *zjmfPlugin) commonProductSpecs(ctx context.Context, pid string) ([]plugin.ProductSpec, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	r, err := c.Call(ctx, http.MethodGet, "console/v1/reidcsmart_common/product/"+pid+"/configoption", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 读取上游配置项失败")
	}
	var out []plugin.ProductSpec
	for _, oAny := range r.List("data", "configoptions") {
		o, _ := oAny.(map[string]any)
		code := anyToStr(o["id"])
		if code == "" {
			continue
		}
		spec := plugin.ProductSpec{Code: code, Name: anyToStr(o["option_name"]), Type: "select"}
		subs, _ := o["subs"].([]any)
		for _, sAny := range subs {
			s, _ := sAny.(map[string]any)
			val := anyToStr(s["id"])
			if val == "" {
				continue
			}
			spec.Options = append(spec.Options, plugin.ProductSpecOption{Label: anyToStr(s["option_name"]), Value: val})
		}
		if len(spec.Options) > 0 {
			spec.Default = spec.Options[0].Value
			out = append(out, spec)
		}
	}
	return out, nil
}

// lineSpecs 读每条线路的带宽 / 附加IP 档位，合并成规格。
func (p *zjmfPlugin) lineSpecs(ctx context.Context, c *mfapi.Client, base string, lines []plugin.ProductSpecOption) []plugin.ProductSpec {
	type item struct{ key, code, name, unit string }
	items := []item{{"bw", "bw", "带宽", "Mbps"}, {"ip", "ip_num", "附加IP", "个"}}
	type variant struct {
		lineID string
		spec   plugin.ProductSpec
	}
	byItem := map[string][]variant{}
	for _, ln := range lines {
		r, err := c.Call(ctx, http.MethodGet, base+"/line/"+ln.Value, map[string]any{"is_downstream": 1})
		if err != nil || !r.OK() {
			continue
		}
		for _, it := range items {
			sp, ok := rangeSpec(r.List("data", it.key), it.code, it.name, it.unit)
			if ok {
				byItem[it.key] = append(byItem[it.key], variant{ln.Value, sp})
			}
		}
	}
	var out []plugin.ProductSpec
	for _, it := range items {
		vs := byItem[it.key]
		if len(vs) == 0 {
			continue
		}
		// 各线路配置一样（或只有一条线路）：一项就够，不带条件
		same := true
		for _, v := range vs[1:] {
			if specSignature(v.spec) != specSignature(vs[0].spec) {
				same = false
				break
			}
		}
		if same {
			out = append(out, vs[0].spec)
			continue
		}
		for k, v := range vs {
			sp := v.spec
			sp.UpstreamKey = it.code
			if k > 0 {
				sp.Code = it.code + "_l" + v.lineID
			}
			sp.When = map[string]string{"line_id": v.lineID}
			out = append(out, sp)
		}
	}
	return out
}

// rangeSpec 把上游一个配置项的档位列表（radio=单选值 / step、total=区间）合成一项规格：
// 有区间就是数值输入（取所有区间的最小/最大），只有单选值就是下拉。
//
// 区间可以有多段（1-10M 一个单价、11-100M 另一个单价），每段的边界留在 Segments 里：
// 上游 step 型的价是分段累加的，算价要按段采样才能换算成本地阶梯（见 zjmf_catalog.go）。
func rangeSpec(list []any, code, name, unit string) (plugin.ProductSpec, bool) {
	var opts []plugin.ProductSpecOption
	var segs []plugin.SpecSegment
	minV, maxV, step := 0.0, 0.0, 0.0
	hasRange := false
	seen := map[string]bool{}
	for _, bAny := range list {
		b, _ := bAny.(map[string]any)
		typ := strings.ToLower(anyToStr(b["type"]))
		lo, hi, st, val := anyToFloat(b["min_value"]), anyToFloat(b["max_value"]), anyToFloat(b["step"]), anyToFloat(b["value"])
		switch {
		case typ == "radio" || hi <= 0:
			if val <= 0 {
				continue
			}
			v := fmtNum(val)
			if !seen[v] {
				seen[v] = true
				opts = append(opts, plugin.ProductSpecOption{Label: v + unit, Value: v})
			}
		default: // step / total：区间
			if lo < 1 {
				lo = 1 // 上游算价也按 max(1, min_value) 起算（OptionModel::matchOptionDurationPrice）
			}
			if hi < lo {
				continue
			}
			if !hasRange || lo < minV {
				minV = lo
			}
			if hi > maxV {
				maxV = hi
			}
			if st > 0 && (step == 0 || st < step) {
				step = st
			}
			segs = append(segs, plugin.SpecSegment{Min: lo, Max: hi, Step: st})
			hasRange = true
		}
	}
	if hasRange {
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].Min < segs[j].Min })
		for _, o := range opts { // 单选值也并进区间
			v := anyToFloat(o.Value)
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		if minV <= 0 {
			minV = 1
		}
		return plugin.ProductSpec{Code: code, Name: name, Unit: unit, Type: "number", Min: minV, Max: maxV, Step: step, Default: fmtNum(minV), Segments: segs}, true
	}
	if len(opts) == 0 {
		return plugin.ProductSpec{}, false
	}
	sort.Slice(opts, func(i, j int) bool { return anyToFloat(opts[i].Value) < anyToFloat(opts[j].Value) })
	return plugin.ProductSpec{Code: code, Name: name, Unit: unit, Type: "select", Options: opts, Default: opts[0].Value}, true
}

// specSignature 规格的档位签名，用来判断各线路给的配置是不是一样。
func specSignature(sp plugin.ProductSpec) string {
	var b strings.Builder
	b.WriteString(sp.Type + "|" + fmtNum(sp.Min) + "-" + fmtNum(sp.Max) + "/" + fmtNum(sp.Step))
	for _, sg := range sp.Segments {
		b.WriteString("|" + fmtNum(sg.Min) + "-" + fmtNum(sg.Max))
	}
	for _, o := range sp.Options {
		b.WriteString("|" + o.Value)
	}
	return b.String()
}

// alignDiskRange 上游开了「磁盘大小购买限制」（config.disk_range_limit）时，区间型磁盘的容量
// 必须是该值的整数倍——OptionModel::matchOption 对 value % disk_range_limit != 0 直接判不匹配。
// 各段两端收进倍数、步长取倍数，算价采样点与购买页输入才都落在上游认的值上。
// 固定档位（select）是上游后台逐个填的值，不受这条限制。
func alignDiskRange(sp *plugin.ProductSpec, multiple float64) {
	if multiple <= 0 || sp.Type != "number" || len(sp.Segments) == 0 {
		return
	}
	stepOf := func(st float64) float64 {
		if st < multiple || math.Mod(st, multiple) != 0 {
			return multiple
		}
		return st
	}
	var segs []plugin.SpecSegment
	for _, sg := range sp.Segments {
		lo, hi := math.Ceil(sg.Min/multiple)*multiple, math.Floor(sg.Max/multiple)*multiple
		if hi < lo {
			continue // 这一段里没有一个合法容量
		}
		segs = append(segs, plugin.SpecSegment{Min: lo, Max: hi, Step: stepOf(sg.Step)})
	}
	if len(segs) == 0 {
		return // 上游配置本身就买不了，原样留着让上游报错
	}
	sp.Segments = segs
	sp.Min, sp.Max = segs[0].Min, segs[0].Max
	for _, sg := range segs[1:] {
		sp.Max = math.Max(sp.Max, sg.Max)
	}
	sp.Step = stepOf(sp.Step)
	sp.Default = fmtNum(sp.Min)
}

// diskOption 上游一行磁盘配置（order_page 的 system_disk[] / data_disk[]）。
type diskOption struct {
	radio    bool
	value    float64 // radio 型的容量
	lo, hi   float64 // step / total 型的区间
	diskType string  // other_config.disk_type，上游后台可不填
}

// diskOptions 上游系统盘 / 数据盘的配置行。下单、算价时按容量反查磁盘类型用（见 fill）。
type diskOptions struct{ system, data []diskOption }

func diskOptionsOf(page *mfapi.Response) diskOptions {
	parse := func(list []any) []diskOption {
		var out []diskOption
		for _, rowAny := range list {
			row, _ := rowAny.(map[string]any)
			if row == nil {
				continue
			}
			other, _ := row["other_config"].(map[string]any)
			typ := strings.ToLower(anyToStr(row["type"]))
			hi := anyToFloat(row["max_value"])
			out = append(out, diskOption{
				radio:    typ == "radio" || hi <= 0,
				value:    anyToFloat(row["value"]),
				lo:       anyToFloat(row["min_value"]),
				hi:       hi,
				diskType: strings.TrimSpace(anyToStr(other["disk_type"])),
			})
		}
		return out
	}
	return diskOptions{system: parse(page.List("data", "system_disk")), data: parse(page.List("data", "data_disk"))}
}

// diskTypeFor 容量落在哪一行就用哪一行的磁盘类型：radio 按值、区间按 [min, max]，
// 与上游 OptionModel::matchOption 的口径一致。多种类型都装得下时取第一行（上游下单页的默认顺序）。
func diskTypeFor(rows []diskOption, size float64) string {
	for _, r := range rows {
		if (r.radio && r.value == size) || (!r.radio && size >= r.lo && size <= r.hi) {
			return r.diskType
		}
	}
	return ""
}

// fill 给上游配置里的系统盘 / 数据盘补上磁盘类型。
//
// 上游磁盘行可以配「磁盘类型」（other_config.disk_type，如 SSD）。下单 / 算价时
// system_disk[disk_type]、data_disk[i][disk_type] 不传，上游按空串去匹配，配了类型的行
// 一行也对不上，报「系统盘配置不存在」。本地规格只有容量，类型按容量从上游的行里反查；
// 已经带了类型的不动，反查不到的也不动（交给上游报它自己的错）。
func (d diskOptions) fill(cfg map[string]any) {
	set := func(disk map[string]any, rows []diskOption) {
		if disk == nil || strings.TrimSpace(anyToStr(disk["disk_type"])) != "" {
			return
		}
		size := anyToFloat(disk["size"])
		if size <= 0 {
			return
		}
		if t := diskTypeFor(rows, size); t != "" {
			disk["disk_type"] = t
		}
	}
	if sys, ok := cfg["system_disk"].(map[string]any); ok {
		set(sys, d.system)
	}
	// 数据盘是数组：规格映射写出来的是 {"0": {size}}，也可能是固定配置里的 JSON 数组
	switch dd := cfg["data_disk"].(type) {
	case map[string]any:
		for _, v := range dd {
			m, _ := v.(map[string]any)
			set(m, d.data)
		}
	case []any:
		for _, v := range dd {
			m, _ := v.(map[string]any)
			set(m, d.data)
		}
	}
}

// typed 上游有没有给磁盘配类型；都没配就不用补。
func (d diskOptions) typed() bool {
	for _, rows := range [][]diskOption{d.system, d.data} {
		for _, r := range rows {
			if r.diskType != "" {
				return true
			}
		}
	}
	return false
}
