// Package sitecms 官网内容管理接口：公开只读（官网调用）+ 管理端 CRUD。
// 手写路由，见 internal/app/common_routes.go 注册。
//
// 设计要点：
//   - 公开接口一律**只返回已启用内容**（status=1），且不暴露草稿/内部字段，
//     避免后台还没编辑完的内容提前泄漏到官网。
//   - 官网首页需要的所有内容由 GET /api/v1/site/bootstrap 一次性返回，
//     省掉首屏十来个并发请求（首屏速度直接影响跳出率）。
package sitecms

import (
	"Printf/backend_template/internal/buildinfo"
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

/* ==================== 公开只读 ==================== */

type bannerView struct {
	Id       int64  `json:"id"`
	Label    string `json:"label"`
	Title    string `json:"title"`
	Describe string `json:"describe"`
	BtnText  string `json:"btnText"`
	BtnLink  string `json:"btnLink"`
	Theme    string `json:"theme"`
	ImageUrl string `json:"imageUrl,omitempty"`
}

type solutionView struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Desc     string   `json:"desc"`
	Points   []string `json:"points"`
	Image    string   `json:"image"`
	ImageUrl string   `json:"imageUrl,omitempty"`
}

type articleView struct {
	Id       int64  `json:"id"`
	Category string `json:"category"`
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Date     string `json:"date"`
	Views    int    `json:"views"`
	Link     string `json:"link"`
}

func fetchBanners(ctx context.Context) []bannerView {
	out := []bannerView{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, label, title, "describe", btn_text, btn_link, theme, COALESCE(image_url,'')
		FROM site_banners WHERE status = 1 ORDER BY sort ASC, id ASC`)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query banners failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var b bannerView
		if rows.Scan(&b.Id, &b.Label, &b.Title, &b.Describe, &b.BtnText, &b.BtnLink, &b.Theme, &b.ImageUrl) == nil {
			out = append(out, b)
		}
	}
	return out
}

func fetchSolutions(ctx context.Context) []solutionView {
	out := []solutionView{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT solution_key, name, title, description, COALESCE(points::text,'[]'), COALESCE(image_url,'')
		FROM site_solutions WHERE status = 1 ORDER BY sort ASC, id ASC`)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query solutions failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s solutionView
		var pts string
		if rows.Scan(&s.Key, &s.Name, &s.Title, &s.Desc, &pts, &s.ImageUrl) != nil {
			continue
		}
		s.Points = []string{}
		_ = sonic.UnmarshalString(pts, &s.Points)
		// image 字段沿用前端既有的插画 key 约定（solutionArt 按此取 SVG）
		s.Image = s.Key
		out = append(out, s)
	}
	return out
}

