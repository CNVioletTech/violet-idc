package product_service

// 从上游批量导入商品（需求表 #3）。
//
// 流程：选接入点 → 拉上游目录（按上游分组列全部商品，标出已导入的 / 不支持的）→ 勾选 →
// 设置（分组对应本地分类、商品类型对应资源类型、加价规则、导入后状态、已导入的怎么办）→
// 预览（后台任务：逐个读上游全貌、算价）→ 导入（后台任务：按预览结果逐个建「跟随上游」商品）。
//
// 这个文件：接入点 → 渠道插件、上游目录、判重（哪些上游商品已经有本地商品）、分类与资源类型的建议。
// 预览 / 导入任务在 upstream_batch_job.go。
//
// 不加列：来源记在 products.extra.upstream_import；任务在进程内存里，不加表。

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
)

const (
	batchUngroupedID = "0"              // 上游没给分组的商品归到这个分组
	batchCatalogTTL  = 10 * time.Minute // 目录缓存
	batchExtraKey    = "upstream_import"
)

// ---- 接入点 → 渠道 ----

// batchSource 一个接入点（或插件的全局配置）上能批量导入的渠道。
type batchSource struct {
	Plugin      string
	PluginTitle string
	EndpointID  int64  // 0 = 插件全局配置（老站没建接入点）
	Title       string // 接入点名称
	Site        string // 上游站点（判重用，见 siteKey）
	src         plugin.ProductCatalogSource
	lister      plugin.UpstreamCatalogLister
}

// BatchSourceView 出参里的接入点。
type BatchSourceView struct {
	EndpointID  int64  `json:"endpoint_id"`
	Plugin      string `json:"plugin"`
	PluginTitle string `json:"plugin_title"`
	Title       string `json:"title"`
}

func (b *batchSource) view() BatchSourceView {
	return BatchSourceView{EndpointID: b.EndpointID, Plugin: b.Plugin, PluginTitle: b.PluginTitle, Title: b.Title}
}

// siteKey 上游站点：同一个渠道插件、base_url 归一化后相同就是同一个上游（不看接入点 id——同一个上游
// 可能先后建过几个接入点，老商品也可能没填接入点）。base_url 是三个转售插件共同的配置键；
// 没填时退回按接入点 id 区分。
func siteKey(pluginName, baseURL string, endpointID int64) string {
	b := strings.ToLower(strings.TrimSpace(baseURL))
	b = strings.TrimPrefix(strings.TrimPrefix(b, "https://"), "http://")
	b = strings.TrimRight(b, "/")
	if b == "" {
		return pluginName + "#ep" + strconv.FormatInt(endpointID, 10)
	}
	return pluginName + "|" + b
}

// pluginBaseURL 插件全局配置里的 base_url（PluginManager 没起来时为空）。
func pluginBaseURL(name string) string {
	if globals.PluginManager == nil {
		return ""
	}
	return globals.PluginManager.Config(name)["base_url"]
}

func batchCapable(p any) (plugin.ProductCatalogSource, plugin.UpstreamCatalogLister, bool) {
	src, ok1 := p.(plugin.ProductCatalogSource)
	lister, ok2 := p.(plugin.UpstreamCatalogLister)
	return src, lister, ok1 && ok2
}

// resolveBatchSource 按接入点（endpointID > 0）或插件全局配置（endpointID = 0，要给插件名）找渠道。测试里替换。
var resolveBatchSource = func(ctx context.Context, endpointID int64, pluginName string) (*batchSource, error) {
	bs := &batchSource{EndpointID: endpointID, Plugin: strings.TrimSpace(pluginName)}
	baseURL := ""
	if endpointID > 0 {
		var enabled bool
		err := globals.DB.Pool.QueryRow(ctx, `SELECT plugin_name, title, COALESCE(config->>'base_url',''), enabled
			FROM provisioner_endpoints WHERE id = $1`, endpointID).Scan(&bs.Plugin, &bs.Title, &baseURL, &enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("接入点 #%d 不存在", endpointID)
		}
		if err != nil {
			return nil, err
		}
		if !enabled {
			return nil, fmt.Errorf("接入点「%s」已停用", bs.Title)
		}
	} else {
		if bs.Plugin == "" {
			return nil, fmt.Errorf("请选择接入点")
		}
		bs.Title = "全局配置"
		baseURL = pluginBaseURL(bs.Plugin)
	}
	pp, err := globals.ProvisionerForEndpoint(ctx, bs.Plugin, endpointID)
	if err != nil {
		return nil, err
	}
	src, lister, ok := batchCapable(pp)
	if !ok {
		return nil, fmt.Errorf("渠道 %s 不支持从上游批量导入", bs.Plugin)
	}
	bs.src, bs.lister = src, lister
	bs.PluginTitle = bs.Plugin
	if p, ok := plugin.Get(bs.Plugin); ok {
		bs.PluginTitle = p.Manifest().Title
	}
	bs.Site = siteKey(bs.Plugin, baseURL, endpointID)
	return bs, nil
}

