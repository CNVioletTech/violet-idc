package provisioner

// 批量导入要的上游目录（plugin.UpstreamCatalogLister）：魔方 V10。
//
//	GET api/v1/product                           （不登录）全部可代理商品，没有分组——这份是全集
//	GET api/v1/group/product                     （不登录）二级分组 + 组内商品 + 承接模块；只含魔方云 /
//	                                              物理机 / 通用产品等几种模块的商品，老版本 V10 没有这个接口
//	GET console/v1/product/group/second / first  （不登录）二级分组的上级、一级分组名（尽力而为）
//	GET api/v1/product/{id}/resource             （不登录）上面都没给模块的商品逐个探，最多 4 个并发
//
// 出处：ZJMF-CBAP app/api/controller/ProductController.php（product / groupProduct）、
// app/home/controller/ProductController.php（productGroupFirstList / productGroupSecondList）、route/api.php、route/home.php。

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

// zjmfModuleProbeMax 一次列目录最多逐个探多少个商品的承接模块（上游商品很多又没有分组接口时别打太狠）。
const zjmfModuleProbeMax = 200

// ListUpstreamCatalog 实现 plugin.UpstreamCatalogLister。
func (p *zjmfPlugin) ListUpstreamCatalog(ctx context.Context) (*plugin.UpstreamCatalog, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	r, err := c.CallNoAuth(ctx, http.MethodGet, "api/v1/product", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 读取上游商品目录失败")
	}
	out := &plugin.UpstreamCatalog{Currency: strings.ToUpper(strings.TrimSpace(r.Str("data", "currency_code"))),
		Groups: []plugin.UpstreamCatalogGroup{}, Items: []plugin.UpstreamCatalogItem{}, Warnings: []string{}}

	// 全集：上游目录接口（顺序照上游）
	items := map[string]*plugin.UpstreamCatalogItem{}
	var listOrder []string
	// 没有分组接口时的兜底：目录项自己带的分组（本站供货侧 /zjmf 的目录就带 product_group_name）
	fallbackGroup := map[string]plugin.UpstreamCatalogGroup{}
	var fallbackOrder []string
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
			Price: anyToStr(m["price"]), Cycle: anyToStr(m["cycle"]),
			Type:   strings.TrimSpace(anyToStr(m["module"])),
			Params: map[string]string{"upstream_product_id": id}}
		if gid := strings.TrimSpace(anyToStr(firstNonNil(m["product_group_id"], m["gid"]))); gid != "" && gid != "0" {
			item.GroupID = gid
			if _, seen := fallbackGroup[gid]; !seen {
				name := strings.TrimSpace(anyToStr(m["product_group_name"]))
				if name == "" {
					name = "分组 #" + gid
				}
				fallbackGroup[gid] = plugin.UpstreamCatalogGroup{ID: gid, Name: name}
				fallbackOrder = append(fallbackOrder, gid)
			}
		}
		item.Cycle = strings.TrimSpace(item.Cycle)
		if pt := strings.ToLower(strings.TrimSpace(anyToStr(m["pay_type"]))); pt == "free" || pt == "onetime" {
			item.Unsupported = "上游是免费 / 一次性付费商品，本地没有对应的计费周期，不能跟随上游导入"
		}
		items[id] = item
		listOrder = append(listOrder, id)
	}

	// 分组：二级分组 + 组内商品（顺序照上游的分组排序）
	var ordered []string
	placed := map[string]bool{}
	g, gerr := c.CallNoAuth(ctx, http.MethodGet, "api/v1/group/product", nil)
	if gerr == nil && g.OK() {
		if out.Currency == "" {
			out.Currency = strings.ToUpper(strings.TrimSpace(g.Str("data", "currency")))
		}
		for _, gAny := range g.List("data", "products") {
			gm, ok := gAny.(map[string]any)
			if !ok {
				continue
			}
			gid := strings.TrimSpace(anyToStr(gm["id"]))
			if gid == "" {
				continue
			}
			out.Groups = append(out.Groups, plugin.UpstreamCatalogGroup{ID: gid, Name: strings.TrimSpace(anyToStr(gm["name"]))})
			prods, _ := gm["products"].([]any)
			for _, pAny := range prods {
				pm, ok := pAny.(map[string]any)
				if !ok {
					continue
				}
				id := strings.TrimSpace(anyToStr(pm["id"]))
				if id == "" || placed[id] {
					continue // 服务器组下有几台服务器，上游 left join 会把同一个商品连出几行
				}
				placed[id] = true
				item := items[id]
				if item == nil {
					// 上游目录接口有 30 天缓存，新上的商品可能只在分组接口里
					item = &plugin.UpstreamCatalogItem{ID: id, Name: strings.TrimSpace(anyToStr(pm["name"])),
						Params: map[string]string{"upstream_product_id": id}}
					items[id] = item
				}
				item.GroupID = gid
				if mod := firstNonEmptyStr(strings.TrimSpace(anyToStr(pm["module"])), strings.TrimSpace(anyToStr(pm["sgs_module"])),
					strings.TrimSpace(anyToStr(pm["res_module"]))); mod != "" {
					item.Type = mod
				}
				ordered = append(ordered, id)
			}
		}
		p.fillGroupParents(ctx, c, out.Groups)
		// 分组接口只列几种模块的商品，其余的没有分组
		for _, id := range listOrder {
			if !placed[id] {
				items[id].GroupID = ""
			}
		}
	} else {
		out.Warnings = append(out.Warnings, "上游没有按分组列商品的接口（GET /api/v1/group/product，较老的 V10 版本没有），分组按目录里带的信息归，拿不到的归到「未分组」")
		for _, gid := range fallbackOrder {
			out.Groups = append(out.Groups, fallbackGroup[gid])
		}
	}
	for _, id := range listOrder {
		if !placed[id] {
			ordered = append(ordered, id)
		}
	}

	p.probeModules(ctx, c, items, ordered)
	for _, id := range ordered {
		it := items[id]
		classifyV10Item(it)
		out.Items = append(out.Items, *it)
	}
	return out, nil
}

