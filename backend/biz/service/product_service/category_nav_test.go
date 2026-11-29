package product_service

import (
	"testing"
)

func navRow(id, parent int64, enabled bool) NavCategoryRow {
	return NavCategoryRow{NavCategory: NavCategory{Id: id, ParentId: parent, Name: "c"}, Enabled: enabled}
}

func TestBuildCategoryNav(t *testing.T) {
	rows := []NavCategoryRow{
		navRow(1, 0, true),   // A 一级：直属 1 + A1 的 2；A2 停用不算
		navRow(11, 1, true),  // A1
		navRow(12, 1, false), // A2 停用
		navRow(2, 0, false),  // B 一级停用：整组不露出
		navRow(21, 2, true),  // B1
		navRow(3, 0, true),   // C 没货
		navRow(4, 0, true),   // D 只有直属商品
		navRow(41, 4, true),  // D1 没货
		navRow(5, 999, true), // E 上级不存在 → 按一级
		navRow(6, 0, true),   // F 只有子分类有货：要露出来当分组
		navRow(61, 6, true),  // F1
		navRow(62, 61, true), // 历史上的第三级：照样往上累加
	}
	direct := map[int64]int{1: 1, 11: 2, 12: 5, 21: 3, 4: 4, 5: 1, 62: 7}
	got := BuildCategoryNav(rows, direct)

	type want struct {
		id, parent int64
		count      int
	}
	exp := []want{{1, 0, 3}, {11, 1, 2}, {4, 0, 4}, {5, 0, 1}, {6, 0, 7}, {61, 6, 7}, {62, 61, 7}}
	if len(got) != len(exp) {
		t.Fatalf("got %d items %+v, want %d", len(got), got, len(exp))
	}
	for i, e := range exp {
		g := got[i]
		if g.Id != e.id || g.ParentId != e.parent || g.Count != e.count {
			t.Errorf("#%d got {id=%d parent=%d count=%d}, want %+v", i, g.Id, g.ParentId, g.Count, e)
		}
	}
}

func TestBuildCategoryNav_EmptyAndCycle(t *testing.T) {
	if got := BuildCategoryNav(nil, map[int64]int{1: 1}); len(got) != 0 {
		t.Fatalf("no categories: %+v", got)
	}
	// 环（脏数据）：谁都不是一级，不露出、也不能死循环
	rows := []NavCategoryRow{navRow(1, 2, true), navRow(2, 1, true)}
	if got := BuildCategoryNav(rows, map[int64]int{1: 1}); len(got) != 0 {
		t.Fatalf("cycle: %+v", got)
	}
}

func TestPublicCategoryDescription(t *testing.T) {
	cases := map[string]string{
		"":               "",
		"  双线 BGP，低延迟  ": "双线 BGP，低延迟",
		"迁移自 魔方财务 3.7.6": "",
		"迁移自 魔方财务：来源分类缺失的商品放这里": "",
		"不是迁移自 xx": "不是迁移自 xx",
	}
	for in, want := range cases {
		if got := PublicCategoryDescription(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
