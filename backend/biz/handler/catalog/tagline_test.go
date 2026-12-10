package catalog

import "testing"

func TestFirstTaglineLine(t *testing.T) {
	for in, want := range map[string]string{
		"":      "",
		"弹性可扩展": "弹性可扩展",
		"  省级骨干线路  \n机房值守\n上架快": "省级骨干线路",
		"\r\n\r\n第一行\r\n第二行":    "第一行",
	} {
		if got := firstTaglineLine(in); got != want {
			t.Errorf("firstTaglineLine(%q) = %q，应为 %q", in, got, want)
		}
	}
}
