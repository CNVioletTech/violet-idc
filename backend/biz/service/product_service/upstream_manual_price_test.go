package product_service

import (
	"context"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// 要手填价格的规格有结构化标记（FollowSpec.NeedsManualPrice），三种来源各一例；
// 价格齐全的规格、上游本来就不标价的规格（区域）不标。
func TestBuildFollowPlan_ManualPriceFlags(t *testing.T) {
	up, _ := (&fakeCatalog{cpu2Month: "18.00"}).GetUpstreamProduct(context.Background(), nil)
	// ① 渠道说读不出价：付费镜像
	up.Specs = append(up.Specs, plugin.ProductSpec{Code: "image_id", Name: "镜像", Type: "select",
		Options: []plugin.ProductSpecOption{{Label: "CentOS", Value: "1"}, {Label: "Windows", Value: "2"}}})
	up.MarkManualPrice("image_id", "上游有付费镜像（Windows）")
	up.MarkManualPrice("image_id", "第二次记的原因不覆盖")
	// ② 档位不是数值：上游给了价，但值是 "ssd" / "hdd"
	up.Specs = append(up.Specs, plugin.ProductSpec{Code: "disk_type", Name: "磁盘类型", Type: "select",
		Options: []plugin.ProductSpecOption{{Label: "SSD", Value: "ssd"}, {Label: "HDD", Value: "hdd"}}})
	up.Prices = append(up.Prices,
		plugin.UpstreamPrice{SpecCode: "disk_type", Value: "ssd", Prices: map[string]string{"37": "0.00", "40": "0.00"}},
		plugin.UpstreamPrice{SpecCode: "disk_type", Value: "hdd", Prices: map[string]string{"37": "-5.00", "40": "-50.00"}})
	// ③ 有些周期上游没给价：IP 只有月付价，年付缺
	up.Specs = append(up.Specs, plugin.ProductSpec{Code: "ip_num", Name: "IP 数", Unit: "个", Type: "number", Min: 1, Max: 8})
	up.Prices = append(up.Prices, plugin.UpstreamPrice{SpecCode: "ip_num", PerUnit: true, Prices: map[string]string{"37": "5.00"}})
	// ④ 档位里有一档在年付缺价（缺的档会落进相邻更低档的阶梯）
	for i := range up.Prices {
		if up.Prices[i].SpecCode == "cpu" && up.Prices[i].Value == "2" {
			delete(up.Prices[i].Prices, "40")
		}
	}

	fp := BuildFollowPlan(up, Markup{Type: "percent", Value: "10", Rounding: "cent"}, nil)
	got := map[string]FollowSpec{}
	for _, sp := range fp.Specs {
		got[sp.Code] = sp
	}
	if s := got["image_id"]; !s.NeedsManualPrice || s.ManualPriceReason != "上游有付费镜像（Windows）" || len(s.ManualPriceCycles) != 0 {
		t.Errorf("付费镜像：%+v", s)
	}
	if s := got["disk_type"]; !s.NeedsManualPrice || s.ManualPriceReason != "档位不是数值，无法自动按档定价" || s.Priced {
		t.Errorf("非数值档位：%+v", s)
	}
	if s := got["ip_num"]; !s.NeedsManualPrice || len(s.ManualPriceCycles) != 1 || s.ManualPriceCycles[0] != 4 {
		t.Errorf("IP 年付缺价：%+v", s)
	}
	if s := got["cpu"]; !s.NeedsManualPrice || len(s.ManualPriceCycles) != 1 || s.ManualPriceCycles[0] != 4 {
		t.Errorf("CPU 年付缺一档：%+v", s)
	}
	for _, code := range []string{"data_center_id", "memory", "bw", "data_disk_size"} {
		if got[code].NeedsManualPrice {
			t.Errorf("%s 不该标要手填：%+v", code, got[code])
		}
	}
	// 批量预览的明细：周期给编码和名字
	mp := manualPricesOf(fp)
	if len(mp) != 4 {
		t.Fatalf("要手填的规格：%+v", mp)
	}
	for _, m := range mp {
		if m.SpecCode == "ip_num" && (len(m.CycleNames) != 1 || m.CycleNames[0] != "年付" || m.SpecName != "IP 数") {
			t.Errorf("IP 明细：%+v", m)
		}
	}

	// 价格齐全的商品：一个都不标
	full, _ := (&fakeCatalog{cpu2Month: "18.00"}).GetUpstreamProduct(context.Background(), nil)
	if mp := manualPricesOf(BuildFollowPlan(full, Markup{Type: "fixed", Value: "0", Rounding: "cent"}, nil)); len(mp) != 0 {
		t.Errorf("价格齐全不该有手填：%+v", mp)
	}
}

// 「要手填」漏判：上游规格有 3 档，渠道只给了其中 2 档的价（第 3 档在所有周期都没价），
// 导入后第 3 档落进第 2 档的阶梯 [2, ∞)，按 2 核价成交；要标「要手填」。
func TestManualPriceFlagsOptionWithoutAnyPrice(t *testing.T) {
	up := &plugin.UpstreamProduct{Cycles: []plugin.UpstreamCycle{
		{ID: "m", Name: "月", Months: 1, Price: "10.00"}, {ID: "y", Name: "年", Months: 12, Price: "100.00"}},
		Specs: []plugin.ProductSpec{{Code: "cpu", Name: "CPU", Type: "select",
			Options: []plugin.ProductSpecOption{{Label: "1核", Value: "1"}, {Label: "2核", Value: "2"}, {Label: "8核", Value: "8"}}}},
		Prices: []plugin.UpstreamPrice{
			{SpecCode: "cpu", Value: "1", Prices: map[string]string{"m": "0.00", "y": "0.00"}},
			{SpecCode: "cpu", Value: "2", Prices: map[string]string{"m": "10.00", "y": "100.00"}},
		}}
	fp := BuildFollowPlan(up, Markup{Type: "fixed", Value: "0", Rounding: "cent"}, nil)
	sp := fp.Specs[0]
	if !sp.NeedsManualPrice || len(sp.ManualPriceCycles) != 2 {
		t.Errorf("8 核这一档没有任何周期的价，应标「要手填」且两个周期都缺：%+v", sp)
	}
	// 档位都有价的不标
	up.Prices = append(up.Prices, plugin.UpstreamPrice{SpecCode: "cpu", Value: "8", Prices: map[string]string{"m": "40.00", "y": "400.00"}})
	if sp := BuildFollowPlan(up, Markup{Type: "fixed", Value: "0", Rounding: "cent"}, nil).Specs[0]; sp.NeedsManualPrice {
		t.Errorf("每档都有价时不该标「要手填」：%+v", sp)
	}
}
