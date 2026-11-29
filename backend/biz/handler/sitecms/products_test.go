package sitecms

import (
	"reflect"
	"testing"
)

func prods(catID int64, ids ...int64) []homeProductItem {
	out := make([]homeProductItem, 0, len(ids))
	for _, id := range ids {
		out = append(out, homeProductItem{Id: id, CategoryId: catID})
	}
	return out
}

func groupShape(groups []homeProductGroup) map[string][]int64 {
	out := map[string][]int64{}
	for _, g := range groups {
		for _, p := range g.Products {
			out[g.Name] = append(out[g.Name], p.Id)
		}
	}
	return out
}

func groupNames(groups []homeProductGroup) []string {
	out := []string{}
	for _, g := range groups {
		out = append(out, g.Name)
	}
	return out
}

func TestGroupProducts(t *testing.T) {
	root := catNode{Id: 1, Name: "云服务器", Code: "cvm"}
	hk := catNode{Id: 11, Name: "香港", Code: "hk"}
	jp := catNode{Id: 12, Name: "日本", Code: "jp"}
	empty := catNode{Id: 13, Name: "空的二级", Code: "e"}

	// 没有二级分类：一组，标题是一级的展示名（后台可能改了官网显示名）
	g := groupProducts(root, "弹性计算", nil, map[int64]int64{1: 1}, prods(1, 100, 101), 0)
	if !reflect.DeepEqual(groupNames(g), []string{"弹性计算"}) || len(g[0].Products) != 2 {
		t.Fatalf("无二级分类应只有一组: %+v", g)
	}

	// 有二级分类：一级自己名下的商品排最前、标题用一级名；空的二级不出组；
	// 更深一层（111 挂在香港下面）归到香港那组
	groupOf := map[int64]int64{1: 1, 11: 11, 12: 12, 13: 13, 111: 11}
	items := append(append(append(prods(12, 300), prods(1, 100)...), prods(11, 200, 201)...), prods(111, 202)...)
	g = groupProducts(root, "云服务器", []catNode{hk, jp, empty}, groupOf, items, 0)
	if !reflect.DeepEqual(groupNames(g), []string{"云服务器", "香港", "日本"}) {
		t.Fatalf("分组顺序/标题不对: %v", groupNames(g))
	}
	if want := map[string][]int64{"云服务器": {100}, "香港": {200, 201, 202}, "日本": {300}}; !reflect.DeepEqual(groupShape(g), want) {
		t.Fatalf("分组内容不对: %v", groupShape(g))
	}
	if flat := flattenGroups(g); len(flat) != 5 || flat[0].Id != 100 || flat[4].Id != 300 {
		t.Fatalf("摊平应按分组顺序: %+v", flat)
	}

	// 每组截断（自动取商品时）
	g = groupProducts(root, "云服务器", []catNode{hk, jp}, groupOf, items, 2)
	if want := map[string][]int64{"云服务器": {100}, "香港": {200, 201}, "日本": {300}}; !reflect.DeepEqual(groupShape(g), want) {
		t.Fatalf("每组最多 2 个: %v", groupShape(g))
	}

	// 显式勾选的商品后来被挪到树外：算在一级自己名下，不丢
	g = groupProducts(root, "云服务器", []catNode{hk}, map[int64]int64{1: 1, 11: 11}, append(prods(999, 900), prods(11, 200)...), 0)
	if want := map[string][]int64{"云服务器": {900}, "香港": {200}}; !reflect.DeepEqual(groupShape(g), want) {
		t.Fatalf("树外商品应归一级: %v", groupShape(g))
	}

	// 没商品：空数组而不是 nil（前端按 length 判断）
	if g := groupProducts(root, "x", []catNode{hk}, groupOf, nil, 4); g == nil || len(g) != 0 {
		t.Fatalf("无商品应返回空数组: %#v", g)
	}
}
