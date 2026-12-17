// Package market 插件市场客户端：从授权服务器拉插件列表。
//
// 只读、只调**公开**接口（/v1/market/*），不带管理令牌 ——
// 这里拿的是商品目录，不是客户数据，没有理由把管理令牌牵扯进来。
//
// 2.6.3.0 起（接口约定 7.2）：本站授权有效时，请求头带上本站授权码（X-License-Id）、查询串带上本站域名，
// 目录接口就多给本站授权归属账号的售后服务档位（顶层 service）和每个插件「我的折扣 / 折后价」（my_*）。
// 授权码不对、没授权时授权服务器按公开目录回，页面照常打开。授权码只走请求头，不进查询串。
package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/pkg/httpx"
)

// Plugin 商城里的一个插件（公开字段）。
type Plugin struct {
	ID           string `json:"id"`
	Product      string `json:"product"`
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	Kind         string `json:"kind"`
	Summary      string `json:"summary"`
	Description  string `json:"description"`
	Icon         string `json:"icon"`
	Homepage     string `json:"homepage"`
	SinceVersion string `json:"since_version"`
	// Delivery 交付方式：builtin 随主程序 / external 开发者自己部署的 HTTP 服务 / wasm 一键安装的 .wasm
	Delivery string `json:"delivery"`
	// InstallHint 安装说明（external 的服务地址/镜像等）
	InstallHint string `json:"install_hint"`
	// LatestVersion 市场上最新已发布的插件版本（kind=plugin 发布记录）
	LatestVersion string `json:"latest_version"`
	PriceCents    int64  `json:"price_cents"`
	// MonthlyCents 月价（分）；0 = 不按月卖
	MonthlyCents int64 `json:"monthly_cents"`
	// 三档服务客户的折扣（折后价占原价的万分比，10000 = 不打折；接口约定 7.2）。公开字段，没激活也有；
	// 老授权服务器不给时为 0，不往前端发（前端当没有）。
	DiscountStandardBP   int `json:"discount_standard_bp,omitempty"`
	DiscountEnterpriseBP int `json:"discount_enterprise_bp,omitempty"`
	DiscountCustomBP     int `json:"discount_custom_bp,omitempty"`
	// 带了有效授权码才有：按本站授权归属账号的档位算出来的折扣和折后价（授权服务器算，和下单同一个算价函数）。
	// 没拿到时不出现。
	MyDiscountBP   *int   `json:"my_discount_bp,omitempty"`
	MyPriceCents   *int64 `json:"my_price_cents,omitempty"`
	MyMonthlyCents *int64 `json:"my_monthly_cents,omitempty"`
	// Paid 付费插件：启用它要求授权证书的 features 里有这个 slug。
	// 由市场（授权服务器）说了算——免费/付费是运营决定，改一下目录即可，
	// 不该为此重新发一版主程序。二进制里的 Manifest.RequiresLicense 只做兜底。
	Paid     bool  `json:"paid"`
	Installs int64 `json:"installs"`
}

// Doc 插件文档。
type Doc struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Sort    int    `json:"sort"`
}

// Client 市场客户端。
type Client struct {
	baseURL string
	product string
	http    *http.Client

	// 目录变化很慢（上架一个插件是人工动作），而这个页面会被反复打开。
	// 缓存一下，顺带让授权服务器短暂不可达时页面仍然能显示内容。
	mu       sync.RWMutex
	cache    []Plugin
	cachedAt time.Time
	cacheErr string
	// cacheKey 缓存是按哪份授权拉的（Auth.key）；换了授权码 / 域名、授权失效后缓存作废重拉
	cacheKey string
	// cacheService 那次目录响应里的 service（原样，交给调用方解析）；没带授权码时为空
	cacheService json.RawMessage
}

// Auth 拉目录时带上的本站授权（接口约定 7.2）。只在本站授权有效时给；零值 = 按公开目录拉。
type Auth struct {
	LicenseID string // 本站授权码，走请求头 X-License-Id
	Domain    string // 本站域名，走查询串 domain（授权服务器核对授权绑定的域名）
}

func (a Auth) ok() bool { return a.LicenseID != "" }

func (a Auth) key() string {
	if !a.ok() {
		return ""
	}
	return a.LicenseID + "|" + a.Domain
}

// LicenseHeader 授权码的请求头（和查更新同一个）。
const LicenseHeader = "X-License-Id"

const cacheTTL = 5 * time.Minute

func New(baseURL, product string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		product: product,
		// 这是管理员点开页面时的同步请求，超时必须短 ——
		// 授权服务器挂了不该让后台页面转圈半分钟。
		// 不跟随重定向：请求带着授权码/产品标识，
		// 而 baseURL 是部署方可配的——跟随 302 会把它们送到未经校验的地址。
		// 与授权/更新回连同一套处理：域名后面十几个 CDN 节点，挑中半死的那个
		// 就干等到超时 —— 内测客户看到的"连接插件市场失败 … deadline exceeded"就是它。
		// 单次 8 秒、失败换连接再试，见 httpx.DoRetry。
		http: &http.Client{
			Timeout:       8 * time.Second,
			CheckRedirect: httpx.NoRedirect,
			Transport:     httpx.NoKeepAliveTransport(),
		},
	}
}

func (c *Client) Enabled() bool { return c != nil && c.baseURL != "" }