// BatchEndpoint 能批量导入的一个接入点。
type BatchEndpoint struct {
	BatchSourceView
	BaseURL string `json:"base_url"`
	Enabled bool   `json:"enabled"`          // 插件启用且接入点启用
	Reason  string `json:"reason,omitempty"` // 不能用的原因
}

// ListBatchEndpoints 能批量导入的接入点：渠道插件同时能读上游全貌、能列上游目录的（zjmf、mofang_finance）。
// 插件配了全局配置的老站多给一项「全局配置」（endpoint_id = 0）。
func ListBatchEndpoints(ctx context.Context) ([]BatchEndpoint, error) {
	out := []BatchEndpoint{}
	titles := map[string]string{}
	var names []string
	for _, p := range plugin.ByType(plugin.TypeProvisioner) {
		if _, _, ok := batchCapable(p); ok {
			titles[p.Manifest().Name] = p.Manifest().Title
			names = append(names, p.Manifest().Name)
		}
	}
	if len(names) == 0 {
		return out, nil
	}
	sort.Strings(names)
	pluginOn := func(name string) bool { return globals.PluginManager != nil && globals.PluginManager.IsEnabled(name) }
	for _, name := range names {
		if base := strings.TrimSpace(pluginBaseURL(name)); base != "" {
			e := BatchEndpoint{BatchSourceView: BatchSourceView{Plugin: name, PluginTitle: titles[name], Title: "全局配置"},
				BaseURL: base, Enabled: pluginOn(name)}
			if !e.Enabled {
				e.Reason = "插件未启用"
			}
			out = append(out, e)
		}
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, plugin_name, title, COALESCE(config->>'base_url',''), enabled
		FROM provisioner_endpoints WHERE plugin_name = ANY($1) ORDER BY plugin_name, id`, names)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e BatchEndpoint
		var epOn bool
		if err := rows.Scan(&e.EndpointID, &e.Plugin, &e.Title, &e.BaseURL, &epOn); err != nil {
			return nil, err
		}
		e.PluginTitle = titles[e.Plugin]
		e.Enabled = epOn && pluginOn(e.Plugin)
		switch {
		case !pluginOn(e.Plugin):
			e.Reason = "插件未启用"
		case !epOn:
			e.Reason = "接入点已停用"
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- 已导入的本地商品（判重）----

// BatchLinkedProduct 一个上游商品已经对应的本地商品。
type BatchLinkedProduct struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     int16  `json:"status"`
	Mode       string `json:"mode"` // follow 跟随上游 / custom 自定价
	CategoryID int64  `json:"category_id"`
	EndpointID int64  `json:"endpoint_id"` // 商品用的接入点（0 = 全局配置）
}

// paramEndpointID 开通参数里的 endpoint_id（字符串、数字都认；没有 = 0）。
func paramEndpointID(params map[string]any) int64 {
	v, ok := params["endpoint_id"]
	if !ok || v == nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64)
	return n
}

// loadLinkedProducts 同一个渠道插件、同一个上游站点下的未删除商品，按上游商品 id 分组。
// 判重不看接入点 id、看站点（siteKey）：同一个上游换过接入点、或者老商品没填接入点都认得出来。
func loadLinkedProducts(ctx context.Context, bs *batchSource) (map[string][]BatchLinkedProduct, error) {
	pool := globals.DB.Pool
	sites := map[int64]string{0: siteKey(bs.Plugin, pluginBaseURL(bs.Plugin), 0)}
	erows, err := pool.Query(ctx, `SELECT id, COALESCE(config->>'base_url','') FROM provisioner_endpoints WHERE plugin_name = $1`, bs.Plugin)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var id int64
		var base string
		if err := erows.Scan(&id, &base); err != nil {
			erows.Close()
			return nil, err
		}
		sites[id] = siteKey(bs.Plugin, base, id)
	}
	erows.Close()

	rows, err := pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.status, 0), p.category_id,
		       COALESCE(p.provision_params::text, '{}'), COALESCE(p.extra::text, '{}')
		  FROM products p JOIN cloud_resource_types rt ON rt.id = p.resource_type_id
		 WHERE p.deleted_at IS NULL AND rt.provisioner_type = $1
		 ORDER BY p.id`, bs.Plugin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]BatchLinkedProduct{}
	for rows.Next() {
		var lp BatchLinkedProduct
		var paramsJSON, extraJSON string
		if err := rows.Scan(&lp.ID, &lp.Name, &lp.Status, &lp.CategoryID, &paramsJSON, &extraJSON); err != nil {
			return nil, err
		}
		params := map[string]any{}
		_ = sonic.UnmarshalString(paramsJSON, &params)
		lp.EndpointID = paramEndpointID(params)
		site, known := sites[lp.EndpointID]
		if !known {
			site = siteKey(bs.Plugin, "", lp.EndpointID) // 接入点被删了：只和同一个接入点 id 比
		}
		if site != bs.Site {
			continue
		}
		ref := strings.TrimSpace(bs.lister.UpstreamProductRef(params))
		if ref == "" {
			continue
		}
		extra := map[string]any{}
		_ = sonic.UnmarshalString(extraJSON, &extra)
		lp.Mode = "custom"
		if st, ok := loadFollowState(&entity.Product{Extra: extra}); ok && st.Mode == "follow" {
			lp.Mode = "follow"
		}
		out[ref] = append(out[ref], lp)
	}
	return out, rows.Err()
}

