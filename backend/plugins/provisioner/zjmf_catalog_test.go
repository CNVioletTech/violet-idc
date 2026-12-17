package provisioner

import (
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/shopspring/decimal"
)

// fakeV10Opts 假上游的可选形态，覆盖真机上踩到的几种配价方式。
type fakeV10Opts struct {
	// tieredBW 两条线路的带宽都分段配价（v10 step 型，分段累加）：
	// 峰值带宽 1-10M 每 M 5、11-100M 每 M 2；独享带宽 1-50M 每 M 3、51-200M 每 M 1（月付；年付 ×10）
	tieredBW bool
	// rangeDataDisk 数据盘是区间型 step 10-500GB 步长 10、每 GB 30（月付）——v10 从 min_value 起累加
	rangeDataDisk bool
	// noKeyDataDisk 数据盘那行不带 key（老版 / 免费盘兼容分支只有 name="1个数据盘"）
	noKeyDataDisk bool
	// rangeSysDisk 系统盘是区间型、两段：20-100GB 每 GB 1、101-500GB 每 GB 0.5（月付，step 分段累加）。
	// 内测客户的 V10 就是这么配的，同步下来成了两个「0GB」
	rangeSysDisk bool
	// diskType 系统盘 / 数据盘行都配了磁盘类型（other_config.disk_type）：
	// 算价不带同样的 disk_type 一律「配置不存在」（上游按空串匹配）
	diskType string
	// diskMultiple 上游开了「磁盘大小购买限制」：区间型磁盘容量必须是它的整数倍
	diskMultiple int
	// memoryUnit 上游内存单位（config.memory_unit），空 = 不回这个字段
	memoryUnit string
	// dropBW 算价结果里不回带宽行
	dropBW bool
	// durationPrice 周期接口回的 price，周期 id → 价；不设回 0.00。新口径下这个数**不用**
	durationPrice map[string]string
	// durationName 算价结果里「时长」行的名字（随上游账号语言：时长 / 時長 / Duration）；空 = 时长
	durationName string
	// durationBase 「时长」行的价（魔方后台的周期基础价），周期 id → 价；不设回 0.00
	durationBase map[string]string
	// noStdBasis 上游不认 price_basis（老版本）：带这个参数的算价直接报错。
	// 真机上老版本是"忽略这个参数、照回成本价"，那种情况插件当成支持（数值相同不算不支持）；
	// 这里模拟的是明确报错那一档。
	noStdBasis bool
}

// stdFactor 标准价 = 成本价 × 2（即成本价是标准价的五折）。取整数倍是为了两位小数精确，
// 阶梯单价（0.10/M）打折后也不会出现第三位小数把对账算式弄糊。
var stdFactor = decimal.NewFromInt(2)

// fakeV10Config 一份发给假上游算价的配置（都是表单里的字符串；dataDisk 空 = 不加）。
type fakeV10Config struct {
	cpu, memory, sysDisk, image, dataDisk, line, bw string
	sysDiskType, dataDiskType                       string // 磁盘类型（system_disk[disk_type] / data_disk[0][disk_type]）
}

// sysDiskSegs 区间型系统盘的分段（rangeSysDisk）。
var sysDiskSegs = []v10StepSegment{{20, 100, 1}, {101, 500, 0.5}}

// fakeV10Preview 假上游的算价：回 preview 各行（含「时长」行）；配置不存在时回错误信息。
// 单独拆出来是为了让测试能算"上游按这份配置的绝对价"，与插件给出的 整机价+Σ差价 对账。
func (o fakeV10Opts) fakeV10Preview(cyc string, cfg fakeV10Config) ([]map[string]any, string) {
	return o.fakeV10PreviewBasis(cyc, cfg, false)
}

// fakeV10PreviewBasis std=true 时回标准价（未打客户等级折扣的官网价）那一份。
func (o fakeV10Opts) fakeV10PreviewBasis(cyc string, cfg fakeV10Config, std bool) ([]map[string]any, string) {
	preview, msg := o.fakeV10PreviewCost(cyc, cfg)
	if msg != "" || !std {
		return preview, msg
	}
	out := make([]map[string]any, 0, len(preview))
	for _, it := range preview {
		row := map[string]any{}
		for k, v := range it {
			row[k] = v
		}
		row["price"] = money.Parse(anyToStr(it["price"])).Mul(stdFactor).StringFixed(2)
		out = append(out, row)
	}
	return out, ""
}

func (o fakeV10Opts) fakeV10PreviewCost(cyc string, cfg fakeV10Config) ([]map[string]any, string) {
	cycleMul := map[string]decimal.Decimal{"37": decimal.NewFromInt(1), "40": decimal.NewFromInt(10)}
	bwSegs := map[string][]v10StepSegment{ // 线路 id → 分段
		"1": {{1, 10, 5}, {11, 100, 2}},
		"2": {{1, 50, 3}, {51, 200, 1}},
	}
	price := map[string]map[string]string{ // key/value → cycle → price
		"cpu/1": {"37": "18.00", "40": "180.00"}, "cpu/2": {"37": "36.00", "40": "360.00"}, "cpu/4": {"37": "72.00", "40": "720.00"},
		"memory/1": {"37": "18.00", "40": "180.00"}, "memory/2": {"37": "36.00", "40": "360.00"},
		"system_disk/30": {"37": "30.00", "40": "300.00"},
		"data_disk/50":   {"37": "50.00", "40": "500.00"},
		"image/262":      {"37": "0.00", "40": "0.00"},
	}
	bwUnit := map[string]string{"37": "0.10", "40": "1.00"}
	get := func(key, val string) string {
		if m, ok := price[key+"/"+val]; ok {
			return m[cyc]
		}
		return ""
	}
	var preview []map[string]any
	add := func(name, key, value, pr string) {
		preview = append(preview, map[string]any{"name": name, "value": value, "price": pr, "key": key})
	}
	durName := o.durationName
	if durName == "" {
		durName = "时长"
	}
	durBase := "0.00"
	if v, ok := o.durationBase[cyc]; ok {
		durBase = v
	}
	preview = append(preview, map[string]any{"name": durName, "value": "月", "price": durBase})
	// 区间型磁盘容量合不合法：落在区间里、满足「磁盘大小购买限制」（OptionModel::matchOption）
	diskOK := func(size, lo, hi float64) bool {
		return size >= lo && size <= hi && (o.diskMultiple <= 0 || int(size)%o.diskMultiple == 0)
	}
	for _, it := range []struct{ key, name, v string }{
		{"cpu", "CPU", cfg.cpu}, {"memory", "内存", cfg.memory}, {"system_disk", "系统盘", cfg.sysDisk}, {"image", "操作系统", cfg.image},
	} {
		pr := get(it.key, it.v)
		if it.key == "system_disk" {
			if o.rangeSysDisk {
				pr = ""
				if size := anyToFloat(it.v); diskOK(size, 20, 500) {
					pr = v10StepPrice(sysDiskSegs, size).Mul(cycleMul[cyc]).StringFixed(2)
				}
			}
			if cfg.sysDiskType != o.diskType {
				pr = "" // 上游按 disk_type 过滤配置行，类型对不上就是没有这一行
			}
		}
		if pr == "" {
			return nil, it.name + "配置不存在: " + it.v
		}
		add(it.name, it.key, it.v, pr)
	}
	// 数据盘可不加：不发就没有这一项；发 0 上游报错（真机行为）
	if dd := cfg.dataDisk; dd != "" {
		pr := get("data_disk", dd)
		if o.rangeDataDisk {
			size := anyToFloat(dd)
			if !diskOK(size, 10, 500) || int(size)%10 != 0 {
				pr = ""
			} else {
				pr = v10StepPrice([]v10StepSegment{{10, 500, 30}}, size).Mul(cycleMul[cyc]).StringFixed(2)
			}
		}
		if cfg.dataDiskType != o.diskType {
			pr = ""
		}
		if pr == "" {
			return nil, "数据盘配置不存在"
		}
		if o.noKeyDataDisk {
			preview = append(preview, map[string]any{"name": "1个数据盘", "value": dd + "GB", "price": pr})
		} else {
			add("1个数据盘", "data_disk", dd, pr)
		}
	}
	bw := anyToFloat(cfg.bw)
	bwPrice := money2(bw * anyToFloat(bwUnit[cyc]))
	if o.tieredBW {
		segs := bwSegs[cfg.line]
		if bw < 1 || bw > segs[len(segs)-1].hi {
			return nil, "带宽配置不存在"
		}
		bwPrice = v10StepPrice(segs, bw).Mul(cycleMul[cyc]).StringFixed(2)
	}
	if !o.dropBW {
		add("带宽", "bw", cfg.bw, bwPrice)
	}
	return preview, ""
}

