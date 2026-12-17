package market

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// 假的授权服务器：记下每个请求，按有没有带授权码回不同的目录（照授权服务 /v1/market/plugins 的形状）。
type fakeMarket struct {
	mu   sync.Mutex
	reqs []*http.Request
	fail bool
}

const (
	publicCatalog = `{"ok":true,"list":[{"slug":"wechat","title":"微信支付","price_cents":19900,"monthly_cents":1990,` +
		`"discount_standard_bp":8000,"discount_enterprise_bp":7000,"discount_custom_bp":6000,"paid":true}]}`
	licensedCatalog = `{"ok":true,"service":{"tier":"standard","tier_name":"标准版","tier_names":{"zh-CN":"标准版","en-US":"Standard"},` +
		`"license_service":"active","can_buy_plugin":true,"official_discount_bp":8000},` +
		`"list":[{"slug":"wechat","title":"微信支付","price_cents":19900,"monthly_cents":1990,` +
		`"discount_standard_bp":8000,"discount_enterprise_bp":7000,"discount_custom_bp":6000,"paid":true,` +
		`"my_discount_bp":8000,"my_price_cents":15920,"my_monthly_cents":1592}]}`
)

func (f *fakeMarket) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r)
	fail := f.fail
	f.mu.Unlock()
	body := publicCatalog
	if r.Header.Get(LicenseHeader) != "" {
		body = licensedCatalog
	}
	if strings.Contains(r.URL.Path, "/v1/market/plugins/smart/wechat") {
		body = `{"ok":true,"data":` + body[strings.Index(body, `"list":[`)+8:len(body)-2] + `,"docs":[]` +
			map[bool]string{true: `,"service":{"tier":"standard","tier_name":"标准版"}`, false: ``}[r.Header.Get(LicenseHeader) != ""] + `}`
	}
	if fail {
		return &http.Response{StatusCode: 502, Body: io.NopCloser(strings.NewReader("bad gateway")), Header: http.Header{}, Request: r}, nil
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func (f *fakeMarket) last(t *testing.T) *http.Request {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) == 0 {
		t.Fatal("一个请求都没发")
	}
	return f.reqs[len(f.reqs)-1]
}

func (f *fakeMarket) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func newFake() (*Client, *fakeMarket) {
	f := &fakeMarket{}
	c := New("https://auth.example.com", "smart")
	c.http = &http.Client{Transport: f}
	return c, f
}

// 接口约定 7.2：本站授权有效时带授权码（请求头）和域名（查询串），拿到 service 和 my_*；没授权按公开目录拉。
func TestListWithAndWithoutLicense(t *testing.T) {
	c, f := newFake()
	ctx := context.Background()

	// 没授权：不带授权码、不带域名；只有原价和三档公开折扣
	cat, warn := c.List(ctx, false, Auth{})
	r := f.last(t)
	if warn != "" || r.Header.Get(LicenseHeader) != "" || r.URL.Query().Get("domain") != "" || r.URL.Query().Get("product") != "smart" {
		t.Fatalf("没授权应按公开目录拉: warn=%q header=%q query=%v", warn, r.Header.Get(LicenseHeader), r.URL.Query())
	}
	if len(cat.List) != 1 || cat.Service != nil {
		t.Fatalf("公开目录没有 service: %+v", cat)
	}
	p := cat.List[0]
	if p.MonthlyCents != 1990 || p.DiscountStandardBP != 8000 || p.DiscountEnterpriseBP != 7000 || p.DiscountCustomBP != 6000 ||
		p.MyPriceCents != nil || p.MyDiscountBP != nil {
		t.Fatalf("公开目录：月价、三档折扣透传，没有 my_*: %+v", p)
	}

	// 有效授权：授权码只在请求头、不进查询串；带本站域名；换了授权不用旧缓存
	auth := Auth{LicenseID: "abc123", Domain: "idc.example.com"}
	cat, _ = c.List(ctx, false, auth)
	r = f.last(t)
	if r.Header.Get(LicenseHeader) != "abc123" || r.URL.Query().Get("domain") != "idc.example.com" ||
		strings.Contains(r.URL.RawQuery, "abc123") {
		t.Fatalf("授权码走请求头、域名走查询串: header=%q query=%q", r.Header.Get(LicenseHeader), r.URL.RawQuery)
	}
	if !strings.Contains(string(cat.Service), `"tier":"standard"`) {
		t.Fatalf("应拿到 service: %s", cat.Service)
	}
	p = cat.List[0]
	if p.MyDiscountBP == nil || *p.MyDiscountBP != 8000 || p.MyPriceCents == nil || *p.MyPriceCents != 15920 ||
		p.MyMonthlyCents == nil || *p.MyMonthlyCents != 1592 {
		t.Fatalf("my_* 应透传: %+v", p)
	}

	// 同一份授权 5 分钟内走缓存，service 也一起缓存
	n := f.count()
	if cat, _ = c.List(ctx, false, auth); f.count() != n || cat.Service == nil || cat.List[0].MyPriceCents == nil {
		t.Fatal("同一授权应走缓存（含 service 和 my_*）")
	}
	// 授权失效（auth 变成零值）：不用按授权拉的旧缓存，重拉公开目录
	if cat, _ = c.List(ctx, false, Auth{}); f.count() != n+1 || cat.Service != nil || cat.List[0].MyPriceCents != nil {
		t.Fatalf("授权失效后应重拉公开目录、没有 service / my_*: %+v", cat)
	}

	// 拉取失败退回旧缓存时：旧缓存是按别的授权拉的，只用插件列表，不用它的 service / my_*
	c.cacheKey, c.cacheService = auth.key(), []byte(`{"tier":"standard"}`)
	c.cache[0].MyPriceCents = p.MyPriceCents
	f.fail = true
	cat, warn = c.List(ctx, true, Auth{LicenseID: "other", Domain: "x.example.com"})
	if warn == "" || len(cat.List) != 1 || cat.Service != nil || cat.List[0].MyPriceCents != nil {
		t.Fatalf("失败退回别的授权的缓存时不能带它的档位: warn=%q %+v", warn, cat)
	}
	// 同一份授权失败时照旧用它自己的缓存
	if cat, _ = c.List(ctx, true, auth); cat.Service == nil {
		t.Fatal("同一授权失败时用自己的缓存（含 service）")
	}
}

func TestDetailWithLicense(t *testing.T) {
	c, f := newFake()
	ctx := context.Background()
	p, _, svc, err := c.Detail(ctx, "wechat", Auth{LicenseID: "abc123", Domain: "idc.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	r := f.last(t)
	if r.Header.Get(LicenseHeader) != "abc123" || r.URL.Query().Get("domain") != "idc.example.com" {
		t.Fatalf("详情也带授权码和域名: %q %q", r.Header.Get(LicenseHeader), r.URL.RawQuery)
	}
	if svc == nil || p.MyPriceCents == nil || *p.MyPriceCents != 15920 || p.MonthlyCents != 1990 {
		t.Fatalf("详情透传 service 和 my_*: %s %+v", svc, p)
	}
	if _, _, svc, _ = c.Detail(ctx, "wechat", Auth{}); svc != nil || f.last(t).Header.Get(LicenseHeader) != "" {
		t.Fatal("没授权的详情不带授权码、没有 service")
	}
}
