// Package market 插件市场客户端：从授权服务器拉插件列表。
//
// 只读、只调**公开**接口（/v1/market/*），不带任何凭据 ——
// 这里拿的是商品目录，不是客户数据，没有理由把管理令牌牵扯进来。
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
}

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
func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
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

// List 拉插件目录。带缓存；拉取失败时返回上次的结果 + 错误说明。
func (c *Client) List(ctx context.Context, force bool) ([]Plugin, string) {
	if !c.Enabled() {
		return nil, "未配置插件市场地址"
	}
	c.mu.RLock()
	if !force && time.Since(c.cachedAt) < cacheTTL && c.cache != nil {
		list, e := c.cache, c.cacheErr
		c.mu.RUnlock()
		return list, e
	}
	stale := c.cache
	c.mu.RUnlock()

	var body struct {
		OK      bool     `json:"ok"`
		Message string   `json:"message"`
		List    []Plugin `json:"list"`
	}
	q := url.Values{}
	q.Set("product", c.product)
	if err := c.get(ctx, "/v1/market/plugins?"+q.Encode(), &body); err != nil {
		// 拉不到就用上一次的。目录是弱一致的东西，显示 5 分钟前的
		// 比显示空白有用得多。
		return stale, err.Error()
	}
	if !body.OK {
		return stale, body.Message
	}
	c.mu.Lock()
	c.cache, c.cachedAt, c.cacheErr = body.List, time.Now(), ""
	c.mu.Unlock()
	return body.List, ""
}

// Detail 插件详情 + 文档目录。
func (c *Client) Detail(ctx context.Context, slug string) (*Plugin, []Doc, error) {
	if !c.Enabled() {
		return nil, nil, fmt.Errorf("未配置插件市场地址")
	}
	var body struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
		Data    Plugin `json:"data"`
		Docs    []Doc  `json:"docs"`
	}
	// slug 来自前端，必须转义：不转义的话 "../../v1/admin/..." 这类值
	// 会把请求打到别的接口上去。
	path := "/v1/market/plugins/" + url.PathEscape(c.product) + "/" + url.PathEscape(slug)
	if err := c.get(ctx, path, &body); err != nil {
		return nil, nil, err
	}
	if !body.OK {
		return nil, nil, fmt.Errorf("%s", body.Message)
	}
	return &body.Data, body.Docs, nil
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
	if err := c.get(ctx, path, &body); err != nil {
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
