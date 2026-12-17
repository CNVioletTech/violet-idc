package provisioner

// 批量导入要的上游目录（plugin.UpstreamCatalogLister）：老财务（魔方财务 3.x）。
//
//	GET api/product/list  （不登录）全部商品：id / type / gid / name / product_price / billingcycle_zh …，
//	                       有分组 id、没有分组名
//	GET cart/all          （要登录）按分组的目录：products[{id, name, products[{id, type, name}]}]
//
// 两个接口的字段照真 3.7.6 实抓（见 biz/handler/zjmfcompat/finance.go 的注释）。
// cart/all 拿不到时按 gid 分组，名字写「分组 #gid」。

import (
	"context"
	"net/http"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

// ListUpstreamCatalog 实现 plugin.UpstreamCatalogLister。
func (p *mofangFinancePlugin) ListUpstreamCatalog(ctx context.Context) (*plugin.UpstreamCatalog, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	r, err := c.CallNoAuth(ctx, http.MethodGet, "api/product/list", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 读取上游商品目录失败")
	}
	out := &plugin.UpstreamCatalog{Groups: []plugin.UpstreamCatalogGroup{}, Items: []plugin.UpstreamCatalogItem{}, Warnings: []string{}}
	for _, k := range [][]string{{"data", "currency_code"}, {"data", "currency"}, {"currency"}} {
		if v, ok := r.Get(k...).(string); ok && strings.TrimSpace(v) != "" {
			out.Currency = strings.ToUpper(strings.TrimSpace(v))
			break
		}
	}

	items := map[string]*plugin.UpstreamCatalogItem{}
	var listOrder []string
	gidOf := map[string]string{}
	for _, it := range r.List("data", "list") {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(anyToStr(m["id"]))
		if id == "" || items[id] != nil {
			continue
		}
		item := &plugin.UpstreamCatalogItem{ID: id, Name: strings.TrimSpace(anyToStr(m["name"])),
			Type:   strings.TrimSpace(anyToStr(m["type"])),
			Price:  firstNonEmptyStr(anyToStr(m["product_price"]), anyToStr(m["price"])),
			Cycle:  firstNonEmptyStr(anyToStr(m["billingcycle_zh"]), anyToStr(m["cycle"]), anyToStr(m["billingcycle"])),
			Params: map[string]string{"upstream_pid": id}}
		switch strings.ToLower(strings.TrimSpace(anyToStr(m["pay_type"]))) {
		case "free", "onetime":
			item.Unsupported = "上游是免费 / 一次性付费商品，本地没有对应的计费周期，不能跟随上游导入"
		}
		if gid := strings.TrimSpace(anyToStr(m["gid"])); gid != "" && gid != "0" {
			gidOf[id] = gid
		}
		items[id] = item
		listOrder = append(listOrder, id)
	}

	var ordered []string
	placed := map[string]bool{}
	all, aerr := c.Call(ctx, http.MethodGet, "cart/all", nil)
	if aerr == nil && all.OK() {
		for _, gAny := range all.List("data", "products") {
			gm, ok := gAny.(map[string]any)
			if !ok {
				continue
			}
			gid := strings.TrimSpace(anyToStr(gm["id"]))
			prods, _ := gm["products"].([]any)
			if gid == "" || len(prods) == 0 {
				continue
			}
			out.Groups = append(out.Groups, plugin.UpstreamCatalogGroup{ID: gid, Name: strings.TrimSpace(anyToStr(gm["name"]))})
			for _, pAny := range prods {
				pm, ok := pAny.(map[string]any)
				if !ok {
					continue
				}
				id := strings.TrimSpace(anyToStr(pm["id"]))
				if id == "" || placed[id] {
					continue
				}
				placed[id] = true
				item := items[id]
				if item == nil {
					item = &plugin.UpstreamCatalogItem{ID: id, Name: strings.TrimSpace(anyToStr(pm["name"])),
						Type: strings.TrimSpace(anyToStr(pm["type"])), Params: map[string]string{"upstream_pid": id}}
					items[id] = item
				}
				item.GroupID = gid
				ordered = append(ordered, id)
			}
		}
	} else {
		msg := "读不到上游的分组名（GET /cart/all"
		if aerr != nil {
			msg += "：" + aerr.Error()
		} else if all != nil && all.Msg != "" {
			msg += "：" + all.Msg
		}
		out.Warnings = append(out.Warnings, msg+"），按上游分组编号归组，名字写成「分组 #编号」")
	}
	// cart/all 没覆盖到的（或根本没拿到）：按 api/product/list 的 gid 归组
	seenGroup := map[string]bool{}
	for _, g := range out.Groups {
		seenGroup[g.ID] = true
	}
	for _, id := range listOrder {
		if placed[id] {
			continue
		}
		if gid := gidOf[id]; gid != "" {
			items[id].GroupID = gid
			if !seenGroup[gid] {
				seenGroup[gid] = true
				out.Groups = append(out.Groups, plugin.UpstreamCatalogGroup{ID: gid, Name: "分组 #" + gid})
			}
		}
		ordered = append(ordered, id)
	}
	for _, id := range ordered {
		it := items[id]
		it.Kind, it.TypeName = financeKind(it.Type)
		out.Items = append(out.Items, *it)
	}
	return out, nil
}

// financeKind 老财务商品 type → 本地业务线种类与给人看的类型名。
// type 是老财务自己的词汇（dcimcloud 魔方云、dcim 物理机、hostingaccount 虚拟主机…），认不全，
// 认不出的归「其他」，后台可以逐个改。
func financeKind(t string) (kind, name string) {
	low := strings.ToLower(strings.TrimSpace(t))
	names := map[string]string{
		"dcimcloud": "魔方云", "cloud": "云服务器", "dcim": "物理机（DCIM）", "server": "服务器",
		"hostingaccount": "虚拟主机", "ssl": "SSL 证书", "other": "其他", "common": "通用",
	}
	name = names[low]
	if name == "" {
		name = t
	}
	switch {
	case low == "":
		return "", "未识别"
	case strings.Contains(low, "cloud") || strings.Contains(low, "vps"):
		return plugin.CatalogKindVM, name
	case strings.Contains(low, "dcim") || strings.Contains(low, "dedicated") || low == "server":
		return plugin.CatalogKindDedicated, name
	case strings.Contains(low, "ssl"):
		return plugin.CatalogKindSSL, name
	}
	return plugin.CatalogKindGeneric, name
}

// UpstreamProductRef 实现 plugin.UpstreamCatalogLister。
func (*mofangFinancePlugin) UpstreamProductRef(params map[string]any) string {
	return financePID(params)
}

var _ plugin.UpstreamCatalogLister = (*mofangFinancePlugin)(nil)