// fakeV10Total 假上游按这份配置的绝对整机价（= 各行之和，真机 data.price 就是这么来的）。
func (o fakeV10Opts) fakeV10Total(cyc string, cfg fakeV10Config) decimal.Decimal {
	return o.fakeV10TotalBasis(cyc, cfg, false)
}

func (o fakeV10Opts) fakeV10TotalBasis(cyc string, cfg fakeV10Config, std bool) decimal.Decimal {
	preview, msg := o.fakeV10PreviewBasis(cyc, cfg, std)
	if msg != "" {
		panic(msg)
	}
	total := decimal.Zero
	for _, it := range preview {
		total = total.Add(money.Parse(anyToStr(it["price"])))
	}
	return total
}

// v10StepSegment v10 step 型档位的一段：[lo, hi] 每单位 unit。
type v10StepSegment struct{ lo, hi, unit float64 }

// v10StepPrice 照抄 OptionModel::matchOptionDurationPrice 的分段累加：
// 整段 (max-min+1)×price 累加，末段 (value-min+1)×price。
func v10StepPrice(segs []v10StepSegment, value float64) decimal.Decimal {
	total := decimal.Zero
	for _, sg := range segs {
		if value < sg.lo {
			continue
		}
		unit := decimal.NewFromFloat(sg.unit)
		if value > sg.hi {
			total = total.Add(unit.Mul(decimal.NewFromFloat(sg.hi - sg.lo + 1)))
		} else {
			total = total.Add(unit.Mul(decimal.NewFromFloat(value - sg.lo + 1)))
		}
	}
	return total
}

// 假的 v10 上游：一个云主机商品，CPU 1/2/4 核、内存 1/2 GB、系统盘 30GB、
// 带宽 1~100 Mbps 每 Mbps 0.10、两个周期。价格表按 v10 的存法：部件 × 周期。
func newFakeV10Catalog(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	return newFakeV10CatalogOpts(t, fakeV10Opts{})
}

