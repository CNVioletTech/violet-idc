package product_service

import "testing"

func TestMarkup(t *testing.T) {
	cases := []struct {
		mk       Markup
		base, bp string
		comp, cp string
	}{
		{Markup{Type: "fixed", Value: "10", Rounding: "cent"}, "39.00", "49.00", "18.00", "18.00"},   // 固定加价不碰部件
		{Markup{Type: "percent", Value: "30", Rounding: "cent"}, "39.00", "50.70", "18.00", "23.40"}, // 比例加价两边都加
		{Markup{Type: "percent", Value: "30", Rounding: "dime_up"}, "39.01", "50.80", "18.01", "23.50"},
		{Markup{Type: "percent", Value: "30", Rounding: "yuan_up"}, "39.00", "51.00", "18.00", "24.00"},
		{Markup{Type: "fixed", Value: "0", Rounding: "cent"}, "0.00", "0.00", "0.10", "0.10"},
		// 按上游标准价定价：负数是折扣（标准价九折 / 标准价减 5 块），差价同样只有比例加价参与
		{Markup{Type: "percent", Value: "-10", Rounding: "cent", Basis: BasisStandard}, "100.00", "90.00", "20.00", "18.00"},
		{Markup{Type: "fixed", Value: "-5", Rounding: "cent", Basis: BasisStandard}, "100.00", "95.00", "20.00", "20.00"},
	}
	for _, c := range cases {
		if got := c.mk.Base(c.base); got != c.bp {
			t.Errorf("%+v Base(%s) = %s, want %s", c.mk, c.base, got, c.bp)
		}
		if got := c.mk.Component(c.comp, 2); got != c.cp {
			t.Errorf("%+v Component(%s) = %s, want %s", c.mk, c.comp, got, c.cp)
		}
	}
	// 按量单价保留 4 位
	if got := (Markup{Type: "percent", Value: "30", Rounding: "cent"}).Component("0.1000", 4); got != "0.1300" {
		t.Errorf("per-unit = %s", got)
	}
	for _, bad := range []map[string]any{
		{"type": "gift"}, {"type": "fixed", "value": "abc"}, {"type": "percent", "value": "-5"}, {"type": "fixed", "rounding": "floor"},
		{"type": "percent", "value": "-5", "basis": "list"},          // 基准只有 cost / standard
		{"type": "percent", "value": "-120", "basis": BasisStandard}, // 折扣打过头，售价成负
	} {
		if _, err := ParseMarkup(bad); err == nil {
			t.Errorf("应拒绝 %v", bad)
		}
	}
	mk, err := ParseMarkup(map[string]any{"type": "percent", "value": 30})
	if err != nil || mk.Value != "30" || mk.Rounding != "cent" {
		t.Errorf("默认值：%+v %v", mk, err)
	}
	if mk, err := ParseMarkup(nil); err != nil || mk.Type != "fixed" || mk.Value != "0" {
		t.Errorf("空规则应视为不加价：%+v %v", mk, err)
	}
	// 基准缺省 = 成本价（老数据没有这个字段），负数照旧拒掉
	if mk, err := ParseMarkup(map[string]any{"type": "percent", "value": "10"}); err != nil || mk.EffectiveBasis() != BasisCost {
		t.Errorf("基准缺省应是 cost：%+v %v", mk, err)
	}
	if mk, err := ParseMarkup(map[string]any{"type": "percent", "value": "-10", "basis": BasisStandard}); err != nil || mk.Basis != BasisStandard {
		t.Errorf("标准价基准允许负数：%+v %v", mk, err)
	}
	if m := (Markup{Type: "fixed", Value: "1", Rounding: "cent"}).Map(); m["basis"] != BasisCost {
		t.Errorf("出参要带上基准：%v", m)
	}
}