// ---- 分类与资源类型的建议 ----

// localCategory 本地分类（未删除）。
type localCategory struct {
	ID, ParentID int64
	Name, Code   string
}

func loadLocalCategories(ctx context.Context) ([]localCategory, error) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, COALESCE(parent_id, 0), name, code FROM product_categories
		WHERE deleted_at IS NULL ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []localCategory
	for rows.Next() {
		var c localCategory
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Name, &c.Code); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// BatchCategoryPlan 一个上游分组进哪个本地分类。
//
//	existing：并到已有分类 CategoryID；
//	create  ：新建分类 Name，挂在已有一级分类 ParentID 下；ParentID = 0 且 ParentName 非空时上级也新建
//	          （导入时有同名一级分类就并进去），都为空就建成一级分类。
type BatchCategoryPlan struct {
	Action     string `json:"action"`
	CategoryID int64  `json:"category_id,omitempty"`
	Name       string `json:"name"`
	ParentID   int64  `json:"parent_id,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	Reason     string `json:"reason,omitempty"` // 建议的理由（给人看）
	code       string // create：新分类的编码
	parentCode string // create 且上级新建：上级的编码
}

// batchCodePrefix 批量导入新建分类的编码前缀：up + 上游站点的短哈希。同一个上游分组每次都是同一个编码，
// 下次批量导入认得出「上次为这个分组建的分类」（管理员改过名也认得出）。
func batchCodePrefix(site string) string {
	h := sha1.Sum([]byte(site))
	return "up" + hex.EncodeToString(h[:4])
}

func batchGroupName(g plugin.UpstreamCatalogGroup, sourceTitle string) string {
	if n := strings.TrimSpace(g.Name); n != "" {
		return clipRunes(n, batchNameMax)
	}
	if g.ID == batchUngroupedID {
		if t := strings.TrimSpace(sourceTitle); t != "" && t != "全局配置" {
			return t
		}
		return "上游商品"
	}
	return "分组 #" + g.ID
}

// proposeCategory 建议一个上游分组进哪个本地分类（纯函数）：
//  1. 上次批量导入为这个分组建的分类还在（按编码认）→ 用它；
//  2. 有同名分类 → 并进去。上游有一级分组时，只并进上级也对得上的同名分类（上游「物理机 / 香港」
//     不该并进本地「云服务器 / 香港」）；
//  3. 新建同名分类；上游有一级分组名时，上级按同样规则（上次建的 / 同名一级分类 → 用它，没有 → 新建）。
func proposeCategory(g plugin.UpstreamCatalogGroup, name string, cats []localCategory, prefix string) BatchCategoryPlan {
	code := prefix + "-g" + g.ID
	for _, c := range cats {
		if c.Code == code {
			return BatchCategoryPlan{Action: "existing", CategoryID: c.ID, Name: c.Name, Reason: "上次批量导入为这个上游分组建的分类"}
		}
	}
	pn := strings.TrimSpace(g.ParentName)
	pcode := prefix + "-f" + g.ParentID
	// 上游一级分组在本地对应的一级分类：上次建的（按编码）优先，其次同名
	var parent *localCategory
	if pn != "" {
		for i := range cats {
			if cats[i].ParentID == 0 && cats[i].Code == pcode {
				parent = &cats[i]
				break
			}
		}
		if parent == nil {
			for i := range cats {
				if cats[i].ParentID == 0 && cats[i].Name == pn {
					parent = &cats[i]
					break
				}
			}
		}
	}
	for _, c := range cats {
		if c.Name != name {
			continue
		}
		if pn == "" || (parent != nil && c.ParentID == parent.ID) {
			return BatchCategoryPlan{Action: "existing", CategoryID: c.ID, Name: c.Name, Reason: "已有同名分类"}
		}
	}
	plan := BatchCategoryPlan{Action: "create", Name: name, Reason: "新建同名分类", code: code}
	switch {
	case parent != nil:
		plan.ParentID = parent.ID
	case pn != "":
		plan.ParentName, plan.parentCode = pn, pcode
	}
	return plan
}

// BatchResourceType 可选的资源类型（同一个渠道插件的），带它归在哪条业务线。
type BatchResourceType struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Code     string `json:"code"`
	Status   int16  `json:"status"`    // 1 启用 2 停用
	LineKey  string `json:"line_key"`  // 归到的业务线
	LineName string `json:"line_name"` // 业务线名称
	LineKind string `json:"line_kind"` // 业务线的页面样式（vm / dedicated / generic …）
}

// BatchKindPlan 一种上游商品类型进哪个资源类型（也就进了哪条业务线）。
//
//	existing：用已有资源类型 ResourceTypeID；create：新建资源类型 Name 并归到 Kind 那条内置业务线。
type BatchKindPlan struct {
	Kind           string `json:"kind"`
	KindName       string `json:"kind_name"`
	Action         string `json:"action"`
	ResourceTypeID int64  `json:"resource_type_id,omitempty"`
	Name           string `json:"name"`
	LineName       string `json:"line_name,omitempty"` // 商品最终进的业务线
	Mismatch       bool   `json:"mismatch"`            // 用的资源类型归在别的业务线（「对不上的给默认」）
	Hint           string `json:"hint,omitempty"`
}

// batchLineInfo 业务线：内置线 key → 名称（管理员改过名的用改后的），渠道 → 线。
type batchLineInfo struct {
	builtinName map[string]string
	rts         []BatchResourceType // 只含 Plugin 的资源类型，启用的在前，再按排序、id
}

func loadBatchLines(ctx context.Context, pluginName string) (*batchLineInfo, error) {
	info := &batchLineInfo{builtinName: map[string]string{}}
	for _, b := range productline_service.BuiltinLines {
		info.builtinName[b.Key] = b.Name
	}
	lineOf := map[int64]productline_service.AdminLine{}
	for _, l := range productline_service.AdminList(ctx) {
		if l.Type == productline_service.TypeBuiltin && strings.TrimSpace(l.Name) != "" {
			info.builtinName[l.Key] = l.Name
		}
		for _, ch := range l.Channels {
			lineOf[ch.ResourceTypeId] = l
		}
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, name, code, COALESCE(status, 1) FROM cloud_resource_types
		WHERE deleted_at IS NULL AND provisioner_type = $1 ORDER BY (COALESCE(status,1) <> 1), COALESCE(sort_order,0), id`, pluginName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rt BatchResourceType
		if err := rows.Scan(&rt.ID, &rt.Name, &rt.Code, &rt.Status); err != nil {
			return nil, err
		}
		if l, ok := lineOf[rt.ID]; ok {
			rt.LineKey, rt.LineName, rt.LineKind = l.Key, l.Name, l.Kind
		}
		info.rts = append(info.rts, rt)
	}
	return info, rows.Err()
}