func newFakeV10CatalogOpts(t *testing.T, o fakeV10Opts) (*httptest.Server, *[]string) {
	t.Helper()
	calls := &[]string{}
	bwSegs := map[string][]v10StepSegment{ // 线路 id → 分段（line 接口按它报区间）
		"1": {{1, 10, 5}, {11, 100, 2}},
		"2": {{1, 50, 3}, {51, 200, 1}},
	}
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := sonic.Marshal(v)
		_, _ = w.Write(b)
	}
	var callsMu sync.Mutex // 各周期并行算价，假上游要能被并发调
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		callsMu.Lock()
		*calls = append(*calls, r.Method+" "+r.URL.Path)
		callsMu.Unlock()
		p := r.URL.Path
		switch {
		case p == "/api/v1/auth":
			write(w, map[string]any{"status": 200, "data": map[string]any{"jwt": "J1"}})
		case p == "/api/v1/product/4":
			write(w, map[string]any{"status": 200, "data": map[string]any{"product": map[string]any{
				"id": 4, "name": "魔方云-示例", "description": "测试机", "price": "76.00", "cycle": "月"}}})
		case strings.HasSuffix(p, "/remf_cloud/order_page"):
			write(w, map[string]any{"status": 200, "data": map[string]any{
				"data_center": []any{map[string]any{"id": 1, "name": "中国", "city": []any{map[string]any{"name": "上海", "area": []any{
					map[string]any{"id": 1, "name": "示例", "line": []any{
						map[string]any{"id": 1, "name": "峰值带宽"}, map[string]any{"id": 2, "name": "独享带宽"}}}}}}}},
				"cpu":    []any{map[string]any{"id": 1, "value": 1}, map[string]any{"id": 2, "value": 2}, map[string]any{"id": 3, "value": 4}},
				"memory": []any{map[string]any{"id": 4, "value": 1}, map[string]any{"id": 5, "value": 2}},
				"system_disk": func() []any {
					other := map[string]any{"disk_type": o.diskType, "store_id": ""}
					if o.rangeSysDisk {
						// 区间型：value 恒 0，真值在 min_value / max_value
						return []any{
							map[string]any{"id": 6, "type": "step", "value": 0, "min_value": 20, "max_value": 100, "step": 1, "other_config": other},
							map[string]any{"id": 8, "type": "step", "value": 0, "min_value": 101, "max_value": 500, "step": 1, "other_config": other},
						}
					}
					return []any{map[string]any{"id": 6, "type": "radio", "value": 30, "other_config": other}}
				}(),
				"data_disk": func() []any {
					other := map[string]any{"disk_type": o.diskType, "store_id": ""}
					if o.rangeDataDisk {
						return []any{map[string]any{"id": 7, "type": "step", "value": 0, "min_value": 10, "max_value": 500, "step": 10, "other_config": other}}
					}
					return []any{map[string]any{"id": 7, "type": "radio", "value": 50, "other_config": other}}
				}(),
				"config": func() map[string]any {
					cfg := map[string]any{"disk_range_limit_switch": 0, "disk_range_limit": 0}
					if o.diskMultiple > 0 {
						cfg["disk_range_limit_switch"], cfg["disk_range_limit"] = 1, o.diskMultiple
					}
					if o.memoryUnit != "" {
						cfg["memory_unit"] = o.memoryUnit
					}
					return cfg
				}(),
			}})
		case strings.HasSuffix(p, "/remf_cloud/image"):
			write(w, map[string]any{"status": 200, "data": map[string]any{"list": []any{
				map[string]any{"id": 9, "name": "CentOS", "image": []any{map[string]any{"id": 262, "name": "CentOS 7"}}}}}})
		case strings.Contains(p, "/remf_cloud/line/"):
			// 两条线路带宽范围不同（真实上游：峰值带宽 1-100M，独享带宽 1-50M）
			max := 100
			lineID := "1"
			if strings.HasSuffix(p, "/line/2") {
				max, lineID = 50, "2"
			}
			bw := []any{map[string]any{"type": "step", "value": 0, "min_value": 1, "max_value": max, "step": 1}}
			if o.tieredBW {
				bw = nil
				for _, sg := range bwSegs[lineID] {
					bw = append(bw, map[string]any{"type": "step", "value": 0, "min_value": sg.lo, "max_value": sg.hi, "step": 1})
				}
			}
			write(w, map[string]any{"status": 200, "data": map[string]any{"bill_type": "bw", "bw": bw}})
		case strings.HasSuffix(p, "/remf_cloud/duration"):
			if r.Form.Get("is_downstream") != "1" {
				write(w, map[string]any{"status": 400, "msg": "not downstream"})
				return
			}
			dp := func(id string) string {
				if v, ok := o.durationPrice[id]; ok {
					return v
				}
				return "0.00"
			}
			write(w, map[string]any{"status": 200, "data": []any{
				map[string]any{"id": 37, "name": "月", "num": 1, "unit": "month", "price": dp("37")},
				map[string]any{"id": 40, "name": "年", "num": 12, "unit": "month", "price": dp("40")},
			}})
		case strings.HasSuffix(p, "/config_option"):
			if r.Header.Get("Authorization") != "Bearer J1" {
				write(w, map[string]any{"status": 401, "msg": "login_expired"})
				return
			}
			f := r.Form
			if f.Get("config_options[network_type]") != "normal" {
				write(w, map[string]any{"status": 400, "msg": "未定义数组索引: network_type"})
				return
			}
			basis := f.Get("price_basis")
			if basis != "" && basis != "agent" && basis != "standard" {
				write(w, map[string]any{"status": 400, "msg": "price_basis 只能是 standard 或 agent"})
				return
			}
			if basis == "standard" && o.noStdBasis {
				// 老上游：校验器里根本没有这个参数
				write(w, map[string]any{"status": 400, "msg": "参数错误: price_basis"})
				return
			}
			cyc := f.Get("config_options[duration_id]")
			preview, msg := o.fakeV10PreviewBasis(cyc, fakeV10Config{
				cpu: f.Get("config_options[cpu]"), memory: f.Get("config_options[memory]"),
				sysDisk: f.Get("config_options[system_disk][size]"), image: f.Get("config_options[image_id]"),
				dataDisk: f.Get("config_options[data_disk][0][size]"), line: f.Get("config_options[line_id]"), bw: f.Get("config_options[bw]"),
				sysDiskType:  f.Get("config_options[system_disk][disk_type]"),
				dataDiskType: f.Get("config_options[data_disk][0][disk_type]"),
			}, basis == "standard")
			if msg != "" {
				write(w, map[string]any{"status": 400, "msg": msg})
				return
			}
			// 整机价 = 各部件之和（真机 data.price 就是这么来的）
			total := decimal.Zero
			for _, it := range preview {
				total = total.Add(money.Parse(anyToStr(it["price"])))
			}
			write(w, map[string]any{"status": 200, "data": map[string]any{"price": total.StringFixed(2), "preview": preview}})
		default:
			write(w, map[string]any{"status": 404, "msg": "no route " + p})
		}
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func money2(f float64) string { return fmtNum(float64(int64(f*100+0.5)) / 100) }