func fetchArticles(ctx context.Context, limit int) []articleView {
	out := []articleView{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, category, title, summary, COALESCE(to_char(published_at,'YYYY-MM-DD'),''), views
		FROM site_articles WHERE status = 1
		ORDER BY pinned DESC, published_at DESC NULLS LAST, id DESC LIMIT $1`, limit)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query articles failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a articleView
		if rows.Scan(&a.Id, &a.Category, &a.Title, &a.Summary, &a.Date, &a.Views) == nil {
			a.Link = "/news/" + strconv.FormatInt(a.Id, 10) + ".html"
			out = append(out, a)
		}
	}
	return out
}

func fetchConfigs(ctx context.Context) map[string]string {
	out := map[string]string{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT config_key, config_value FROM site_configs`)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query configs failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

// fetchSite bootstrap 里的 site：站点信息（site_configs）全部键值，再加几个不在站点信息里、客户端要看的开关。
//
//   - features.referral：推广返佣开没开（config 表 referral.enabled，后台「返佣配置」里改；主人 Q78 默认关）。
//     客户中心的「推广返佣」入口按它显示 / 不显示，和发票、代理商中心这些站点开关同一个读法。
func fetchSite(ctx context.Context) map[string]string {
	out := fetchConfigs(ctx)
	out["features.referral"] = strconv.FormatBool(referral_service.Enabled(ctx))
	return out
}

// fetchBlocks 返回 block_key -> {title,subtitle,payload} 的映射
func fetchBlocks(ctx context.Context, scope string) map[string]any {
	out := map[string]any{}
	sql := `SELECT block_key, COALESCE(title,''), COALESCE(subtitle,''), COALESCE(payload::text,'{}')
	        FROM site_blocks WHERE status = 1`
	args := []any{}
	if scope != "" {
		sql += ` AND scope = $1`
		args = append(args, scope)
	}
	sql += ` ORDER BY sort ASC, id ASC`
	rows, err := globals.DB.Pool.Query(ctx, sql, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: query blocks failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, title, sub, payload string
		if rows.Scan(&k, &title, &sub, &payload) != nil {
			continue
		}
		var p any
		if err := sonic.UnmarshalString(payload, &p); err != nil {
			p = map[string]any{}
		}
		out[k] = map[string]any{"title": title, "subtitle": sub, "payload": p}
	}
	return out
}

// PublicBootstrap GET /api/v1/site/bootstrap
// 官网首屏一次性拉取全部内容：站点配置 + 轮播 + 解决方案 + 新闻 + 各内容块。
// 合并成一个请求是有意为之——首屏原先要发十来个请求，串行 DNS/TCP/TLS 开销直接
// 拖慢首屏，而这些数据都来自同一个库、总量很小。
/* ---------- bootstrap 响应缓存 ---------- */

// 官网首屏每次访问都要打 7 组查询（site_configs 全表 + banners + solutions +
// articles + blocks + template + products），而这些内容的变化频率是「运营偶尔改
// 一次」。不缓存的直接后果不只是数据库压力：官网的品牌名、title、description 都
// 要等这一串查询回来才由 site-bind.js 换成真实值，用户会盯着模板占位文案好几秒。
//
// 失效由管理端写操作的后置中间件统一触发（internal/app/common_routes.go 里的
// invalidateSiteBootstrap），TTL 只是兜底 —— 商品白名单之类不经 /admin/site 的
// 改动靠它自愈。
const bootstrapTTL = 60 * time.Second

type bootstrapEntry struct {
	data json.RawMessage
	at   time.Time
}

var (
	bootstrapCache atomic.Pointer[bootstrapEntry]
	bootstrapMu    sync.Mutex
	// bootstrapGen 每次失效加一。重建前记下、写缓存前核对：重建跑到一半时后台
	// 保存了配置（查询读到的是旧值、失效又发生在查询之后），这份结果不能进缓存，
	// 否则旧值会再挂 60 秒。
	bootstrapGen atomic.Uint64
)

// InvalidateBootstrap 让 bootstrap 缓存立即失效。
// 挂在管理端路由组的后置中间件里统一调用，这样以后加管理端接口不用记得补一行。
func InvalidateBootstrap() {
	bootstrapGen.Add(1)
	bootstrapCache.Store(nil)
	homeProductsCache.Store(nil)
	invalidateStorefront()
}

func (e *bootstrapEntry) fresh() bool { return e != nil && time.Since(e.at) < bootstrapTTL }

// appVersion 当前程序版本：与在线更新页/角标接口口径一致。
func appVersion() string {
	if globals.Cfg != nil && globals.Cfg.Project.Version != "" {
		return globals.Cfg.Project.Version
	}
	return buildinfo.Version
}

// PublicVersion GET /api/v1/site/version 公开、极轻量的版本号接口。
//
// 前端每隔几分钟问一次：程序在线升级后，仍开着的旧页面按旧文件名懒加载分块
// 会 404，路由切换就静默失败（进度条走到头页面不动）。前端发现版本变了
// 就在下次切页时整页刷新。放在公开路径上是因为租户端也需要。
//
// 也带版本信息（接口约定 1.4）：已有的 version 字段原样保留，其余都是追加的。
func PublicVersion(ctx context.Context, c *app.RequestContext) {
	c.Response.Header.Set("Cache-Control", "no-store")
	utils.Ok(ctx, c, code.Success, EditionInfo(ctx, c))
}

// EditionInfo 版本信息。2.6.3.0 起只有一个版本：
//
//	edition        固定 oss
//	edition_label  空串（界面不再显示版名）
//	version_label  就是版本号
//	package        smart-<版本>
//	paid_plugins   官方包 true，从开源源码自己编的 false
//	features       老键全部 true（运行期关掉的模块如实报 false），classic_console 固定 false。
//	               留着是给升级后没刷新的老页面看的，新页面不要再据此藏功能（收费插件除外）
//
// 原来的 console 一块（经典版 / 新版切换）随经典版一起去掉了。
func EditionInfo(_ context.Context, _ *app.RequestContext) map[string]any {
	v := appVersion()
	features := edition.Features()
	// 运行期关掉的模块算没有（APP_MODULE_*_ENABLED=false）
	if cfg := globals.Cfg; cfg != nil {
		features[edition.FeatureDomain] = cfg.Module.Domain.Enabled
		features[edition.FeatureMail] = cfg.Module.Mail.Enabled
		features[edition.FeatureAccessKey] = cfg.Module.AccessKey.Enabled
		features[edition.FeatureInstanceTransfer] = cfg.Module.InstanceTransfer.Enabled
		features[edition.FeatureMigration] = cfg.Module.Interop.Enabled
	}
	return map[string]any{
		"version":       v,
		"edition":       edition.Name(),
		"edition_label": edition.Label(),
		"version_label": edition.VersionLabel(v),
		"package":       edition.PackageName(v),
		"paid_plugins":  edition.PaidPlugins(),
		"features":      features,
	}
}

// publicSiteCacheControl 官网首屏数据（bootstrap、访客页头页脚）的 HTTP 缓存头。
//
// 浏览器每次都回源（max-age=0 + must-revalidate），不在浏览器里留可直接用的副本：
// 后台改完品牌主色、站名点保存，提示的是「官网刷新即生效」。原来给浏览器的是
// max-age=15 + stale-while-revalidate=60，保存后 75 秒内刷新，fetch 拿到的都是浏览器
// 缓存里的旧值（冒烟 B-10：品牌主色保存成功、表单也回显了，刷新后 bootstrap 仍回空、
// 后台还是默认蓝）。回源很便宜：进程内有 60 秒缓存，管理端写操作即失效。
// CDN 仍按 s-maxage 缓 30 秒挡匿名流量；前置了 CDN 的站点改完最多 30 秒生效。
const publicSiteCacheControl = "public, max-age=0, must-revalidate, s-maxage=30"

func writeBootstrap(ctx context.Context, c *app.RequestContext, data json.RawMessage) {
	c.Response.Header.Set("Cache-Control", publicSiteCacheControl)
	utils.Ok(ctx, c, code.Success, data)
}

func buildBootstrap(ctx context.Context) map[string]any {
	products := fetchHomeProducts(ctx)
	// 顺手刷新匿名商品接口用的白名单缓存：两边看到的是同一份
	storeHomeProducts(products)
	return map[string]any{
		"version":   appVersion(),
		"site":      fetchSite(ctx),
		"banners":   fetchBanners(ctx),
		"solutions": fetchSolutions(ctx),
		"articles":  fetchArticles(ctx, 8),
		// 固定 "home"：bootstrap 服务的是官网首屏。传空 scope 会把 user/admin/cart
		// 各页面域的内容块一起捞回来，而 fetchBlocks 的返回是 block_key -> 内容
		// 的扁平 map —— 不同域下的同名键会互相覆盖，首页拿到的可能是控制台那份文案。
		"blocks":   fetchBlocks(ctx, "home"),
		"template": activeTemplateOf(ctx, "home"),
		// 官网展示的真实商品（白名单，或没配分类时自动取的一级分类），见 products.go
		"products": products,
	}
}

func PublicBootstrap(ctx context.Context, c *app.RequestContext) {
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}

	cached := bootstrapCache.Load()
	if cached.fresh() {
		writeBootstrap(ctx, c, cached.data)
		return
	}

	// 只让一个请求去重建，其余的：手上有旧值就先发旧值（过期一分钟的首页文案
	// 远好过跟着排队等 7 组查询），没有才老实等锁。
	if !bootstrapMu.TryLock() {
		if cached != nil {
			writeBootstrap(ctx, c, cached.data)
			return
		}
		bootstrapMu.Lock()
	}
	defer bootstrapMu.Unlock()

	// 双检：等锁期间可能已经有人建好了
	if e := bootstrapCache.Load(); e.fresh() {
		writeBootstrap(ctx, c, e.data)
		return
	}

	gen := bootstrapGen.Load()
	payload := buildBootstrap(ctx)
	data, err := sonic.Marshal(payload)
	if err != nil {
		// 序列化失败不该让官网整个打不开，退回不缓存的老路
		hlog.CtxErrorf(ctx, "sitecms: marshal bootstrap failed: %v", err)
		utils.Ok(ctx, c, code.Success, payload)
		return
	}
	if bootstrapGen.Load() == gen {
		bootstrapCache.Store(&bootstrapEntry{data: data, at: time.Now()})
	}
	writeBootstrap(ctx, c, data)
}

