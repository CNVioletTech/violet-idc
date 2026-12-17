package migration_service

import (
	"strings"
	"testing"

	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

// 魔方财务 3.x 魔方云商品的真实形状（取自 3.7.6 备份里的一个十堰云服务器商品）。
func mofang3CloudProduct() *migrate.Product {
	var nextSub int64 = 9000
	sub := func(name string, monthly string) migrate.ConfigSubOption {
		nextSub++
		return migrate.ConfigSubOption{SrcID: nextSub, Name: name, Prices: []migrate.Price{{Cycle: "monthly", Price: monthly}, {Cycle: "annually", Price: monthly}}}
	}
	opt := func(id int64, name string, hidden bool, subs ...migrate.ConfigSubOption) migrate.ConfigOption {
		return migrate.ConfigOption{SrcID: id, Name: name, Type: "dropdown", Hidden: hidden, Options: subs}
	}
	return &migrate.Product{SrcID: 129, Name: "十堰电信 - A", Type: "dcimcloud", ConfigOptions: []migrate.ConfigOption{
		opt(1, "area|区域", false, sub("1|CN^十堰", "0")),
		opt(2, "node|节点", false, sub("2|十堰电信2区", "0")),
		opt(3, "os|操作系统", false, sub("1|CentOS^CentOS-7.6.1810-x64", "0"), sub("21|Windows^Windows-2019-Datacenter-cn", "0")),
		opt(4, "cpu|CPU", false, sub("2|2核", "0")),
		opt(5, "memory|内存", false, sub("2048|2G", "0"), sub("4096|4G", "25"), sub("8192|8G", "8")),
		opt(6, "system_disk_size|系统盘", true, sub("lin:40,win:50|Lin40G,Win50G", "0")),
		opt(7, "network_type|网络类型", false, sub("normal|经典网络", "0"), sub("vpc|VPC网络", "0")),
		opt(8, "bw|带宽", false, sub("10|10Mbps", "0"), sub("20|20Mbps", "100"), sub("50|50Mbps", "400")),
		opt(9, "in_bw|流入带宽", true, sub("100|100Mbps", "0")),
		opt(10, "ip_num|IP数量", false, sub("1|1个100G", "0"), sub("1|增加1个100G", "50")),
		opt(11, "data_disk_size|数据盘", false, sub("50|50G", "0"), sub("100|100G", "30")),
		opt(12, "snap_num|快照数量", false, sub("-1|无", "0"), sub("2|2个", "20")),
		opt(13, "system_disk_io_limit|系统盘性能", false, sub("400,200,0,0|普通硬盘", "0"), sub("600,200,0,0|SSD硬盘", "20")),
	}}
}

func specByCode(pl *specPlan, code string) *specDef {
	for i := range pl.Specs {
		if pl.Specs[i].Code == code {
			return &pl.Specs[i]
		}
	}
	return nil
}

func TestBuildSpecPlan_MofangCloud(t *testing.T) {
	pl := buildSpecPlan(mofang3CloudProduct(), true)

	// 单值的区域/节点/系统盘/进带宽进开通参数，不再是规格
	for k, want := range map[string]any{"region": "1", "node": "2", "system_disk_size": "40", "in_bw": "100"} {
		if pl.Params[k] != want {
			t.Errorf("params[%s] = %v, want %v", k, pl.Params[k], want)
		}
	}
	for _, code := range []string{"area", "node", "in_bw", "system_disk_size", "system_disk", "memory", "data_disk_size", "system_disk_io_limit"} {
		if specByCode(pl, code) != nil {
			t.Errorf("不该再有规格 %s", code)
		}
	}

	// 内存：MB → memory_gb（GB），价格跟着档位走
	mem := specByCode(pl, "memory_gb")
	if mem == nil {
		t.Fatal("缺 memory_gb")
	}
	if got := []string{mem.Options[0].Value, mem.Options[1].Value, mem.Options[2].Value}; strings.Join(got, ",") != "2,4,8" {
		t.Fatalf("memory_gb 取值 %v", got)
	}
	if mem.Options[1].Prices["monthly"] != "25.00" {
		t.Fatalf("4G 月价 %q", mem.Options[1].Prices["monthly"])
	}

	// 盘性能：限速串 → 档位 1/2
	perf := specByCode(pl, "system_disk_perf")
	if perf == nil || perf.Options[0].Value != "1" || perf.Options[1].Value != "2" {
		t.Fatalf("system_disk_perf = %+v", perf)
	}
	if specByCode(pl, "data_disk") == nil || specByCode(pl, "bw") == nil || specByCode(pl, "os") == nil || specByCode(pl, "network_type") == nil {
		t.Fatal("data_disk / bw / os / network_type 应保留为规格")
	}

	// IP 数量两个子项取值都是 1：只留第一个，并提醒
	ip := specByCode(pl, "ip_num")
	if ip == nil || len(ip.Options) != 1 {
		t.Fatalf("ip_num = %+v", ip)
	}
	joined := strings.Join(pl.Warnings, "\n")
	if !strings.Contains(joined, "IP数量") || !strings.Contains(joined, "Windows") {
		t.Fatalf("应提醒重复取值与 Windows 系统盘：%s", joined)
	}
}

func TestBuildSpecPlan_NonMofangKeepsCodes(t *testing.T) {
	pl := buildSpecPlan(mofang3CloudProduct(), false)
	if len(pl.Params) != 0 {
		t.Fatalf("非魔方云商品不该写开通参数：%v", pl.Params)
	}
	for _, code := range []string{"area", "node", "memory", "system_disk_size", "system_disk_io_limit"} {
		if specByCode(pl, code) == nil {
			t.Errorf("缺规格 %s", code)
		}
	}
}

func TestTranslateHostSpecs(t *testing.T) {
	pl := buildSpecPlan(mofang3CloudProduct(), true)
	got := translateHostSpecs(map[string]any{
		"area": "1", "node": "2", "memory": "4096", "system_disk_io_limit": "600,200,0,0",
		"bw": "20", "os": "21", "data_disk_size": "100", "hostname": "web01",
	}, nil, pl)
	want := map[string]any{"memory_gb": "4", "system_disk_perf": "2", "bw": "20", "os": "21", "data_disk": "100", "hostname": "web01"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	// 再翻一次不变（重建可以重复执行）
	again := translateHostSpecs(got, nil, pl)
	for k, v := range want {
		if again[k] != v {
			t.Errorf("重复翻译后 %s = %v", k, again[k])
		}
	}
}

func TestSelectTiers(t *testing.T) {
	pl := buildSpecPlan(mofang3CloudProduct(), true)

	bw := specByCode(pl, "bw")
	opts, minQty, priced, nonNumeric := selectTiers(*bw, "monthly")
	if !priced || nonNumeric || minQty != 1 || len(opts) != 3 {
		t.Fatalf("bw: opts=%v min=%d priced=%v nonNumeric=%v", opts, minQty, priced, nonNumeric)
	}
	if opts[0].raw != "10" || opts[2].raw != "50" || opts[2].price != "400.00" {
		t.Fatalf("bw 阶梯 %v", opts)
	}

	// 快照 -1/2：-1 被计价引擎抬成 1，仍落在 [-1, 2)
	snap := specByCode(pl, "snap_num")
	opts, minQty, priced, _ = selectTiers(*snap, "monthly")
	if !priced || minQty != 1 || opts[0].raw != "-1" || opts[1].price != "20.00" {
		t.Fatalf("snap: %v min=%d", opts, minQty)
	}

	// 全是 0 价：不建计价项
	if _, _, priced, _ := selectTiers(*specByCode(pl, "cpu"), "monthly"); priced {
		t.Fatal("cpu 没有加价，不该建计价项")
	}
	// 没有这个周期的价：按 0
	if _, _, priced, _ := selectTiers(*bw, "quarterly"); priced {
		t.Fatal("没给季付价的档按 0")
	}

	// 非魔方云口径下盘性能取值是限速串、带价：改用子项 id 作取值，照样能按档计价
	raw := buildSpecPlan(mofang3CloudProduct(), false)
	io := specByCode(raw, "system_disk_io_limit")
	opts, _, priced, nonNumeric = selectTiers(*io, "monthly")
	if !priced || nonNumeric || len(opts) != 2 || opts[1].price != "20.00" {
		t.Fatalf("io_limit 按子项 id 计价: %v priced=%v nonNumeric=%v", opts, priced, nonNumeric)
	}
}

// 手动/转售商品：机器值重复的配置项改用子项 id，两个子项都保留；实例按选中的子项 id 翻译。
func TestBuildSpecPlan_DuplicateValuesUseSubIDs(t *testing.T) {
	p := mofang3CloudProduct()
	pl := buildSpecPlan(p, false)
	ip := specByCode(pl, "ip_num")
	if ip == nil || len(ip.Options) != 2 || ip.Options[0].Value == ip.Options[1].Value {
		t.Fatalf("ip_num 应保留两个子项且取值不同: %+v", ip)
	}
	if strings.Contains(strings.Join(pl.Warnings, "\n"), "IP数量") {
		t.Fatal("改用子项 id 后不该再提醒重复")
	}
	// 实例选的是第二个子项（增加1个100G）
	var second int64
	for _, co := range p.ConfigOptions {
		if co.Name == "ip_num|IP数量" {
			second = co.Options[1].SrcID
		}
	}
	got := translateHostSpecs(map[string]any{"ip_num": "1"}, map[string]int64{"ip_num": second}, pl)
	if got["ip_num"] != ip.Options[1].Value {
		t.Fatalf("按子项 id 翻译: %v, want %s", got["ip_num"], ip.Options[1].Value)
	}
	// 没有子项 id 时按机器值兜底到第一个
	got = translateHostSpecs(map[string]any{"ip_num": "1"}, nil, pl)
	if got["ip_num"] != ip.Options[0].Value {
		t.Fatalf("兜底: %v", got["ip_num"])
	}
	if !pl.changesHostSpecs() {
		t.Fatal("按子项 id 取值会改实例规格")
	}
}

func TestDiskPerfLevelAndLinWin(t *testing.T) {
	cases := map[string]string{"普通硬盘": "1", "SSD硬盘": "2", "NVMe 极速": "3"}
	for label, want := range cases {
		if got := diskPerfLevel(label, 0); got != want {
			t.Errorf("%s → %s, want %s", label, got, want)
		}
	}
	if got := diskPerfLevel("高速", 1); got != "2" {
		t.Errorf("认不出名称时按顺序：%s", got)
	}
	if v, ok := parseLinWin("lin:40,win:50"); !ok || v != "40" {
		t.Errorf("lin:40,win:50 → %s %v", v, ok)
	}
	if v, ok := parseLinWin("30"); !ok || v != "30" {
		t.Errorf("30 → %s %v", v, ok)
	}
	if _, ok := parseLinWin("win:50"); ok {
		t.Error("只有 win 时取不到 Linux 容量")
	}
}

// 中文名配置项拼出来的编码会撞（「独立IP(100G)」「赠送IP(100G)」→ ip100g），
// 撞了整个商品插入失败、连带它的历史订单外键报错（3.7.6 真实备份里的托管商品）。
func TestBuildSpecPlan_UniqueCodes(t *testing.T) {
	p := &migrate.Product{SrcID: 229, ConfigOptions: []migrate.ConfigOption{
		{SrcID: 11, Name: "独立IP(100G)", Type: "quantity", Options: []migrate.ConfigSubOption{{SrcID: 1, Name: "个"}}},
		{SrcID: 12, Name: "赠送IP(100G)", Type: "dropdown", Options: []migrate.ConfigSubOption{{SrcID: 2, Name: "1个"}, {SrcID: 3, Name: "4个"}}},
		{SrcID: 13, Name: "规格", Type: "dropdown", Options: []migrate.ConfigSubOption{{SrcID: 4, Name: "1U"}}},
	}}
	pl := buildSpecPlan(p, false)
	seen := map[string]bool{}
	for _, sd := range pl.Specs {
		if seen[sd.Code] {
			t.Fatalf("编码重复: %s", sd.Code)
		}
		seen[sd.Code] = true
	}
	if len(pl.Specs) != 3 {
		t.Fatalf("三项都要保留: %+v", pl.Specs)
	}
}

// 3.7.6 备份里的「十堰霄龙」：盘性能是「SSD硬盘」「企业高效硬盘」，名称规则都认成 2 档，
// 下拉里就有两个取值都是 2 的选项。第二个往上找空档成 3，实例按来源值跟着翻。
func TestBuildSpecPlan_DiskPerfDistinctLevels(t *testing.T) {
	sub := func(id int64, name, monthly string) migrate.ConfigSubOption {
		return migrate.ConfigSubOption{SrcID: id, Name: name, Prices: []migrate.Price{{Cycle: "monthly", Price: monthly}}}
	}
	p := &migrate.Product{SrcID: 336, ConfigOptions: []migrate.ConfigOption{
		{SrcID: 1, Name: "system_disk_io_limit|系统盘性能", Type: "dropdown", Options: []migrate.ConfigSubOption{
			sub(11, "400,400,0,0|SSD硬盘", "0"), sub(12, "800,800,0,0|企业高效硬盘", "10")}},
		{SrcID: 2, Name: "data_disk_io_limit|数据盘性能", Type: "dropdown", Options: []migrate.ConfigSubOption{
			sub(21, "1,1,0,0|A", "0"), sub(22, "2,2,0,0|B", "0"), sub(23, "3,3,0,0|C", "0"), sub(24, "4,4,0,0|D", "0")}},
	}}
	pl := buildSpecPlan(p, true)
	sys := specByCode(pl, "system_disk_perf")
	if sys == nil || len(sys.Options) != 2 || sys.Options[0].Value != "2" || sys.Options[1].Value != "3" || sys.Options[1].Prices["monthly"] != "10.00" {
		t.Fatalf("system_disk_perf = %+v", sys)
	}
	if v := pl.Translate["system_disk_io_limit"].Values["800,800,0,0"]; v != "3" {
		t.Fatalf("实例里的企业高效硬盘应翻成 3，得到 %q", v)
	}
	// 四个子项只有三个档：第四个不迁，提醒，实例按 3 档
	data := specByCode(pl, "data_disk_perf")
	if data == nil || len(data.Options) != 3 {
		t.Fatalf("data_disk_perf = %+v", data)
	}
	seen := map[string]bool{}
	for _, o := range data.Options {
		if seen[o.Value] {
			t.Fatalf("取值重复：%+v", data.Options)
		}
		seen[o.Value] = true
	}
	if pl.Translate["data_disk_io_limit"].Values["4,4,0,0"] != "3" || !strings.Contains(strings.Join(pl.Warnings, "\n"), "「D」没有空余的档位") {
		t.Fatalf("第四档的翻译与提醒：%v / %v", pl.Translate["data_disk_io_limit"].Values, pl.Warnings)
	}
}

// 默认值 = 魔方下单页默认选中的：按显示顺序第一个没隐藏的子项。
func TestSpecDefaultValue(t *testing.T) {
	sd := specDef{Options: []specOption{{Value: "6", Hidden: true}, {Value: "4"}, {Value: "8"}}}
	if got := sd.defaultValue(); got != "4" {
		t.Fatalf("跳过隐藏项：%q", got)
	}
	if got := (specDef{Options: []specOption{{Value: "1", Hidden: true}}}).defaultValue(); got != "1" {
		t.Fatalf("全隐藏取第一个：%q", got)
	}
	if got := (specDef{InputType: "number"}).defaultValue(); got != "" {
		t.Fatalf("没有范围的数量型不设默认：%q", got)
	}
	if got := (specDef{InputType: "slider", HasRange: true, Min: 30, Max: 500}).defaultValue(); got != "30" {
		t.Fatalf("拖动条默认最小值：%q", got)
	}
}

// evalTiers 按计价引擎的口径（calcTiered：命中 [start,end) 的段，单价×数量+固定费）算一个数量的价。
func evalTiers(perUnit string, tiers []tierRow, q int64) decimal.Decimal {
	if perUnit != "" {
		return money.Parse(perUnit).Mul(decimal.NewFromInt(q))
	}
	for _, t := range tiers {
		if q < t.Start || (t.End != nil && q >= *t.End) {
			continue
		}
		return money.Parse(t.Unit).Mul(decimal.NewFromInt(q)).Add(money.Parse(t.Flat))
	}
	return decimal.Zero
}

// 魔方的数量拖动条按段累进收费。用 9-08 备份里真实的升降级记录（shd_upgrades.recurring_change）核对：
// 换算成本平台的阶梯后，两个数量的月价差必须和魔方当时收的一模一样。
func TestRangeTiers_MatchesMofangUpgrades(t *testing.T) {
	stage := func(s, e int64, monthly string) migrate.ConfigSubOption {
		return migrate.ConfigSubOption{QtyMin: s, QtyMax: e, Prices: []migrate.Price{{Cycle: "monthly", Price: monthly}}}
	}
	cases := []struct {
		name     string
		co       migrate.ConfigOption
		from, to int64
		delta    string
	}{
		{"IP 1→254", migrate.ConfigOption{Name: "Extra IP Address|IP数量", QtyMin: 1, QtyMax: 254, Options: []migrate.ConfigSubOption{stage(1, 1, "0"), stage(2, 254, "30")}}, 1, 254, "7590"},
		{"IP 1→2", migrate.ConfigOption{Name: "Extra IP Address|IP数量", QtyMin: 1, QtyMax: 254, Options: []migrate.ConfigSubOption{stage(1, 1, "0"), stage(2, 254, "30")}}, 1, 2, "30"},
		{"数据盘 30→500", migrate.ConfigOption{Name: "Disk Space|数据盘", QtyMin: 30, QtyMax: 500, Options: []migrate.ConfigSubOption{stage(30, 30, "0"), stage(31, 500, "0.25")}}, 30, 500, "117.5"},
		{"数据盘 50→500", migrate.ConfigOption{Name: "Disk Space|数据盘", QtyMin: 30, QtyMax: 500, Options: []migrate.ConfigSubOption{stage(30, 30, "0"), stage(31, 500, "0.25")}}, 50, 500, "112.5"},
		{"数据盘 30→31", migrate.ConfigOption{Name: "Disk Space|数据盘", QtyMin: 30, QtyMax: 500, Options: []migrate.ConfigSubOption{stage(30, 30, "0"), stage(31, 500, "0.3")}}, 30, 31, "0.3"},
	}
	for _, c := range cases {
		c.co.Type = "quantity"
		pl := buildSpecPlan(&migrate.Product{ConfigOptions: []migrate.ConfigOption{c.co}}, false)
		sd := pl.Specs[0]
		perUnit, tiers, priced := rangeTiers(sd, "monthly")
		if !priced {
			t.Fatalf("%s: 没有计价", c.name)
		}
		got := evalTiers(perUnit, tiers, c.to).Sub(evalTiers(perUnit, tiers, c.from))
		if !got.Equal(money.Parse(c.delta)) {
			t.Errorf("%s: 月价差 %s，魔方当时收 %s（tiers=%+v）", c.name, got, c.delta, tiers)
		}
		if !evalTiers(perUnit, tiers, sd.Min).IsZero() {
			t.Errorf("%s: 基础量应当 0 元", c.name)
		}
	}
}

// 「幻兽帕鲁」的系统盘：50 默认免费、60~500 每 G 4 元，中间 51~59 是空档。
// 只有一段从 0 起的（附加IP 0~256 每个 50）就是普通按量单价。
func TestQuantitySpec_RangeAndGap(t *testing.T) {
	sub := func(s, e int64, monthly string) migrate.ConfigSubOption {
		return migrate.ConfigSubOption{QtyMin: s, QtyMax: e, Prices: []migrate.Price{{Cycle: "monthly", Price: monthly}}}
	}
	p := &migrate.Product{ConfigOptions: []migrate.ConfigOption{
		{SrcID: 1, Name: "system_disk_size|系统盘", Type: "quantity", QtyMin: 50, QtyMax: 500, Options: []migrate.ConfigSubOption{sub(50, 50, "0"), sub(60, 500, "4")}},
		{SrcID: 2, Name: "ip_num|附加IP数量", Type: "quantity", QtyMin: 0, QtyMax: 256, Options: []migrate.ConfigSubOption{sub(0, 256, "50")}},
		{SrcID: 3, Name: "data_disk_size|数据盘", Type: "quantity", QtyMin: 0, QtyMax: 300, Unit: "GB", Options: []migrate.ConfigSubOption{sub(0, 300, "0")}},
	}}
	pl := buildSpecPlan(p, true)
	sys := specByCode(pl, "system_disk")
	if sys == nil || sys.InputType != "slider" || sys.Min != 50 || sys.Max != 500 || sys.Unit != "GB" || sys.defaultValue() != "50" {
		t.Fatalf("system_disk = %+v", sys)
	}
	_, tiers, _ := rangeTiers(*sys, "monthly")
	for q, want := range map[int64]string{50: "0", 55: "0", 60: "4", 100: "164", 500: "1764"} {
		if got := evalTiers("", tiers, q); !got.Equal(money.Parse(want)) {
			t.Errorf("系统盘 %dG = %s，want %s（tiers=%+v）", q, got, want, tiers)
		}
	}
	if pl.Translate["system_disk_size"].Code != "system_disk" || pl.Translate["data_disk_size"].Code != "data_disk" {
		t.Fatalf("实例规格要跟着改键：%+v", pl.Translate)
	}
	ip := specByCode(pl, "ip_num")
	perUnit, tiers, priced := rangeTiers(*ip, "monthly")
	if !priced || perUnit != "50.00" || tiers != nil || ip.defaultValue() != "0" {
		t.Fatalf("附加IP 应是按量单价 50、默认 0：%q %+v %v / %+v", perUnit, tiers, priced, ip)
	}
	if _, _, priced := rangeTiers(*specByCode(pl, "data_disk"), "monthly"); priced {
		t.Fatal("全是 0 元的不建计价项")
	}
}

// 重建规格：没在本平台变配过的实例，数量型与盘性能按来源实例重新取值（和全新导入一致），
// 其余下拉只改键不改值；变配过的只改键、取值保留，差异写进报告说明。
func TestRebuildHostSpecs(t *testing.T) {
	sub := func(id int64, name string) migrate.ConfigSubOption {
		return migrate.ConfigSubOption{SrcID: id, Name: name}
	}
	p := &migrate.Product{ConfigOptions: []migrate.ConfigOption{
		{SrcID: 1, Name: "ip_num|附加IP数量", Type: "quantity", QtyMin: 0, QtyMax: 256, Options: []migrate.ConfigSubOption{{QtyMin: 0, QtyMax: 256}}},
		{SrcID: 2, Name: "data_disk_size|数据盘", Type: "quantity", QtyMin: 0, QtyMax: 500},
		{SrcID: 3, Name: "cpu|CPU", Type: "dropdown", Options: []migrate.ConfigSubOption{{Name: "4|4核"}}},
		{SrcID: 4, Name: "system_disk_io_limit|系统盘性能", Type: "dropdown", Options: []migrate.ConfigSubOption{
			sub(11, "400,400,0,0|SSD硬盘"), sub(12, "800,800,0,0|企业高效硬盘")}},
	}}
	pl := buildSpecPlan(p, true)
	src := map[string]any{"ip_num": int64(3), "data_disk_size": int64(100), "cpu": "8", "system_disk_io_limit": "800,800,0,0"}
	// 2.3.x 导入后的样子：附加IP存成子项值、盘性能两档都翻成了 2
	cur := map[string]any{"ip_num": "1", "data_disk_size": "50", "cpu": "4", "system_disk_perf": "2"}

	got, notes := rebuildHostSpecs(cur, src, nil, pl, false, nil)
	if got["ip_num"] != int64(3) || got["data_disk"] != int64(100) || got["cpu"] != "4" ||
		got["system_disk_perf"] != "3" || got["data_disk_size"] != nil {
		t.Fatalf("没变配过：%v", got)
	}
	if len(notes) != 3 {
		t.Fatalf("三项改了取值，都要写进报告：%v", notes)
	}

	// 在本平台把附加IP升到 5：备份里的 3 是旧值，不能盖掉
	cur = map[string]any{"ip_num": "5", "data_disk": "100", "cpu": "4", "system_disk_perf": "2"}
	got, notes = rebuildHostSpecs(cur, src, nil, pl, true, map[string]any{"ip_num": "5"})
	if got["ip_num"] != "5" || got["system_disk_perf"] != "2" || got["data_disk"] != "100" {
		t.Fatalf("变配过的取值应保留：%v", got)
	}
	if len(notes) != 2 || !strings.Contains(strings.Join(notes, "；"), "ip_num 保留 5") {
		t.Fatalf("保留的差异要写进报告：%v", notes)
	}

	// 2.4.0.0 的重建已经把升到 5 的附加IP 改回了备份里的 3：恢复成变配后的 5。
	// 变配记录里存的还是改名前的键（data_disk_size）也要认得
	cur = map[string]any{"ip_num": int64(3), "data_disk": int64(100), "cpu": "4", "system_disk_perf": "3"}
	got, notes = rebuildHostSpecs(cur, src, nil, pl, true, map[string]any{"ip_num": "5", "data_disk_size": "200"})
	if got["ip_num"] != "5" || got["data_disk"] != "200" || got["system_disk_perf"] != "3" {
		t.Fatalf("被 2.4.0.0 改回的应恢复：%v", got)
	}
	if len(notes) != 2 || !strings.Contains(notes[0]+notes[1], "恢复成本平台最近一次变配后的值") {
		t.Fatalf("恢复的要写进报告：%v", notes)
	}

	// 已经对齐的再跑一遍：不再改、不再报
	got, notes = rebuildHostSpecs(map[string]any{"ip_num": int64(3), "data_disk": int64(100), "cpu": "4", "system_disk_perf": "3"}, src, nil, pl, false, nil)
	if len(notes) != 0 || got["system_disk_perf"] != "3" {
		t.Fatalf("重复执行应无变化：%v %v", got, notes)
	}
}

// 拖动条里有个 [0,0] 子项（免费基础段）又有收费段：[0,0] 不能扩成整段盖住后面的段。
// 魔方累进：[0,0] 贡献 0 个单位，[1,10] 每个 5 元 → 就是按量 5 元。
func TestQuantityZeroRangeSub(t *testing.T) {
	price := func(m string) []migrate.Price { return []migrate.Price{{Cycle: "monthly", Price: m}} }
	p := &migrate.Product{ConfigOptions: []migrate.ConfigOption{
		{SrcID: 1, Name: "ip_num|附加IP", Type: "quantity", QtyMin: 0, QtyMax: 10, Options: []migrate.ConfigSubOption{
			{QtyMin: 0, QtyMax: 0, Prices: price("0")}, {QtyMin: 1, QtyMax: 10, Prices: price("5")}}},
		// 只有一个没写区间的子项：仍是整段同价
		{SrcID: 2, Name: "bw|带宽", Type: "quantity", QtyMin: 5, QtyMax: 100, Options: []migrate.ConfigSubOption{
			{QtyMin: 0, QtyMax: 0, Prices: price("2")}}},
	}}
	pl := buildSpecPlan(p, true)
	perUnit, tiers, priced := rangeTiers(*specByCode(pl, "ip_num"), "monthly")
	if !priced || perUnit != "5.00" || tiers != nil {
		t.Fatalf("附加IP 应是按量 5 元：%q %+v %v", perUnit, tiers, priced)
	}
	bw := specByCode(pl, "bw")
	if len(bw.Stages) != 1 || bw.Stages[0].Start != 5 || bw.Stages[0].End != 100 {
		t.Fatalf("单个没写区间的子项应扩成整段：%+v", bw.Stages)
	}
}