func TestZJMF_GetUpstreamProduct(t *testing.T) {
	srv, calls := newFakeV10Catalog(t)
	p := &zjmfPlugin{cfgOverride: map[string]string{
		"base_url": srv.URL, "username": "buyer@test.local", "api_token": "tok32",
	}}
	up, err := p.GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatalf("GetUpstreamProduct: %v", err)
	}
	if up.Name != "魔方云-示例" {
		t.Errorf("name = %q", up.Name)
	}
	if len(up.Cycles) != 2 || up.Cycles[0].ID != "37" || up.Cycles[0].Months != 1 || up.Cycles[1].Months != 12 {
		t.Fatalf("cycles = %+v", up.Cycles)
	}
	// 周期价 = 默认配置（1 核 1G 30G 盘 + 峰值线路 1M 带宽，不加数据盘）的整机价：
	// 月 18+18+30+0+0.10 = 66.10；年 ×10 = 661.00
	if up.Cycles[0].Price != "66.10" || up.Cycles[1].Price != "661.00" {
		t.Errorf("周期价应是默认配置整机价 66.10 / 661.00：%+v", up.Cycles)
	}
	if up.Cycles[0].DefaultConfig != "1核·1GB·30GB·1Mbps" || up.Cycles[1].DefaultConfig != up.Cycles[0].DefaultConfig {
		t.Errorf("默认配置描述 = %q", up.Cycles[0].DefaultConfig)
	}
	got := map[string]map[string]string{}
	perUnit := map[string]bool{}
	for _, pr := range up.Prices {
		got[pr.SpecCode+"/"+pr.Value] = pr.Prices
		perUnit[pr.SpecCode] = pr.PerUnit
	}
	// 档位价是相对默认档（第一档）的差价：默认档 0，其余 = 该档价 − 默认档价
	want := map[string]map[string]string{
		"cpu/1": {"37": "0.00", "40": "0.00"}, "cpu/2": {"37": "18.00", "40": "180.00"}, "cpu/4": {"37": "54.00", "40": "540.00"},
		"memory/1": {"37": "0.00", "40": "0.00"}, "memory/2": {"37": "18.00", "40": "180.00"},
		"system_disk_size/30": {"37": "0.00", "40": "0.00"},
		// 数据盘可选：默认「不加」不计入整机价，差价就是绝对价
		"data_disk_size/0":  {"37": "0.00", "40": "0.00"},
		"data_disk_size/50": {"37": "50.00", "40": "500.00"},
	}
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			t.Errorf("缺少档位价 %s（拿到的：%v）", k, keysOfPrices(got))
			continue
		}
		for cyc, price := range w {
			if g[cyc] != price {
				t.Errorf("%s 周期 %s：want %s got %s", k, cyc, price, g[cyc])
			}
		}
	}
	// 必填按量规格（带宽）线性 0.10/M：落成差价阶梯 [1,∞) unit 0.10 flat −0.10（默认 1M 已在整机价里）；
	// 两条线路带宽范围不同各出一项，独享线路减的也是默认线路默认档的 0.10
	byCode := priceByCode(up)
	for _, code := range []string{"bw/", "bw_l2/"} {
		pr, ok := byCode[code]
		if !ok || pr.PerUnit || len(pr.Tiers) != 2 {
			t.Fatalf("%s 应是差价阶梯：%+v", code, pr)
		}
		if ts := pr.Tiers["37"]; len(ts) != 1 || ts[0] != (plugin.UpstreamTier{Start: "1", Unit: "0.1000", Flat: "-0.10"}) {
			t.Errorf("%s 月付阶梯 = %+v", code, ts)
		}
		if ts := pr.Tiers["40"]; len(ts) != 1 || ts[0] != (plugin.UpstreamTier{Start: "1", Unit: "1.0000", Flat: "-1.00"}) {
			t.Errorf("%s 年付阶梯 = %+v", code, ts)
		}
	}
	if perUnit["bw"] || perUnit["bw_l2"] {
		t.Error("必填按量规格不再按 PerUnit 给（每单位价没法扣掉默认量）")
	}
	var bw1, bw2 *plugin.ProductSpec
	for i := range up.Specs {
		switch up.Specs[i].Code {
		case "bw":
			bw1 = &up.Specs[i]
		case "bw_l2":
			bw2 = &up.Specs[i]
		}
	}
	if bw1 == nil || bw2 == nil || bw1.When["line_id"] != "1" || bw2.When["line_id"] != "2" || bw2.UpstreamKey != "bw" || bw1.Max != 100 || bw2.Max != 50 {
		t.Errorf("按线路的带宽规格不对：%+v / %+v", bw1, bw2)
	}
	if len(up.Warnings) != 0 {
		t.Errorf("不该有告警：%v", up.Warnings)
	}
	// 调用次数：周期 2 × (最多档位 3 + 默认线路带宽 1 点（最小点与第 0 轮同一份请求，复用）+ 独享线路 2 点) = 12 个采样点，
	// 每个采样点成本价 + 标准价各一次 = 24 次
	if n := countConfigOptionCalls(*calls); n != 24 {
		t.Errorf("算价调用了 %d 次，预期 24 次（12 个采样点 × 成本价/标准价）", n)
	}
}

func keysOfPrices(m map[string]map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}

func newTestZJMF(srv *httptest.Server) *zjmfPlugin {
	return &zjmfPlugin{cfgOverride: map[string]string{
		"base_url": srv.URL, "username": "buyer@test.local", "api_token": "tok32",
	}}
}

func priceByCode(up *plugin.UpstreamProduct) map[string]plugin.UpstreamPrice {
	out := map[string]plugin.UpstreamPrice{}
	for _, pr := range up.Prices {
		out[pr.SpecCode+"/"+pr.Value] = pr
	}
	return out
}

// followLocalTotal 本地口径：周期整机价 + 每个显示中的规格按其差价（档位价 / 阶梯）算出的价。
func followLocalTotal(up *plugin.UpstreamProduct, cyc string, sel map[string]string) decimal.Decimal {
	byCode := priceByCode(up)
	var cy plugin.UpstreamCycle
	for _, c := range up.Cycles {
		if c.ID == cyc {
			cy = c
		}
	}
	total := money.Parse(cy.Price)
	selAny := map[string]any{}
	for k, v := range sel {
		selAny[k] = v
	}
	for _, sp := range up.Specs {
		if !sp.WhenMatches(selAny) {
			continue
		}
		v, ok := sel[sp.Code]
		if !ok {
			continue
		}
		if sp.Type == "select" {
			if pr, ok := byCode[sp.Code+"/"+v]; ok {
				total = total.Add(money.Parse(pr.Prices[cyc]))
			}
			continue
		}
		pr, ok := byCode[sp.Code+"/"]
		if !ok {
			continue
		}
		q := anyToFloat(v)
		if pr.PerUnit {
			total = total.Add(money.Parse(pr.Prices[cyc]).Mul(decimal.NewFromFloat(q)))
		} else {
			total = total.Add(tierPrice(pr.Tiers[cyc], q))
		}
	}
	return total
}

// tierPrice 本地阶梯计价（与 pricing_service.calcTiered 同口径）：命中 [start,end) 的档 unit×qty+flat。
func tierPrice(tiers []plugin.UpstreamTier, qty float64) decimal.Decimal {
	q := decimal.NewFromFloat(qty)
	for _, t := range tiers {
		if q.LessThan(money.Parse(t.Start)) {
			continue
		}
		if t.End != "" && q.GreaterThanOrEqual(money.Parse(t.End)) {
			continue
		}
		return money.Parse(t.Unit).Mul(q).Add(money.Parse(t.Flat))
	}
	return decimal.Zero
}

func countConfigOptionCalls(calls []string) int {
	n := 0
	for _, c := range calls {
		if strings.HasSuffix(c, "/config_option") {
			n++
		}
	}
	return n
}