// fillGroupParents 给二级分组补上一级分组名。两个接口都是用户端的公开接口，拿不到就算了。
func (p *zjmfPlugin) fillGroupParents(ctx context.Context, c *mfapi.Client, groups []plugin.UpstreamCatalogGroup) {
	if len(groups) == 0 {
		return
	}
	sec, err := c.CallNoAuth(ctx, http.MethodGet, "console/v1/product/group/second", nil)
	if err != nil || !sec.OK() {
		return
	}
	parentOf := map[string]string{}
	for _, it := range sec.List("data", "list") {
		if m, ok := it.(map[string]any); ok {
			if pid := strings.TrimSpace(anyToStr(m["parent_id"])); pid != "" && pid != "0" {
				parentOf[strings.TrimSpace(anyToStr(m["id"]))] = pid
			}
		}
	}
	if len(parentOf) == 0 {
		return
	}
	first, err := c.CallNoAuth(ctx, http.MethodGet, "console/v1/product/group/first", nil)
	if err != nil || !first.OK() {
		return
	}
	nameOf := map[string]string{}
	for _, it := range first.List("data", "list") {
		if m, ok := it.(map[string]any); ok {
			nameOf[strings.TrimSpace(anyToStr(m["id"]))] = strings.TrimSpace(anyToStr(m["name"]))
		}
	}
	for i := range groups {
		if pid := parentOf[groups[i].ID]; pid != "" && nameOf[pid] != "" {
			groups[i].ParentID, groups[i].ParentName = pid, nameOf[pid]
		}
	}
}

// probeModules 没拿到承接模块的商品逐个读 GET api/v1/product/{id}/resource。探到的顺手进
// moduleFor 的缓存，后面读全貌、开通不用再探。
func (p *zjmfPlugin) probeModules(ctx context.Context, c *mfapi.Client, items map[string]*plugin.UpstreamCatalogItem, ids []string) {
	var todo []string
	for _, id := range ids {
		if items[id].Type == "" && items[id].Unsupported == "" {
			todo = append(todo, id)
		}
	}
	if len(todo) > zjmfModuleProbeMax {
		todo = todo[:zjmfModuleProbeMax]
	}
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, 4)
	)
	for _, id := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func(id string) {
			defer wg.Done()
			defer func() { <-sem }()
			r, err := c.CallNoAuth(ctx, http.MethodGet, "api/v1/product/"+id+"/resource", nil)
			if err != nil || !r.OK() {
				return
			}
			mod := strings.TrimSpace(r.Str("data", "module"))
			if mod == "" {
				return
			}
			mu.Lock()
			items[id].Type = mod
			mu.Unlock()
			p.mu.Lock()
			if p.modByProduct == nil {
				p.modByProduct = map[string]string{}
			}
			p.modByProduct[id] = mod
			p.mu.Unlock()
		}(id)
	}
	wg.Wait()
}

// classifyV10Item 按承接模块归业务线、判能不能跟随上游导入。
// 读全貌（GetUpstreamProduct）只支持魔方云 / 物理机：通用产品的档位价上游没有接口可读。
func classifyV10Item(it *plugin.UpstreamCatalogItem) {
	switch it.Type {
	case "mf_cloud":
		it.Kind, it.TypeName = plugin.CatalogKindVM, "魔方云"
		it.Params["upstream_module"] = "mf_cloud"
	case "mf_dcim":
		it.Kind, it.TypeName = plugin.CatalogKindDedicated, "物理机（DCIM）"
		it.Params["upstream_module"] = "mf_dcim"
	case "idcsmart_common":
		it.Kind, it.TypeName = plugin.CatalogKindGeneric, "通用产品"
		if it.Unsupported == "" {
			it.Unsupported = "上游是「通用产品」（idcsmart_common），它的档位价上游没有接口可读，不能跟随上游导入；可以手工建自定价商品，再点「同步上游规格」"
		}
	case "":
		it.TypeName = "未识别"
	default:
		it.Kind, it.TypeName = plugin.CatalogKindGeneric, it.Type
		if it.Unsupported == "" {
			it.Unsupported = fmt.Sprintf("上游承接模块是 %s，「跟随上游」只支持魔方云（mf_cloud）和物理机（mf_dcim）商品", it.Type)
		}
	}
}

// UpstreamProductRef 实现 plugin.UpstreamCatalogLister。
func (*zjmfPlugin) UpstreamProductRef(params map[string]any) string {
	return strings.TrimSpace(anyToStr(params["upstream_product_id"]))
}

var _ plugin.UpstreamCatalogLister = (*zjmfPlugin)(nil)