func (li *batchLineInfo) kindName(kind string) string {
	if n := li.builtinName[kind]; n != "" {
		return n
	}
	return li.builtinName[productline_service.KindGeneric]
}

func (li *batchLineInfo) rtByID(id int64) *BatchResourceType {
	for i := range li.rts {
		if li.rts[i].ID == id {
			return &li.rts[i]
		}
	}
	return nil
}

// normKind 上游商品类型归到的业务线种类；认不出的按「其他」。
func normKind(k string) string {
	switch k {
	case plugin.CatalogKindVM, plugin.CatalogKindDedicated, plugin.CatalogKindSSL, plugin.CatalogKindGeneric:
		return k
	}
	return plugin.CatalogKindGeneric
}

// proposeKind 建议一种商品类型进哪个资源类型（纯函数）：
//  1. 这个渠道有归到这种业务线（按线的页面样式比，自建线也算）的启用资源类型 → 用它；
//  2. 没有，但有别的启用资源类型 → 给默认：用第一个，标「对不上」；
//  3. 一个都没有 → 新建「插件名·业务线名」并归到这条业务线。
func proposeKind(kind string, li *batchLineInfo, pluginTitle string) BatchKindPlan {
	kp := BatchKindPlan{Kind: kind, KindName: li.kindName(kind)}
	var firstOn *BatchResourceType
	for i := range li.rts {
		rt := &li.rts[i]
		if rt.Status != 1 {
			continue
		}
		if firstOn == nil {
			firstOn = rt
		}
		if rt.LineKind == kind {
			kp.Action, kp.ResourceTypeID, kp.Name, kp.LineName = "existing", rt.ID, rt.Name, rt.LineName
			return kp
		}
	}
	if firstOn != nil {
		kp.Action, kp.ResourceTypeID, kp.Name, kp.LineName, kp.Mismatch = "existing", firstOn.ID, firstOn.Name, firstOn.LineName, true
		kp.Hint = fmt.Sprintf("这个渠道没有归到「%s」的资源类型，先放进「%s」（在「%s」业务线）；要单独进「%s」，改成新建资源类型",
			kp.KindName, firstOn.Name, firstOn.LineName, kp.KindName)
		return kp
	}
	kp.Action, kp.Name, kp.LineName = "create", pluginTitle+"·"+kp.KindName, kp.KindName
	return kp
}