// 场景 1：带宽分段配价（1-10M 每 M 5、11-100M 每 M 2）。以前两点插值判「不是线性」让运营手填；
// 现在按段采样换算成阶梯，且阶梯算出的总价与 v10 分段累加完全一致。
func TestZJMF_GetUpstreamProduct_TieredBandwidth(t *testing.T) {
	srv, calls := newFakeV10CatalogOpts(t, fakeV10Opts{tieredBW: true})
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.Warnings) != 0 {
		t.Errorf("分段配价的带宽不该再提示手填：%v", up.Warnings)
	}
	got := priceByCode(up)
	bw1, ok1 := got["bw/"]
	bw2, ok2 := got["bw_l2/"]
	if !ok1 || !ok2 || bw1.PerUnit || bw2.PerUnit || len(bw1.Tiers) != 2 || len(bw2.Tiers) != 2 {
		t.Fatalf("两条线路的带宽都应是阶梯：%+v / %+v", bw1, bw2)
	}
	// 默认配置整机价含峰值线路 1M 带宽 5.00：月 18+18+30+5 = 71.00
	if up.Cycles[0].Price != "71.00" || up.Cycles[1].Price != "710.00" {
		t.Errorf("周期价 = %+v", up.Cycles)
	}
	// 月付绝对价阶梯：第 1 段 unit=5 flat=0；第 2 段 unit=2 flat=10×5-(11-1)×2=30。
	// 差价阶梯再减默认 1M 的 5.00：flat −5 / 25
	want := []plugin.UpstreamTier{{Start: "1", End: "11", Unit: "5.0000", Flat: "-5.00"}, {Start: "11", Unit: "2.0000", Flat: "25.00"}}
	if ts := bw1.Tiers["37"]; len(ts) != 2 || ts[0] != want[0] || ts[1] != want[1] {
		t.Errorf("峰值带宽月付阶梯 = %+v, want %+v", ts, want)
	}
	// 年付 ×10：unit 50/20，flat −50/250
	if ts := bw1.Tiers["40"]; len(ts) != 2 || ts[1].Unit != "20.0000" || ts[1].Flat != "250.00" || ts[0].Unit != "50.0000" || ts[0].Flat != "-50.00" {
		t.Errorf("峰值带宽年付阶梯 = %+v", ts)
	}
	// 独享带宽：1-50 每 M 3、51-200 每 M 1 → 绝对价第 2 段 flat = 50×3 - 50×1 = 100；
	// 减的是**默认线路默认档**的 5.00（切线路时整机价里那 5 块要抵掉）：flat −5 / 95
	if ts := bw2.Tiers["37"]; len(ts) != 2 || ts[0].Flat != "-5.00" || ts[1].Unit != "1.0000" || ts[1].Flat != "95.00" || ts[1].Start != "51" || ts[0].End != "51" {
		t.Errorf("独享带宽月付阶梯 = %+v", ts)
	}
	// 阶梯换算公式验证：任意带宽下 默认档价 + 本地差价阶梯 == v10 分段累加价
	ref := decimal.NewFromInt(5)
	for _, q := range []float64{1, 5, 10, 11, 25, 60, 100} {
		v10 := v10StepPrice([]v10StepSegment{{1, 10, 5}, {11, 100, 2}}, q)
		if local := tierPrice(bw1.Tiers["37"], q).Add(ref); !local.Equal(v10) {
			t.Errorf("带宽 %vM：本地阶梯 %s ≠ 魔方 %s", q, local, v10)
		}
	}
	for _, q := range []float64{1, 50, 51, 120, 200} {
		v10 := v10StepPrice([]v10StepSegment{{1, 50, 3}, {51, 200, 1}}, q).Mul(decimal.NewFromInt(10))
		if local := tierPrice(bw2.Tiers["40"], q).Add(ref.Mul(decimal.NewFromInt(10))); !local.Equal(v10) {
			t.Errorf("独享带宽 %vM 年付：本地阶梯 %s ≠ 魔方 %s", q, local, v10)
		}
	}
	// 调用次数：每周期 3 档轮询 + 峰值线路 2 段×2 点里最小点复用第 0 轮（3 次）+ 独享线路 4 点 = 10 个采样点，
	// 两周期 20 个，每个采样点成本价 + 标准价各一次 = 40 次
	if n := countConfigOptionCalls(*calls); n != 40 {
		t.Errorf("算价调用了 %d 次，预期 40 次（20 个采样点 × 成本价/标准价）", n)
	}
}

// 场景 2：区间型可选数据盘（step 10-500GB，0=不加）。以前默认值 0 不发键、上游不回这一行，
// 报「没有数据盘这一项」；现在 0 视为 0 元、从 10GB 起采样，得到阶梯 [10,∞) unit=30 flat=-270。
// 上游那行不带 key（免费盘兼容分支）也按名字认得出。
func TestZJMF_GetUpstreamProduct_RangeDataDisk(t *testing.T) {
	srv, _ := newFakeV10CatalogOpts(t, fakeV10Opts{rangeDataDisk: true, noKeyDataDisk: true})
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range up.Warnings {
		if strings.Contains(w, "数据盘") {
			t.Errorf("数据盘不该再提示手填：%q", w)
		}
	}
	var dd *plugin.ProductSpec
	for i := range up.Specs {
		if up.Specs[i].Code == "data_disk_size" {
			dd = &up.Specs[i]
		}
	}
	if dd == nil || dd.Type != "number" || dd.Min != 0 || dd.Max != 500 || dd.Default != "0" || len(dd.Segments) != 1 || dd.Segments[0].Min != 10 {
		t.Fatalf("数据盘规格：%+v", dd)
	}
	// 可选数据盘不进默认配置：整机价仍是 66.10，描述里也没有它
	if up.Cycles[0].Price != "66.10" || strings.Contains(up.Cycles[0].DefaultConfig, "10GB") {
		t.Errorf("整机价不该含数据盘：%+v", up.Cycles[0])
	}
	pr, ok := priceByCode(up)["data_disk_size/"]
	if !ok || len(pr.Tiers) != 2 {
		t.Fatalf("数据盘应有两周期阶梯价：%+v", pr)
	}
	if ts := pr.Tiers["37"]; len(ts) != 1 || ts[0].Start != "10" || ts[0].End != "" || ts[0].Unit != "30.0000" || ts[0].Flat != "-270.00" {
		t.Errorf("数据盘月付阶梯 = %+v", ts)
	}
	for _, q := range []float64{10, 20, 100, 500} {
		v10 := v10StepPrice([]v10StepSegment{{10, 500, 30}}, q)
		if local := tierPrice(pr.Tiers["37"], q); !local.Equal(v10) {
			t.Errorf("数据盘 %vG：本地阶梯 %s ≠ 魔方 %s", q, local, v10)
		}
	}
	// 0 = 不加：落不进任何阶梯，0 元
	if p := tierPrice(pr.Tiers["37"], 0); !p.IsZero() {
		t.Errorf("不加数据盘应 0 元，得到 %s", p)
	}
}

