package provisioner

// 批量导入的上游目录（ListUpstreamCatalog）：用进程内的假上游（不起 TCP 监听，直接把
// http.Handler 挂成 RoundTripper），按 V10 / 老财务真实接口的形状回包。

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

// handlerTransport（把 http.Handler 当 RoundTripper 用、请求不出进程）在同包的 mofang_relogin_test.go 里声明，这里直接用。

// catalogUpstream 记下被打过的路径，按路径回预设的 JSON。
type catalogUpstream struct {
	mu    sync.Mutex
	calls []string
	resp  map[string]string // 路径 → 响应体；没有的回 404
	auth  string            // 非空：除登录外的带鉴权接口要这个 Bearer
}

func (u *catalogUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	u.calls = append(u.calls, r.Method+" "+r.URL.Path+"|"+r.Header.Get("Authorization"))
	body, ok := u.resp[r.URL.Path]
	u.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

func (u *catalogUpstream) called(path string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := 0
	for _, c := range u.calls {
		if strings.HasPrefix(c, "GET "+path+"|") || strings.HasPrefix(c, "POST "+path+"|") {
			n++
		}
	}
	return n
}

func newCatalogV10(up *catalogUpstream) *zjmfPlugin {
	p := &zjmfPlugin{cfgOverride: map[string]string{"base_url": "http://v10.test", "username": "agent", "api_token": "tok"}}
	p.client = &mfapi.Client{Kind: mfapi.KindV10, BaseURL: "http://v10.test", Username: "agent", Password: "tok", Transport: handlerTransport{up}}
	return p
}

func newCatalogFinance(up *catalogUpstream) *mofangFinancePlugin {
	p := &mofangFinancePlugin{cfgOverride: map[string]string{"base_url": "http://fin.test", "username": "agent", "api_password": "pw"}}
	p.client = &mfapi.Client{Kind: mfapi.KindFinance, BaseURL: "http://fin.test", Username: "agent", Password: "pw", Transport: handlerTransport{up}}
	return p
}

func itemByID(cat *plugin.UpstreamCatalog, id string) *plugin.UpstreamCatalogItem {
	for i := range cat.Items {
		if cat.Items[i].ID == id {
			return &cat.Items[i]
		}
	}
	return nil
}

// V10：目录接口是全集，分组接口给二级分组 + 模块，一级分组名从用户端分组接口补；
// 分组接口里没有的商品逐个探模块；通用产品标「不支持」。
func TestZJMFListUpstreamCatalog(t *testing.T) {
	up := &catalogUpstream{resp: map[string]string{
		"/api/v1/product": `{"status":200,"data":{"currency_code":"CNY","list":[
			{"id":12,"name":"香港 CN2 - A","pay_type":"recurring_prepayment","price":"30.00","cycle":"月付"},
			{"id":11,"name":"十堰电信物理机","pay_type":"recurring_prepayment","price":"399.00","cycle":"月付"},
			{"id":10,"name":"通用 VPN","pay_type":"recurring_prepayment","price":"5.00","cycle":"月付"},
			{"id":9,"name":"别的模块商品","pay_type":"recurring_prepayment","price":"1.00","cycle":"月付"},
			{"id":8,"name":"免费试用","pay_type":"free","price":"0.00","cycle":""}]}}`,
		"/api/v1/group/product": `{"status":200,"data":{"currency":"CNY","products":[
			{"id":5,"name":"香港 CN2","products":[{"id":12,"name":"香港 CN2 - A","module":"mf_cloud"},{"id":12,"name":"香港 CN2 - A","module":"mf_cloud"},{"id":13,"name":"香港 CN2 - B（新上）","module":"","sgs_module":"mf_cloud"}]},
			{"id":6,"name":"十堰电信","products":[{"id":11,"name":"十堰电信物理机","module":"mf_dcim"}]},
			{"id":7,"name":"其他","products":[{"id":10,"name":"通用 VPN","module":"idcsmart_common"}]}]}}`,
		"/console/v1/product/group/second": `{"status":200,"data":{"list":[{"id":5,"name":"香港 CN2","parent_id":1},{"id":6,"name":"十堰电信","parent_id":2},{"id":7,"name":"其他","parent_id":0}]}}`,
		"/console/v1/product/group/first":  `{"status":200,"data":{"list":[{"id":1,"name":"云服务器"},{"id":2,"name":"独立服务器"}]}}`,
		"/api/v1/product/9/resource":       `{"status":200,"data":{"module":"chinac_network","version":"1.0.0"}}`,
	}}
	p := newCatalogV10(up)
	cat, err := p.ListUpstreamCatalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cat.Currency != "CNY" || len(cat.Warnings) != 0 {
		t.Errorf("币种 / 提示：%q %v", cat.Currency, cat.Warnings)
	}
	if len(cat.Groups) != 3 || cat.Groups[0].Name != "香港 CN2" || cat.Groups[0].ParentName != "云服务器" || cat.Groups[1].ParentName != "独立服务器" || cat.Groups[2].ParentName != "" {
		t.Errorf("分组：%+v", cat.Groups)
	}
	// 顺序：分组接口的顺序，再接没分组的；重复行只算一次；只在分组接口里的新商品也列出来
	var ids []string
	for _, it := range cat.Items {
		ids = append(ids, it.ID)
	}
	if strings.Join(ids, ",") != "12,13,11,10,9,8" {
		t.Errorf("商品顺序：%v", ids)
	}
	a := itemByID(cat, "12")
	if a.GroupID != "5" || a.Kind != plugin.CatalogKindVM || a.Unsupported != "" || a.Params["upstream_product_id"] != "12" || a.Params["upstream_module"] != "mf_cloud" || a.Price != "30.00" {
		t.Errorf("魔方云商品：%+v", a)
	}
	if b := itemByID(cat, "13"); b == nil || b.GroupID != "5" || b.Type != "mf_cloud" || b.Name != "香港 CN2 - B（新上）" {
		t.Errorf("只在分组接口里的商品：%+v", b)
	}
	if d := itemByID(cat, "11"); d.Kind != plugin.CatalogKindDedicated || d.Params["upstream_module"] != "mf_dcim" || d.GroupID != "6" {
		t.Errorf("物理机：%+v", d)
	}
	if c := itemByID(cat, "10"); c.Kind != plugin.CatalogKindGeneric || !strings.Contains(c.Unsupported, "通用产品") || c.Params["upstream_module"] != "" {
		t.Errorf("通用产品应标不支持：%+v", c)
	}
	if o := itemByID(cat, "9"); o.GroupID != "" || o.Type != "chinac_network" || o.Unsupported == "" {
		t.Errorf("没分组、探出来是别的模块：%+v", o)
	}
	if f := itemByID(cat, "8"); !strings.Contains(f.Unsupported, "免费") {
		t.Errorf("免费商品应标不支持：%+v", f)
	}
	// 只探了没拿到模块、又没被判不支持的那一个；探到的进了 moduleFor 的缓存
	if up.called("/api/v1/product/9/resource") != 1 || up.called("/api/v1/product/8/resource") != 0 || up.called("/api/v1/product/12/resource") != 0 {
		t.Errorf("模块探测次数不对：%v", up.calls)
	}
	if p.modByProduct["9"] != "chinac_network" {
		t.Errorf("探到的模块没进缓存：%v", p.modByProduct)
	}
	if ref := p.UpstreamProductRef(map[string]any{"upstream_product_id": " 12 ", "endpoint_id": "3"}); ref != "12" {
		t.Errorf("UpstreamProductRef = %q", ref)
	}
}

// 老版本 V10 没有分组接口：按目录项自带的分组归（本站 /zjmf 供货侧就带），其余未分组，给提示。
func TestZJMFListUpstreamCatalog_NoGroupAPI(t *testing.T) {
	up := &catalogUpstream{resp: map[string]string{
		"/api/v1/product": `{"status":200,"data":{"currency_code":"USD","list":[
			{"id":3,"name":"A","module":"mf_cloud","gid":4,"product_group_name":"美国"},
			{"id":2,"name":"B"}]}}`,
		"/api/v1/product/2/resource": `{"status":200,"data":{"module":"mf_dcim","version":"1"}}`,
	}}
	cat, err := newCatalogV10(up).ListUpstreamCatalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cat.Currency != "USD" || len(cat.Warnings) != 1 || !strings.Contains(cat.Warnings[0], "group/product") {
		t.Errorf("币种 / 提示：%q %v", cat.Currency, cat.Warnings)
	}
	if len(cat.Groups) != 1 || cat.Groups[0].ID != "4" || cat.Groups[0].Name != "美国" {
		t.Errorf("兜底分组：%+v", cat.Groups)
	}
	if a := itemByID(cat, "3"); a.GroupID != "4" || a.Kind != plugin.CatalogKindVM {
		t.Errorf("A：%+v", a)
	}
	if b := itemByID(cat, "2"); b.GroupID != "" || b.Kind != plugin.CatalogKindDedicated {
		t.Errorf("B：%+v", b)
	}
	if up.called("/api/v1/product/3/resource") != 0 {
		t.Errorf("目录里带了模块的不该再探")
	}
}

// 目录接口本身失败：报错，不回半截目录。
func TestZJMFListUpstreamCatalog_ListFails(t *testing.T) {
	up := &catalogUpstream{resp: map[string]string{"/api/v1/product": `{"status":400,"msg":"维护中"}`}}
	if _, err := newCatalogV10(up).ListUpstreamCatalog(t.Context()); err == nil || !strings.Contains(err.Error(), "维护中") {
		t.Fatalf("应报上游原话：%v", err)
	}
}

// 老财务：api/product/list 是全集，cart/all（要登录）给分组名；cart/all 没覆盖的按 gid 归组。
func TestFinanceListUpstreamCatalog(t *testing.T) {
	up := &catalogUpstream{resp: map[string]string{
		"/zjmf_api_login": `{"status":200,"jwt":"J1"}`,
		"/api/product/list": `{"status":200,"data":{"currency":"CNY","list":[
			{"id":67,"type":"dcimcloud","gid":2,"name":"十堰电信 - A","pay_type":"recurring","product_price":"20.00","billingcycle":"monthly","billingcycle_zh":"月付"},
			{"id":68,"type":"dcim","gid":3,"name":"转售机","product_price":"300.00","billingcycle_zh":"月付"},
			{"id":69,"type":"hostingaccount","gid":9,"name":"虚拟主机","pay_type":"recurring"},
			{"id":70,"type":"other","gid":2,"name":"免费体验","pay_type":"free"}]}}`,
		"/cart/all": `{"status":200,"data":{"currency":"CNY","products":[
			{"id":2,"name":"云服务器","products":[{"id":67,"type":"dcimcloud","name":"十堰电信 - A"},{"id":70,"type":"other","name":"免费体验"}]},
			{"id":3,"name":"物理机","products":[{"id":68,"type":"dcim","name":"转售机"}]},
			{"id":4,"name":"空分组","products":[]}]}}`,
	}}
	p := newCatalogFinance(up)
	cat, err := p.ListUpstreamCatalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cat.Currency != "CNY" || len(cat.Warnings) != 0 {
		t.Errorf("币种 / 提示：%q %v", cat.Currency, cat.Warnings)
	}
	if len(cat.Groups) != 3 || cat.Groups[0].Name != "云服务器" || cat.Groups[1].Name != "物理机" || cat.Groups[2].ID != "9" || cat.Groups[2].Name != "分组 #9" {
		t.Errorf("分组：%+v", cat.Groups)
	}
	a := itemByID(cat, "67")
	if a.GroupID != "2" || a.Kind != plugin.CatalogKindVM || a.TypeName != "魔方云" || a.Params["upstream_pid"] != "67" || a.Price != "20.00" || a.Cycle != "月付" {
		t.Errorf("魔方云商品：%+v", a)
	}
	if d := itemByID(cat, "68"); d.Kind != plugin.CatalogKindDedicated || d.GroupID != "3" {
		t.Errorf("物理机：%+v", d)
	}
	if h := itemByID(cat, "69"); h.Kind != plugin.CatalogKindGeneric || h.GroupID != "9" || h.TypeName != "虚拟主机" {
		t.Errorf("虚拟主机：%+v", h)
	}
	if f := itemByID(cat, "70"); !strings.Contains(f.Unsupported, "免费") {
		t.Errorf("免费商品应标不支持：%+v", f)
	}
	// cart/all 要带登录态
	found := false
	for _, c := range up.calls {
		if strings.HasPrefix(c, "GET /cart/all|Bearer J1") {
			found = true
		}
	}
	if !found {
		t.Errorf("cart/all 没带登录态：%v", up.calls)
	}
	if ref := p.UpstreamProductRef(map[string]any{"upstream_pid": "67"}); ref != "67" {
		t.Errorf("UpstreamProductRef = %q", ref)
	}
	if ref := p.UpstreamProductRef(map[string]any{"upstream_product_id": "68"}); ref != "68" {
		t.Errorf("老写法 upstream_product_id 也要认：%q", ref)
	}
}

// 老财务 cart/all 失败：按 gid 归组、名字写编号，给提示。
func TestFinanceListUpstreamCatalog_NoCartAll(t *testing.T) {
	up := &catalogUpstream{resp: map[string]string{
		"/zjmf_api_login":   `{"status":200,"jwt":"J1"}`,
		"/api/product/list": `{"status":200,"data":{"list":[{"id":1,"type":"dcimcloud","gid":5,"name":"A"},{"id":2,"type":"","gid":0,"name":"B"}]}}`,
		"/cart/all":         `{"status":400,"msg":"无权限"}`,
	}}
	cat, err := newCatalogFinance(up).ListUpstreamCatalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Warnings) != 1 || !strings.Contains(cat.Warnings[0], "无权限") {
		t.Errorf("提示：%v", cat.Warnings)
	}
	if len(cat.Groups) != 1 || cat.Groups[0].Name != "分组 #5" {
		t.Errorf("分组：%+v", cat.Groups)
	}
	if b := itemByID(cat, "2"); b.GroupID != "" || b.Kind != "" || b.TypeName != "未识别" {
		t.Errorf("没分组、没类型：%+v", b)
	}
}

func TestFinanceKind(t *testing.T) {
	cases := map[string]string{"dcimcloud": "vm", "cloud": "vm", "VPS": "vm", "dcim": "dedicated", "server": "dedicated",
		"ssl": "ssl", "hostingaccount": "generic", "other": "generic", "": ""}
	for in, want := range cases {
		if got, _ := financeKind(in); got != want {
			t.Errorf("financeKind(%q) = %q, want %q", in, got, want)
		}
	}
}
