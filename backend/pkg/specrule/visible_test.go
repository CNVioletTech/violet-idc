package specrule

import (
	"maps"
	"testing"
)

// chainSpecs a 要 b=1，b 要 c=1；故意把子项排在父项前面。
var chainSpecs = []Spec{
	{Code: "a", When: map[string]string{"b": "1"}},
	{Code: "b", When: map[string]string{"c": "1"}},
	{Code: "c"},
}

func TestVisible_Chain(t *testing.T) {
	for _, c := range []struct {
		sel     Selection
		a, b, c bool
	}{
		{Selection{"c": "0", "b": "1", "a": "9"}, false, false, true}, // 父项自己就藏着：子项跟着藏
		{Selection{"c": "1", "b": "1", "a": "9"}, true, true, true},
		{Selection{"c": "1", "b": "2", "a": "9"}, false, true, true},
		{Selection{"b": "1", "a": "9"}, false, false, true},
		{Selection{"c": "1.0", "b": " 1 "}, true, true, true}, // 条件按取值比，不按字面
		{Selection{"c": "1e0", "b": "1"}, true, true, true},
	} {
		got := Visible(chainSpecs, c.sel)
		if want := map[string]bool{"a": c.a, "b": c.b, "c": c.c}; !maps.Equal(got, want) {
			t.Errorf("%v → %v，应为 %v", c.sel, got, want)
		}
	}
	// 互相依赖（配错了）：不死循环，都按不显示
	loop := []Spec{{Code: "x", When: map[string]string{"y": "1"}}, {Code: "y", When: map[string]string{"x": "1"}}}
	if got := Visible(loop, Selection{"x": "2", "y": "1"}); got["y"] {
		t.Errorf("互相依赖：%v", got)
	}
}

// 老机器上没有父项的记录：已经在机器上的子项算生效；父项有记录、对不上的照样不算。
func TestVisibleOnMachine(t *testing.T) {
	on := map[string]bool{"a": true}
	if got := VisibleOnMachine(chainSpecs, Selection{"a": "9"}, on); !got["a"] || got["b"] {
		t.Errorf("没有父项记录：%v", got)
	}
	if got := VisibleOnMachine(chainSpecs, Selection{"a": "9", "b": "2"}, on); got["a"] {
		t.Errorf("父项对不上：%v", got)
	}
	if got := VisibleOnMachine(chainSpecs, Selection{"a": "9"}, nil); got["a"] {
		t.Errorf("不在机器上的：%v", got)
	}
}

func TestFillRevealed(t *testing.T) {
	specs := []Spec{
		{Code: "line", Options: []Option{{Value: "1"}, {Value: "2"}}},
		{Code: "bw2", Options: []Option{{Value: "20"}}, When: map[string]string{"line": "2"}},
		{Code: "ip", Options: []Option{{Value: "1"}}},
	}
	paid := map[string]bool{"bw2": true, "ip": true}
	on := map[string]bool{"line": true}
	before := map[string]bool{"line": true, "ip": true}
	m := map[string]any{"line": "2"}
	if missing := FillRevealed(specs, m, paid, before, on); len(missing) != 0 || m["bw2"] != "20" {
		t.Errorf("这次才出现的没补：%v 缺 %v", m, missing)
	}
	if _, has := m["ip"]; has {
		t.Errorf("机器上一直没有的不该补：%v", m)
	}
}