// 场景 3：周期价不看 duration 接口的 price（is_downstream=1 下恒为 0，配了也只是基础价），
// 而是默认配置各部件之和 + 「时长」行的周期基础价；「时长」行的名字随上游语言变，都要认得。
func TestZJMF_GetUpstreamProduct_CyclePriceFromComponents(t *testing.T) {
	for _, name := range []string{"", "時長", "Duration", "duration", "DURATION "} {
		srv, _ := newFakeV10CatalogOpts(t, fakeV10Opts{
			durationPrice: map[string]string{"37": "76.00"},
			durationName:  name,
			durationBase:  map[string]string{"37": "5.00"},
		})
		up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
		if err != nil {
			t.Fatal(err)
		}
		if len(up.Cycles) != 2 {
			t.Fatalf("cycles = %+v", up.Cycles)
		}
		// 月付：部件 66.10 + 基础价 5.00 = 71.10（duration 接口的 76 不用）；年付基础价 0 → 661.00
		if m := up.Cycles[0]; m.ID != "37" || m.Price != "71.10" {
			t.Errorf("时长行名 %q：月付整机价应为 71.10：%+v", name, m)
		}
		if y := up.Cycles[1]; y.ID != "40" || y.Price != "661.00" {
			t.Errorf("时长行名 %q：年付整机价应为 661.00：%+v", name, y)
		}
		// 「时长」行不能被当成部件混进档位价
		for _, pr := range up.Prices {
			if pr.SpecCode == "duration" {
				t.Errorf("时长行名 %q：时长被当成了部件", name)
			}
		}
	}
}

// 恒等式：任意配置下 整机价 + Σ差价 == 上游绝对价。覆盖 select 差价、必填按量的差价阶梯、
// 可选数据盘的绝对价阶梯、按线路的带宽（非默认线路减默认线路默认档）。
func TestZJMF_GetUpstreamProduct_DeltaIdentity(t *testing.T) {
	o := fakeV10Opts{tieredBW: true, rangeDataDisk: true}
	srv, _ := newFakeV10CatalogOpts(t, o)
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.PriceErrors) != 0 || len(up.Warnings) != 0 {
		t.Fatalf("errors=%v warnings=%v", up.PriceErrors, up.Warnings)
	}
	byCode := priceByCode(up)
	localTotal := func(cyc string, sel map[string]string) decimal.Decimal { return followLocalTotal(up, cyc, sel) }
	cases := []struct {
		cpu, memory, dd, line, bw string
	}{
		{"1", "1", "0", "1", "1"},    // 默认配置：本地 = 整机价
		{"4", "2", "0", "1", "1"},    // 只升 select 档
		{"1", "1", "0", "1", "10"},   // 带宽首段末点
		{"2", "1", "0", "1", "37"},   // 带宽第二段
		{"1", "2", "20", "1", "100"}, // 加数据盘 + 带宽顶格
		{"1", "1", "0", "2", "1"},    // 切到独享线路最小带宽（比默认线路便宜：差价为负）
		{"4", "2", "500", "2", "51"}, // 独享线路第二段 + 大数据盘
		{"2", "2", "10", "2", "200"},
	}
	for _, cyc := range []string{"37", "40"} {
		for _, cs := range cases {
			sel := map[string]string{"data_center_id": "1", "line_id": cs.line, "cpu": cs.cpu, "memory": cs.memory,
				"system_disk_size": "30", "image_id": "262", "data_disk_size": cs.dd, "bw": cs.bw, "bw_l2": cs.bw}
			cfg := fakeV10Config{cpu: cs.cpu, memory: cs.memory, sysDisk: "30", image: "262", line: cs.line, bw: cs.bw}
			if cs.dd != "0" {
				cfg.dataDisk = cs.dd
			}
			upstream := o.fakeV10Total(cyc, cfg)
			local := localTotal(cyc, sel)
			if !local.Equal(upstream) {
				t.Errorf("周期 %s 配置 %+v：本地 整机价+Σ差价 = %s，上游绝对价 = %s", cyc, cs, local, upstream)
			}
		}
	}
	// 切到独享线路 1M：3 − 默认线路 1M 的 5 = −2，差价允许为负
	if ts := byCode["bw_l2/"].Tiers["37"]; len(ts) == 0 || !tierPrice(ts, 1).Equal(decimal.NewFromInt(-2)) {
		t.Errorf("独享线路 1M 差价应为 −2：%+v", ts)
	}
}

// 场景 4：按线路的带宽告警带线路名，且预览的 warnings 去重（两周期各报一次也只剩一条）。
func TestZJMF_GetUpstreamProduct_LineWarningsNamedAndDeduped(t *testing.T) {
	srv, _ := newFakeV10CatalogOpts(t, fakeV10Opts{dropBW: true})
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"上游算价结果里没有「带宽（峰值带宽 线路）」这一项，它的单价需手填",
		"上游算价结果里没有「带宽（独享带宽 线路）」这一项，它的单价需手填",
	}
	if len(up.Warnings) != 2 || up.Warnings[0] != want[0] || up.Warnings[1] != want[1] {
		t.Errorf("告警 = %q, want %q", up.Warnings, want)
	}
	if _, ok := priceByCode(up)["bw/"]; ok {
		t.Error("没拿到价的带宽不该有价")
	}
}

// numberPricing 的几种边界：线性、可选规格强制阶梯、单价为负报错。
func TestNumberPricing(t *testing.T) {
	lin := plugin.ProductSpec{Code: "bw", Type: "number", Min: 1, Max: 100}
	unit, tiers, err := numberPricing(lin, []float64{1, 100}, []string{"0.10", "10.00"})
	if err != nil || tiers != nil || unit != "0.1000" {
		t.Errorf("线性：unit=%s tiers=%v err=%v", unit, tiers, err)
	}
	// 两段但其实同一单价、无固定费：仍按线性
	two := plugin.ProductSpec{Code: "bw", Type: "number", Min: 1, Max: 100, Segments: []plugin.SpecSegment{{Min: 1, Max: 10}, {Min: 11, Max: 100}}}
	unit, tiers, err = numberPricing(two, []float64{1, 10, 11, 100}, []string{"0.10", "1.00", "1.10", "10.00"})
	if err != nil || tiers != nil || unit != "0.1000" {
		t.Errorf("两段同价：unit=%s tiers=%v err=%v", unit, tiers, err)
	}
	// 可选规格（Min=0）即使线性也出阶梯：0 才能落成 0 元
	opt := plugin.ProductSpec{Code: "data_disk_size", Type: "number", Min: 0, Max: 100, Step: 10}
	unit, tiers, err = numberPricing(opt, []float64{10, 100}, []string{"1.00", "10.00"})
	if err != nil || len(tiers) != 1 || tiers[0].Start != "10" || tiers[0].Unit != "0.1000" || tiers[0].Flat != "0.00" {
		t.Errorf("可选规格：unit=%s tiers=%+v err=%v", unit, tiers, err)
	}
	// 数量越大越便宜：上游返回不一致，报错让运营手填
	if _, _, err = numberPricing(lin, []float64{1, 100}, []string{"10.00", "1.00"}); err == nil {
		t.Error("单价为负应报错")
	}
}