// PublicArticles GET /api/v1/site/articles?category=&page=&limit=
func PublicArticles(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	category := c.Query("category")

	where := "WHERE status = 1"
	args := []any{}
	if category != "" {
		args = append(args, category)
		where += " AND category = $1"
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM site_articles "+where, args...).Scan(&total); err != nil {
		// 别把库故障伪装成"没有文章"：访客看到一个空的资讯页，
		// 我们这边一条错误日志都没有，故障就这么被藏起来了。
		hlog.CtxErrorf(ctx, "sitecms: count public articles failed: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	args = append(args, limit, (page-1)*limit)
	rows, err := globals.DB.Pool.Query(ctx,
		"SELECT id, category, title, summary, COALESCE(to_char(published_at,'YYYY-MM-DD'),''), views FROM site_articles "+
			where+" ORDER BY pinned DESC, published_at DESC NULLS LAST, id DESC"+
			" LIMIT $"+strconv.Itoa(len(args)-1)+" OFFSET $"+strconv.Itoa(len(args)), args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: list public articles failed: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []articleView{}
	for rows.Next() {
		var a articleView
		if rows.Scan(&a.Id, &a.Category, &a.Title, &a.Summary, &a.Date, &a.Views) == nil {
			a.Link = "/news/" + strconv.FormatInt(a.Id, 10) + ".html"
			list = append(list, a)
		}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// PublicArticleDetail GET /api/v1/site/articles/:id
// 浏览量自增用独立 UPDATE，不进事务：计数不准可接受，但不能因为它拖慢/失败详情页。
func PublicArticleDetail(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var (
		a       articleView
		content string
	)
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, category, title, summary, content, COALESCE(to_char(published_at,'YYYY-MM-DD'),''), views
		FROM site_articles WHERE id = $1 AND status = 1`, id).
		Scan(&a.Id, &a.Category, &a.Title, &a.Summary, &content, &a.Date, &a.Views); err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	// 注意：这里没有 updated_at，views 自增不应改变"内容更新时间"
	// （kb_articles 曾因此把"更新时间"退化成"最后被谁看过"，见 CLAUDE.md）
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE site_articles SET views = views + 1 WHERE id = $1`, id); err != nil {
		hlog.CtxWarnf(ctx, "sitecms: incr views failed id=%d: %v", id, err)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"id": a.Id, "category": a.Category, "title": a.Title,
		"summary": a.Summary, "content": content, "date": a.Date, "views": a.Views,
	})
}