// get 发一个 GET 并解析。响应体限长：对端返回一个巨大 body 时
// 不该把内存吃掉，而市场目录本来就不该有那么大。
func (c *Client) get(ctx context.Context, path string, auth Auth, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	if auth.ok() {
		req.Header.Set(LicenseHeader, auth.LicenseID)
	}
	resp, err := httpx.DoRetry(c.http, req, 2)
	if err != nil {
		return fmt.Errorf("连接插件市场失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("插件市场返回异常: HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}

// Catalog 一次目录：插件列表 + 本站授权归属账号的售后服务信息（原样，没带授权码 / 服务端没给时为空）。
type Catalog struct {
	List    []Plugin
	Service json.RawMessage
}

// List 拉插件目录（auth 见 Auth）。带缓存；拉取失败时返回上次的结果 + 错误说明。
//
// 缓存按授权分：换了授权码 / 域名、授权失效（auth 变成零值）后不再用旧缓存。拉取失败退回旧缓存时，
// 旧缓存要是按别的授权拉的，只用它的插件列表，不用它的 service 和 my_*（那是别的授权的档位）。
func (c *Client) List(ctx context.Context, force bool, auth Auth) (Catalog, string) {
	if !c.Enabled() {
		return Catalog{}, "未配置插件市场地址"
	}
	key := auth.key()
	c.mu.RLock()
	if !force && c.cacheKey == key && time.Since(c.cachedAt) < cacheTTL && c.cache != nil {
		cat, e := Catalog{List: c.cache, Service: c.cacheService}, c.cacheErr
		c.mu.RUnlock()
		return cat, e
	}
	stale := Catalog{List: c.cache, Service: c.cacheService}
	if c.cacheKey != key {
		stale = Catalog{List: withoutMine(c.cache)}
	}
	c.mu.RUnlock()

	var body struct {
		OK      bool            `json:"ok"`
		Message string          `json:"message"`
		List    []Plugin        `json:"list"`
		Service json.RawMessage `json:"service"`
	}
	q := url.Values{}
	q.Set("product", c.product)
	if auth.ok() && auth.Domain != "" {
		q.Set("domain", auth.Domain)
	}
	if err := c.get(ctx, "/v1/market/plugins?"+q.Encode(), auth, &body); err != nil {
		// 拉不到就用上一次的。目录是弱一致的东西，显示 5 分钟前的
		// 比显示空白有用得多。
		return stale, err.Error()
	}
	if !body.OK {
		return stale, body.Message
	}
	svc := body.Service
	if !auth.ok() {
		svc = nil // 没带授权码，服务端也不该给；给了也不认
	}
	c.mu.Lock()
	c.cache, c.cachedAt, c.cacheErr, c.cacheKey, c.cacheService = body.List, time.Now(), "", key, svc
	c.mu.Unlock()
	return Catalog{List: body.List, Service: svc}, ""
}

// withoutMine 去掉「我的折扣 / 折后价」的副本（按别的授权算的，不能拿来给这次用）。
func withoutMine(list []Plugin) []Plugin {
	if list == nil {
		return nil
	}
	out := make([]Plugin, len(list))
	for i, p := range list {
		p.MyDiscountBP, p.MyPriceCents, p.MyMonthlyCents = nil, nil, nil
		out[i] = p
	}
	return out
}

// Detail 插件详情 + 文档目录；带了有效授权（auth）时另有本站的 service（原样）和这个插件的 my_*。
func (c *Client) Detail(ctx context.Context, slug string, auth Auth) (*Plugin, []Doc, json.RawMessage, error) {
	if !c.Enabled() {
		return nil, nil, nil, fmt.Errorf("未配置插件市场地址")
	}
	var body struct {
		OK      bool            `json:"ok"`
		Message string          `json:"message"`
		Data    Plugin          `json:"data"`
		Docs    []Doc           `json:"docs"`
		Service json.RawMessage `json:"service"`
	}
	// slug 来自前端，必须转义：不转义的话 "../../v1/admin/..." 这类值
	// 会把请求打到别的接口上去。
	path := "/v1/market/plugins/" + url.PathEscape(c.product) + "/" + url.PathEscape(slug)
	if auth.ok() && auth.Domain != "" {
		path += "?" + url.Values{"domain": {auth.Domain}}.Encode()
	}
	if err := c.get(ctx, path, auth, &body); err != nil {
		return nil, nil, nil, err
	}
	if !body.OK {
		return nil, nil, nil, fmt.Errorf("%s", body.Message)
	}
	svc := body.Service
	if !auth.ok() {
		svc = nil
	}
	return &body.Data, body.Docs, svc, nil
}

// DocContent 读某一页文档正文。
func (c *Client) DocContent(ctx context.Context, slug, docSlug string) (*Doc, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("未配置插件市场地址")
	}
	var body struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
		Doc     Doc    `json:"doc"`
	}
	path := "/v1/market/plugins/" + url.PathEscape(c.product) + "/" +
		url.PathEscape(slug) + "/docs/" + url.PathEscape(docSlug)
	if err := c.get(ctx, path, Auth{}, &body); err != nil {
		return nil, err
	}
	if !body.OK {
		return nil, fmt.Errorf("%s", body.Message)
	}
	return &body.Doc, nil
}

// Paid 查某个插件在市场里是不是付费的。
//
// 只读缓存、不发请求：调用点在「启用插件」这条同步路径上，
// 为了一个开关去等一次网络请求，网络一慢就变成开不了插件。
// 没有缓存（刚启动、市场没配、拉取失败）时返回 known=false，
// 由调用方回退到二进制里的默认值。
func (c *Client) Paid(slug string) (paid, known bool) {
	if c == nil || !c.Enabled() {
		return false, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	for i := range c.cache {
		if c.cache[i].Slug == slug {
			return c.cache[i].Paid, true
		}
	}
	return false, false
}