// 场景 5：上游标准价（price_basis=standard）。假上游的标准价 = 成本价 × stdFactor，
// 标准价那一套字段要与成本价完全同口径：整机标准价 + Σ标准差价 = 上游标准绝对价。
func TestZJMF_GetUpstreamProduct_StandardPrice(t *testing.T) {
	o := fakeV10Opts{tieredBW: true, rangeDataDisk: true}
	srv, _ := newFakeV10CatalogOpts(t, o)
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.PriceErrors) != 0 || len(up.Warnings) != 0 {
		t.Fatalf("errors=%v warnings=%v", up.PriceErrors, up.Warnings)
	}
	if !up.StdPriceSupported {
		t.Fatal("上游接受了 price_basis，应当标记支持标准价")
	}
	for _, cy := range up.Cycles {
		want := money.Parse(cy.Price).Mul(stdFactor)
		if cy.StdPrice == "" || !money.Parse(cy.StdPrice).Equal(want) {
			t.Errorf("周期 %s 整机标准价 = %q，想要 %s", cy.Name, cy.StdPrice, want)
		}
	}
	byCode := priceByCode(up)
	// 差价也是标准价口径：每一档 / 每一段都是成本价那份的 stdFactor 倍
	for k, pr := range byCode {
		for cyc, v := range pr.Prices {
			want := money.Parse(v).Mul(stdFactor)
			if got, ok := pr.StdPrices[cyc]; !ok || !money.Parse(got).Equal(want) {
				t.Errorf("%s 周期 %s 标准差价 = %q，想要 %s", k, cyc, got, want)
			}
		}
		for cyc, ts := range pr.Tiers {
			std, ok := pr.StdTiers[cyc]
			if !ok || len(std) != len(ts) {
				t.Errorf("%s 周期 %s 标准阶梯 = %+v，想要 %d 段", k, cyc, std, len(ts))
				continue
			}
			for i, t0 := range ts {
				if std[i].Start != t0.Start || std[i].End != t0.End {
					t.Errorf("%s 周期 %s 第 %d 段区间对不上：%+v vs %+v", k, cyc, i, std[i], t0)
					continue
				}
				if !money.Parse(std[i].Unit).Equal(money.Parse(t0.Unit).Mul(stdFactor)) ||
					!money.Parse(std[i].Flat).Equal(money.Parse(t0.Flat).Mul(stdFactor)) {
					t.Errorf("%s 周期 %s 第 %d 段标准价 = %+v，成本价 = %+v", k, cyc, i, std[i], t0)
				}
			}
		}
	}
	// 对账：任意配置下 整机标准价 + Σ标准差价 == 上游按标准价口径的绝对价
	localTotal := func(cyc string, sel map[string]string) decimal.Decimal {
		var cy plugin.UpstreamCycle
		for _, c := range up.Cycles {
			if c.ID == cyc {
				cy = c
			}
		}
		total := money.Parse(cy.StdPrice)
		selAny := map[string]any{}
		for k, v := range sel {
			selAny[k] = v
		}
		for _, sp := range up.Specs {
			if !sp.WhenMatches(selAny) {
				continue
			}
			v, ok := sel[sp.Code]
			if !ok {
				continue
			}
			if sp.Type == "select" {
				if pr, ok := byCode[sp.Code+"/"+v]; ok {
					total = total.Add(money.Parse(pr.StdPrices[cyc]))
				}
				continue
			}
			pr, ok := byCode[sp.Code+"/"]
			if !ok {
				continue
			}
			q := anyToFloat(v)
			if pr.PerUnit {
				total = total.Add(money.Parse(pr.StdPrices[cyc]).Mul(decimal.NewFromFloat(q)))
			} else {
				total = total.Add(tierPrice(pr.StdTiers[cyc], q))
			}
		}
		return total
	}
	cases := []struct{ cpu, memory, dd, line, bw string }{
		{"1", "1", "0", "1", "1"},
		{"4", "2", "0", "1", "1"},
		{"1", "1", "0", "1", "10"},
		{"1", "2", "20", "1", "100"},
		{"1", "1", "0", "2", "1"},
		{"4", "2", "500", "2", "51"},
	}
	for _, cyc := range []string{"37", "40"} {
		for _, cs := range cases {
			sel := map[string]string{"data_center_id": "1", "line_id": cs.line, "cpu": cs.cpu, "memory": cs.memory,
				"system_disk_size": "30", "image_id": "262", "data_disk_size": cs.dd, "bw": cs.bw, "bw_l2": cs.bw}
			cfg := fakeV10Config{cpu: cs.cpu, memory: cs.memory, sysDisk: "30", image: "262", line: cs.line, bw: cs.bw}
			if cs.dd != "0" {
				cfg.dataDisk = cs.dd
			}
			upstream := o.fakeV10TotalBasis(cyc, cfg, true)
			if local := localTotal(cyc, sel); !local.Equal(upstream) {
				t.Errorf("周期 %s 配置 %+v：本地 整机标准价+Σ标准差价 = %s，上游标准绝对价 = %s", cyc, cs, local, upstream)
			}
		}
	}
}

// 场景 6：上游不认 price_basis（老版本，带上就报错）。标准价整份降级留空 + 一条告警，
// 成本价照常可用；而且认过一次不支持就不再白打第二遍接口。
func TestZJMF_GetUpstreamProduct_StandardPriceUnsupported(t *testing.T) {
	srv, calls := newFakeV10CatalogOpts(t, fakeV10Opts{noStdBasis: true})
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.PriceErrors) != 0 {
		t.Fatalf("标准价拿不到不该变成报价不完整：%v", up.PriceErrors)
	}
	if up.StdPriceSupported {
		t.Error("上游拒了 price_basis，不该标成支持标准价")
	}
	if len(up.Warnings) != 1 || !strings.Contains(up.Warnings[0], "标准价") {
		t.Errorf("应当只有一条标准价告警：%v", up.Warnings)
	}
	// 成本价与不带标准价时完全一致（默认配置整机价 66.10 / 661.00，CPU 2 核差价 18.00）
	if up.Cycles[0].Price != "66.10" || up.Cycles[1].Price != "661.00" {
		t.Errorf("成本价被标准价失败影响了：%+v", up.Cycles)
	}
	for _, cy := range up.Cycles {
		if cy.StdPrice != "" {
			t.Errorf("周期 %s 应当没有标准价：%q", cy.Name, cy.StdPrice)
		}
	}
	byCode := priceByCode(up)
	if pr := byCode["cpu/2"]; pr.Prices["37"] != "18.00" || pr.StdPrices != nil {
		t.Errorf("cpu/2 = %+v", pr)
	}
	if pr := byCode["bw/"]; len(pr.Tiers) != 2 || pr.StdTiers != nil {
		t.Errorf("bw 阶梯 = %+v", pr)
	}
	// 12 个采样点；标准价最多在识破之前多打几次（每个并行周期各一次）
	if n := countConfigOptionCalls(*calls); n > 12+len(up.Cycles) {
		t.Errorf("认出不支持之后还在要标准价：调用了 %d 次", n)
	}
}