// ---- 目录 ----

type batchCatalogEntry struct {
	cat *plugin.UpstreamCatalog
	at  time.Time
}

var batchCatalogCache sync.Map // 插件|接入点 → batchCatalogEntry

// fetchBatchCatalog 上游目录，10 分钟内命中缓存；fresh 强制重拉。没分组的商品归到「未分组」。
func fetchBatchCatalog(ctx context.Context, bs *batchSource, fresh bool) (*plugin.UpstreamCatalog, time.Time, error) {
	key := bs.Plugin + "|" + strconv.FormatInt(bs.EndpointID, 10)
	if !fresh {
		if v, ok := batchCatalogCache.Load(key); ok {
			if e := v.(batchCatalogEntry); time.Since(e.at) < batchCatalogTTL {
				return e.cat, e.at, nil
			}
		}
	}
	cat, err := bs.lister.ListUpstreamCatalog(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	ungrouped := false
	for i := range cat.Items {
		if strings.TrimSpace(cat.Items[i].GroupID) == "" {
			cat.Items[i].GroupID = batchUngroupedID
			ungrouped = true
		}
	}
	if ungrouped {
		cat.Groups = append(cat.Groups, plugin.UpstreamCatalogGroup{ID: batchUngroupedID, Name: ""})
	}
	now := time.Now()
	batchCatalogCache.Store(key, batchCatalogEntry{cat: cat, at: now})
	return cat, now, nil
}

// BatchCatalogItem 目录里的一个上游商品。
type BatchCatalogItem struct {
	plugin.UpstreamCatalogItem
	KindName string               `json:"kind_name"`
	Imported []BatchLinkedProduct `json:"imported"` // 已经对应的本地商品（空 = 没导入过）
}

// BatchCatalogGroup 目录里的一个上游分组。
type BatchCatalogGroup struct {
	plugin.UpstreamCatalogGroup
	Count       int               `json:"count"`       // 组内商品数
	Imported    int               `json:"imported"`    // 其中已导入的
	Unsupported int               `json:"unsupported"` // 其中不支持的
	Category    BatchCategoryPlan `json:"category"`    // 建议进的本地分类
}

// BatchCatalog GET upstream-batch/catalog 的出参。
type BatchCatalog struct {
	Source        BatchSourceView     `json:"source"`
	Currency      string              `json:"currency"`
	FetchedAt     string              `json:"fetched_at"`
	Groups        []BatchCatalogGroup `json:"groups"`
	Items         []BatchCatalogItem  `json:"items"`
	Kinds         []BatchKindPlan     `json:"kinds"`          // 目录里出现的每种类型建议进的资源类型
	ResourceTypes []BatchResourceType `json:"resource_types"` // 可选的资源类型（同一个渠道插件）
	Warnings      []string            `json:"warnings"`
}

// GetBatchCatalog 上游目录 + 已导入标记 + 分类 / 资源类型的建议。
func GetBatchCatalog(ctx context.Context, endpointID int64, pluginName string, fresh bool) (*BatchCatalog, error) {
	bs, err := resolveBatchSource(ctx, endpointID, pluginName)
	if err != nil {
		return nil, err
	}
	cat, at, err := fetchBatchCatalog(ctx, bs, fresh)
	if err != nil {
		return nil, err
	}
	linked, err := loadLinkedProducts(ctx, bs)
	if err != nil {
		return nil, err
	}
	cats, err := loadLocalCategories(ctx)
	if err != nil {
		return nil, err
	}
	li, err := loadBatchLines(ctx, bs.Plugin)
	if err != nil {
		return nil, err
	}
	out := &BatchCatalog{Source: bs.view(), Currency: cat.Currency, FetchedAt: at.Format(time.RFC3339),
		Groups: []BatchCatalogGroup{}, Items: []BatchCatalogItem{}, Kinds: []BatchKindPlan{},
		ResourceTypes: append([]BatchResourceType{}, li.rts...), Warnings: append([]string{}, cat.Warnings...)}
	stats := map[string]*BatchCatalogGroup{}
	prefix := batchCodePrefix(bs.Site)
	for _, g := range cat.Groups {
		cg := BatchCatalogGroup{UpstreamCatalogGroup: g}
		cg.Name = batchGroupName(g, bs.Title)
		cg.Category = proposeCategory(g, cg.Name, cats, prefix)
		out.Groups = append(out.Groups, cg)
	}
	for i := range out.Groups {
		stats[out.Groups[i].ID] = &out.Groups[i]
	}
	kinds := map[string]bool{}
	for _, it := range cat.Items {
		ci := BatchCatalogItem{UpstreamCatalogItem: it, Imported: linked[it.ID]}
		if ci.Imported == nil {
			ci.Imported = []BatchLinkedProduct{}
		}
		k := normKind(it.Kind)
		ci.KindName = li.kindName(k)
		if g := stats[it.GroupID]; g != nil {
			g.Count++
			if len(ci.Imported) > 0 {
				g.Imported++
			}
			if it.Unsupported != "" {
				g.Unsupported++
			}
		}
		if it.Unsupported == "" && !kinds[k] {
			kinds[k] = true
			out.Kinds = append(out.Kinds, proposeKind(k, li, bs.PluginTitle))
		}
		out.Items = append(out.Items, ci)
	}
	return out, nil
}