// 内测反馈：客户 V10 的系统盘按区间配（value 恒 0），同步下来成了两个「0GB」。
// 区间型系统盘要同步成数字输入并带上分段；内存单位跟上游 config.memory_unit。
func TestZJMF_ListProductSpecs_RangeSystemDisk(t *testing.T) {
	srv, _ := newFakeV10CatalogOpts(t, fakeV10Opts{rangeSysDisk: true, memoryUnit: "MB"})
	specs, err := newTestZJMF(srv).ListProductSpecs(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	byCode := map[string]plugin.ProductSpec{}
	for _, sp := range specs {
		byCode[sp.Code] = sp
	}
	sd, ok := byCode["system_disk_size"]
	if !ok {
		t.Fatalf("没有系统盘规格：%+v", specs)
	}
	if sd.Type != "number" || sd.Min != 20 || sd.Max != 500 || sd.Default != "20" || sd.UpstreamKey != "system_disk.size" {
		t.Errorf("区间型系统盘应是 20-500GB 数字输入：%+v", sd)
	}
	if len(sd.Segments) != 2 || sd.Segments[0] != (plugin.SpecSegment{Min: 20, Max: 100, Step: 1}) || sd.Segments[1].Min != 101 {
		t.Errorf("系统盘分段 = %+v", sd.Segments)
	}
	if m := byCode["memory"]; m.Type != "select" || m.Unit != "MB" || len(m.Options) != 2 || m.Options[0].Label != "1MB" {
		t.Errorf("固定档位的内存仍是下拉、单位跟上游：%+v", m)
	}
	if c := byCode["cpu"]; c.Type != "select" || len(c.Options) != 3 || c.Default != "1" || c.Options[2].Label != "4核" {
		t.Errorf("CPU 档位 = %+v", c)
	}
}

// 「磁盘大小购买限制」：区间两端收进倍数、步长取倍数；一个合法值都没有的段丢掉。
func TestAlignDiskRange(t *testing.T) {
	sp := plugin.ProductSpec{Type: "number", Min: 1, Max: 505, Step: 1, Default: "1",
		Segments: []plugin.SpecSegment{{Min: 1, Max: 5, Step: 1}, {Min: 6, Max: 100, Step: 1}, {Min: 101, Max: 505, Step: 20}}}
	alignDiskRange(&sp, 10)
	want := []plugin.SpecSegment{{Min: 10, Max: 100, Step: 10}, {Min: 110, Max: 500, Step: 20}}
	if len(sp.Segments) != 2 || sp.Segments[0] != want[0] || sp.Segments[1] != want[1] {
		t.Errorf("分段 = %+v, want %+v", sp.Segments, want)
	}
	if sp.Min != 10 || sp.Max != 500 || sp.Step != 10 || sp.Default != "10" {
		t.Errorf("对齐后 = %+v", sp)
	}
	// 没开限制、或是固定档位的下拉：不动
	sel := plugin.ProductSpec{Type: "select", Options: []plugin.ProductSpecOption{{Value: "25"}}, Default: "25"}
	alignDiskRange(&sel, 10)
	if sel.Default != "25" {
		t.Errorf("下拉型不该动：%+v", sel)
	}
	num := plugin.ProductSpec{Type: "number", Min: 1, Max: 9, Segments: []plugin.SpecSegment{{Min: 1, Max: 9}}}
	alignDiskRange(&num, 0)
	if num.Min != 1 || num.Max != 9 {
		t.Errorf("没开限制不该动：%+v", num)
	}
}

// 区间型系统盘 + 磁盘类型 + 购买限制：算价请求都要按容量带上 disk_type（不带上游一律「配置不存在」）；
// 系统盘是必填按量项，落成相对最小容量的差价阶梯，任意配置下 整机价 + Σ差价 == 上游绝对价。
func TestZJMF_GetUpstreamProduct_RangeSystemDiskWithType(t *testing.T) {
	o := fakeV10Opts{rangeSysDisk: true, rangeDataDisk: true, diskType: "SSD", diskMultiple: 10}
	srv, _ := newFakeV10CatalogOpts(t, o)
	up, err := newTestZJMF(srv).GetUpstreamProduct(context.Background(), map[string]any{"upstream_product_id": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.PriceErrors) != 0 || len(up.Warnings) != 0 {
		t.Fatalf("errors=%v warnings=%v", up.PriceErrors, up.Warnings)
	}
	// 默认配置 1 核 18 + 1G 18 + 系统盘 20G (20-20+1)×1 + 1M 0.10 = 37.10；年付 ×10
	if up.Cycles[0].Price != "37.10" || up.Cycles[1].Price != "371.00" {
		t.Errorf("周期价 = %+v", up.Cycles)
	}
	if up.Cycles[0].DefaultConfig != "1核·1GB·20GB·1Mbps" {
		t.Errorf("默认配置描述 = %q", up.Cycles[0].DefaultConfig)
	}
	for _, cyc := range []string{"37", "40"} {
		for _, sys := range []string{"20", "60", "100", "110", "300", "500"} {
			for _, dd := range []string{"0", "10", "250"} {
				sel := map[string]string{"data_center_id": "1", "line_id": "1", "cpu": "2", "memory": "1",
					"system_disk_size": sys, "image_id": "262", "data_disk_size": dd, "bw": "5", "bw_l2": "5"}
				cfg := fakeV10Config{cpu: "2", memory: "1", sysDisk: sys, sysDiskType: "SSD", image: "262", line: "1", bw: "5"}
				if dd != "0" {
					cfg.dataDisk, cfg.dataDiskType = dd, "SSD"
				}
				upstream := o.fakeV10Total(cyc, cfg)
				if local := followLocalTotal(up, cyc, sel); !local.Equal(upstream) {
					t.Errorf("周期 %s 系统盘 %s 数据盘 %s：本地 = %s，上游 = %s", cyc, sys, dd, local, upstream)
				}
			}
		}
	}
}
