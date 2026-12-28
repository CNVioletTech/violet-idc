package product_service

// 批量导入的预览 / 导入任务。
//
// 读上游全貌很慢（V10 一个商品要对上游逐档算价几十上百次），几十个商品放在一个请求里必超时，
// 所以两步都是后台任务：接口立刻回任务 id，前端轮询 GET jobs/:id。任务在进程内存里，跑完后保留 2 小时；
// 服务重启后任务没了，但建好的商品都在，再拉目录会显示「已导入」，重导默认跳过，不会重复。
//
//   - 预览：逐个读上游全貌（同时最多 2 个；命中单个导入那份 10 分钟缓存就不打上游）、套加价规则算价，
//     全貌留在任务里。同一个上游再提交预览会取消还在跑的上一次。
//   - 导入：只认预览 id，按预览的结果逐个写，用的是预览时读到的那份全貌——写进去的价就是预览里看到的价。
//     每个商品一个事务（复用单个导入的落库），一个失败不影响其它；分类、资源类型用到才建，
//     最后把这次新建、却一个商品都没进的删掉。同一个上游同一时间只跑一个导入任务；
//     同一个预览重复点导入回同一个导入任务。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	batchPreviewValid   = 30 * time.Minute // 预览跑完多久之内可以导入
	batchJobKeep        = 2 * time.Hour    // 任务留多久
	batchPreviewWorkers = 2                // 预览同时读几个上游商品
	batchMaxItems       = 500              // 一批最多勾多少个
	batchPreviewTimeout = 90 * time.Minute // V10 一个商品可能读一分多钟，两个并行，一批几十个要几十分钟
	batchImportTimeout  = 2 * time.Hour
	batchNameMax        = 128 // 商品、分类、资源类型名称的列宽（varchar(128)）
)

// clipRunes 截到 n 个字（上游给的名字超长时用）。
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ---- 入参 ----

// BatchImportReq 预览的入参（导入只收预览 id）。
type BatchImportReq struct {
	EndpointID int64          `json:"endpoint_id"` // 接入点；0 = 插件全局配置（要给 plugin）
	Plugin     string         `json:"plugin"`
	Items      []BatchItemReq `json:"items"`
	// Groups 上游分组 id → 进哪个本地分类；没给的按建议（见 proposeCategory）
	Groups map[string]BatchGroupReq `json:"groups"`
	// ResourceTypes 业务线种类（vm / dedicated / ssl / generic）→ 进哪个资源类型；没给的按建议（见 proposeKind）
	ResourceTypes map[string]BatchKindReq `json:"resource_types"`
	Markup        map[string]any          `json:"markup"` // 同单个导入：{type, value, rounding, basis}
	Status        int32                   `json:"status"` // 导入后状态：2 下架（默认）/ 1 上架 / 3 草稿
	// OnExisting 已经导入过的上游商品：skip 跳过（默认）/ update 更新价格和规格
	OnExisting string `json:"on_existing"`
	// UpdateMarkup update 时跟随上游的商品也换成这次的加价规则（默认用它自己的）
	UpdateMarkup bool `json:"update_markup"`
}

// BatchItemReq 勾选的一个上游商品。
type BatchItemReq struct {
	ID   string `json:"id"`
	Name string `json:"name"` // 可选：本地商品名（默认上游名）
	Kind string `json:"kind"` // 可选：改归的业务线种类
}

// BatchGroupReq 一个上游分组进哪个本地分类。
type BatchGroupReq struct {
	Action     string `json:"action"`      // create 新建 / existing 并到已有
	CategoryID int64  `json:"category_id"` // existing
	Name       string `json:"name"`        // create：留空 = 上游分组名
	ParentID   int64  `json:"parent_id"`   // create：挂在哪个已有一级分类下（0 = 不挂）
	ParentName string `json:"parent_name"` // create 且 parent_id = 0：上级一级分类的名字（有同名的并进去，没有新建）
}

// BatchKindReq 一种业务线种类进哪个资源类型。
type BatchKindReq struct {
	Action         string `json:"action"` // existing / create
	ResourceTypeID int64  `json:"resource_type_id"`
	Name           string `json:"name"` // create：留空 =「插件名·业务线名」
}

// ---- 出参 ----

// BatchCyclePrice 预览里一个周期的价（默认配置的整机价）。
type BatchCyclePrice struct {
	Cycle         int32  `json:"cycle"`
	CycleName     string `json:"cycle_name"`
	UpstreamPrice string `json:"upstream_price"` // 上游币
	Price         string `json:"price"`          // 本位币售价
	Margin        string `json:"margin"`
	DefaultConfig string `json:"default_config,omitempty"`
}

// BatchManualPrice 一个要手填价格的规格（来自 FollowSpec.NeedsManualPrice）。
type BatchManualPrice struct {
	SpecCode   string   `json:"spec_code"`
	SpecName   string   `json:"spec_name"`
	Reason     string   `json:"reason"`
	Cycles     []int32  `json:"cycles,omitempty"`      // 缺价的本地周期编码（1 月 2 季 3 半年 4 年）；空 = 所有周期
	CycleNames []string `json:"cycle_names,omitempty"` // 同上，给人看
}

// manualPricesOf 定价视图里要手填价格的规格。
func manualPricesOf(fp *FollowPlan) []BatchManualPrice {
	var out []BatchManualPrice
	for _, sp := range fp.Specs {
		if !sp.NeedsManualPrice {
			continue
		}
		m := BatchManualPrice{SpecCode: sp.Code, SpecName: sp.Name, Reason: sp.ManualPriceReason, Cycles: sp.ManualPriceCycles}
		for _, c := range sp.ManualPriceCycles {
			m.CycleNames = append(m.CycleNames, localCycleNames[c])
		}
		out = append(out, m)
	}
	return out
}

// heldOfflineNote 选了导入后上架、但有规格要手填价格的商品，结果里给运营的那句话（预览和导入结果同一句）。
func heldOfflineNote(mp []BatchManualPrice) string {
	names := make([]string, 0, len(mp))
	for _, m := range mp {
		n := strings.TrimSpace(m.SpecName)
		if n == "" {
			n = m.SpecCode
		}
		names = append(names, n)
	}
	return fmt.Sprintf("已选「导入后上架」，但「%s」需先在计价页填价格（不填会按 0 元或低一档卖），这个商品先建为「下架」，请填好价格后再上架",
		strings.Join(uniqueStrings(names), "、"))
}

// BatchUpdate 「更新价格和规格」时一个已导入的本地商品。
type BatchUpdate struct {
	ProductID  int64  `json:"product_id"`
	Name       string `json:"name"`
	Mode       string `json:"mode"` // follow / custom
	EndpointID int64  `json:"endpoint_id"`
	Changes    int    `json:"changes"` // 预览：价格会变几处；-1 = 预览时算不了
	Note       string `json:"note"`
	OK         bool   `json:"ok,omitempty"`    // 导入：这一个更新成功了
	Error      string `json:"error,omitempty"` // 预览 / 导入：出了什么问题
	// 导入：自定价商品这次按上游成本价补上的地方、先没放开的地方、放开了但低于成本的地方、写重了的价，
	// 和单个「从上游同步规格」的结果同一个意思；
	// Warnings 是同一件事给人看的话（加上别的提示）。
	Warnings   []string             `json:"warnings,omitempty"`
	CostPriced []SpecPriceNote      `json:"cost_priced,omitempty"`
	Held       []SpecHold           `json:"held,omitempty"`
	BelowCost  []SpecBelowCost      `json:"below_cost,omitempty"`
	Duplicates []SpecPriceDuplicate `json:"duplicates,omitempty"`
}

// BatchPlanItem 任务里的一个上游商品。
//
// 预览的 action：pending（还没轮到）/ create / update / skip / unsupported / failed；
// 导入的 action：pending / created / updated / skipped / failed（skipped 含预览时就没通过的，原因在 reason）。
type BatchPlanItem struct {
	UpstreamID  string               `json:"upstream_id"`
	Name        string               `json:"name"`
	GroupID     string               `json:"group_id"`
	GroupName   string               `json:"group_name"`
	Type        string               `json:"type"`
	TypeName    string               `json:"type_name"`
	Kind        string               `json:"kind"`
	KindName    string               `json:"kind_name"`
	Action      string               `json:"action"`
	Reason      string               `json:"reason,omitempty"`
	Existing    []BatchLinkedProduct `json:"existing,omitempty"`
	Currency    string               `json:"currency,omitempty"`
	ConvertRate string               `json:"convert_rate,omitempty"`
	Cycles      []BatchCyclePrice    `json:"cycles,omitempty"`
	Specs       int                  `json:"specs,omitempty"`
	PricedSpecs int                  `json:"priced_specs,omitempty"`
	Updates     []BatchUpdate        `json:"updates,omitempty"`
	// NeedsManualPrice 有规格要运营在计价页手填价格（导入后这些规格在部分或全部周期里没有计价项）；
	// 明细在 ManualPrices。和 Warnings 里「……需手填」那几句是同一件事，这里是给程序认的。
	NeedsManualPrice bool               `json:"needs_manual_price"`
	ManualPrices     []BatchManualPrice `json:"manual_prices,omitempty"`
	// HeldOffline 设置是「导入后上架」，但这个商品要手填价格：导入时按下架建（预览里是「会按下架建」，导入结果里是「已按下架建」），
	// 填好价格再上架（product-3）。原因在 Warnings 里有一句。
	HeldOffline bool     `json:"held_offline,omitempty"`
	Warnings    []string `json:"warnings"`
	// 导入结果
	ProductID      int64 `json:"product_id,omitempty"`
	CategoryID     int64 `json:"category_id,omitempty"`
	ResourceTypeID int64 `json:"resource_type_id,omitempty"`
	Rules          int   `json:"rules,omitempty"`
}

// BatchGroupView 一个上游分组的分类安排。
type BatchGroupView struct {
	GroupID   string            `json:"group_id"`
	GroupName string            `json:"group_name"`
	Items     int               `json:"items"` // 这一组要新建的商品数
	Category  BatchCategoryPlan `json:"category"`
}

// BatchSettings 这一批的设置。
type BatchSettings struct {
	Markup       map[string]any `json:"markup"`
	Status       int32          `json:"status"`
	OnExisting   string         `json:"on_existing"`
	UpdateMarkup bool           `json:"update_markup"`
}

// BatchCreated 导入时新建（或清理掉）的分类 / 资源类型。
type BatchCreated struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// BatchJob 任务进度与结果（GET jobs/:id）。
type BatchJob struct {
	ID         string           `json:"id"`
	Type       string           `json:"type"`   // preview / import
	Status     string           `json:"status"` // running / done / failed / canceled
	Error      string           `json:"error,omitempty"`
	Total      int              `json:"total"`
	Done       int              `json:"done"`
	CreatedAt  string           `json:"created_at"`
	FinishedAt string           `json:"finished_at,omitempty"`
	ValidUntil string           `json:"valid_until,omitempty"` // 预览：这之前可以导入
	PreviewID  string           `json:"preview_id,omitempty"`  // 导入：按哪次预览
	ImportID   string           `json:"import_id,omitempty"`   // 预览：已经按它起的导入任务
	Source     BatchSourceView  `json:"source"`
	Settings   BatchSettings    `json:"settings"`
	Categories []BatchGroupView `json:"categories"`
	Kinds      []BatchKindPlan  `json:"kinds"`
	Items      []BatchPlanItem  `json:"items"`
	// Summary 按 action 计数；预览另有 categories_to_create / resource_types_to_create
	Summary map[string]int `json:"summary"`
	// 导入：新建的分类 / 资源类型，以及没用上又删掉的
	CreatedCategories    []BatchCreated `json:"created_categories,omitempty"`
	CreatedResourceTypes []BatchCreated `json:"created_resource_types,omitempty"`
	RemovedEmpty         []BatchCreated `json:"removed_empty,omitempty"`
}

// ---- 计划：把入参核成一份确定的安排 ----

type batchSel struct {
	item      plugin.UpstreamCatalogItem
	name      string
	kind      string
	groupName string
}

type batchPlan struct {
	src          *batchSource
	markup       Markup
	status       int32
	onExisting   string
	updateMarkup bool
	sels         []batchSel
	linked       map[string][]BatchLinkedProduct
	groups       map[string]*BatchGroupView // 只含有商品要新建的分组
	groupOrder   []string
	kinds        map[string]*BatchKindPlan // 只含有商品要新建的种类
	kindOrder    []string
	li           *batchLineInfo
}

func (p *batchPlan) settings() BatchSettings {
	return BatchSettings{Markup: p.markup.Map(), Status: p.status, OnExisting: p.onExisting, UpdateMarkup: p.updateMarkup}
}

// params 建本地商品写进 provision_params 的参数：插件给的上游商品参数 + 接入点。
func (p *batchPlan) params(it plugin.UpstreamCatalogItem) map[string]string {
	out := map[string]string{}
	for k, v := range it.Params {
		out[k] = v
	}
	if p.src.EndpointID > 0 {
		out["endpoint_id"] = strconv.FormatInt(p.src.EndpointID, 10)
	}
	return out
}

func resolveBatchPlan(ctx context.Context, req *BatchImportReq) (*batchPlan, error) {
	bs, err := resolveBatchSource(ctx, req.EndpointID, req.Plugin)
	if err != nil {
		return nil, err
	}
	mk, err := ParseMarkup(req.Markup)
	if err != nil {
		return nil, err
	}
	plan := &batchPlan{src: bs, markup: mk, status: req.Status, onExisting: strings.TrimSpace(req.OnExisting),
		updateMarkup: req.UpdateMarkup, groups: map[string]*BatchGroupView{}, kinds: map[string]*BatchKindPlan{}}
	switch plan.status {
	case 0:
		plan.status = 2
	case 1, 2, 3:
	default:
		return nil, fmt.Errorf("导入后的状态只能是 1 上架 / 2 下架 / 3 草稿")
	}
	switch plan.onExisting {
	case "":
		plan.onExisting = "skip"
	case "skip", "update":
	default:
		return nil, fmt.Errorf("已导入商品的处理只能是 skip（跳过）或 update（更新价格和规格）")
	}

	cat, _, err := fetchBatchCatalog(ctx, bs, false)
	if err != nil {
		return nil, err
	}
	byID := map[string]plugin.UpstreamCatalogItem{}
	for _, it := range cat.Items {
		byID[it.ID] = it
	}
	groupOf := map[string]plugin.UpstreamCatalogGroup{}
	for _, g := range cat.Groups {
		groupOf[g.ID] = g
	}
	seen := map[string]bool{}
	var missing []string
	for _, r := range req.Items {
		id := strings.TrimSpace(r.ID)
		if id == "" || seen[id] {
			continue // 同一个上游商品勾两次只算一次
		}
		seen[id] = true
		it, ok := byID[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		kind := normKind(it.Kind)
		if k := strings.TrimSpace(r.Kind); k != "" {
			if normKind(k) != k {
				return nil, fmt.Errorf("商品 %s 的业务线种类 %q 不认识（只能是 vm / dedicated / ssl / generic）", id, k)
			}
			kind = k
		}
		name := strings.TrimSpace(r.Name)
		if utf8.RuneCountInString(name) > batchNameMax {
			return nil, fmt.Errorf("商品 %s 的名称超过 %d 个字", id, batchNameMax)
		}
		if name == "" {
			name = clipRunes(strings.TrimSpace(it.Name), batchNameMax)
		}
		if name == "" {
			name = "上游商品 #" + id
		}
		g, ok := groupOf[it.GroupID]
		if !ok {
			g = plugin.UpstreamCatalogGroup{ID: it.GroupID} // 插件没把这个分组列进 Groups：按编号起名
			groupOf[it.GroupID] = g
		}
		plan.sels = append(plan.sels, batchSel{item: it, name: name, kind: kind, groupName: batchGroupName(g, bs.Title)})
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("上游目录里找不到这些商品：%s（可能已下架或目录有变），请刷新目录后再选", strings.Join(missing, "、"))
	}
	if len(plan.sels) == 0 {
		return nil, fmt.Errorf("没有勾选任何商品")
	}
	if len(plan.sels) > batchMaxItems {
		return nil, fmt.Errorf("一次最多导入 %d 个商品，请分批", batchMaxItems)
	}

	if plan.linked, err = loadLinkedProducts(ctx, bs); err != nil {
		return nil, err
	}
	cats, err := loadLocalCategories(ctx)
	if err != nil {
		return nil, err
	}
	if plan.li, err = loadBatchLines(ctx, bs.Plugin); err != nil {
		return nil, err
	}
	prefix := batchCodePrefix(bs.Site)
	for _, s := range plan.sels {
		// 只有要新建的商品才需要分类和资源类型（已导入的更新不动分类）
		if s.item.Unsupported != "" || len(plan.linked[s.item.ID]) > 0 {
			continue
		}
		gid := s.item.GroupID
		if g := plan.groups[gid]; g != nil {
			g.Items++
		} else {
			cp, err := resolveGroupPlan(groupOf[gid], s.groupName, req.Groups[gid], cats, prefix)
			if err != nil {
				return nil, fmt.Errorf("上游分组「%s」：%w", s.groupName, err)
			}
			plan.groups[gid] = &BatchGroupView{GroupID: gid, GroupName: s.groupName, Items: 1, Category: cp}
			plan.groupOrder = append(plan.groupOrder, gid)
		}
		if plan.kinds[s.kind] == nil {
			kp, err := resolveKindPlan(s.kind, req.ResourceTypes[s.kind], plan.li, bs.PluginTitle)
			if err != nil {
				return nil, err
			}
			plan.kinds[s.kind] = &kp
			plan.kindOrder = append(plan.kindOrder, s.kind)
		}
	}
	return plan, nil
}

// resolveGroupPlan 管理员给的分类安排核一遍；没给按建议。
func resolveGroupPlan(g plugin.UpstreamCatalogGroup, name string, r BatchGroupReq, cats []localCategory, prefix string) (BatchCategoryPlan, error) {
	if strings.TrimSpace(r.Action) == "" {
		return proposeCategory(g, name, cats, prefix), nil
	}
	byID := map[int64]localCategory{}
	for _, c := range cats {
		byID[c.ID] = c
	}
	switch r.Action {
	case "existing":
		c, ok := byID[r.CategoryID]
		if !ok {
			return BatchCategoryPlan{}, fmt.Errorf("要并入的分类 #%d 不存在", r.CategoryID)
		}
		return BatchCategoryPlan{Action: "existing", CategoryID: c.ID, Name: c.Name}, nil
	case "create":
		cp := BatchCategoryPlan{Action: "create", Name: strings.TrimSpace(r.Name), code: prefix + "-g" + g.ID}
		if cp.Name == "" {
			cp.Name = name
		}
		if utf8.RuneCountInString(cp.Name) > batchNameMax || utf8.RuneCountInString(strings.TrimSpace(r.ParentName)) > batchNameMax {
			return BatchCategoryPlan{}, fmt.Errorf("分类名称超过 %d 个字", batchNameMax)
		}
		if r.ParentID > 0 {
			p, ok := byID[r.ParentID]
			if !ok {
				return BatchCategoryPlan{}, fmt.Errorf("上级分类 #%d 不存在", r.ParentID)
			}
			if p.ParentID != 0 {
				return BatchCategoryPlan{}, fmt.Errorf("上级分类「%s」不是一级分类（分类最多两级）", p.Name)
			}
			cp.ParentID = p.ID
		} else if pn := strings.TrimSpace(r.ParentName); pn != "" {
			cp.ParentName = pn
			if pn == strings.TrimSpace(g.ParentName) {
				cp.parentCode = prefix + "-f" + g.ParentID
			}
		}
		return cp, nil
	}
	return BatchCategoryPlan{}, fmt.Errorf("分类安排只能是 create（新建）或 existing（并到已有分类）")
}

// resolveKindPlan 管理员给的资源类型安排核一遍；没给按建议。
func resolveKindPlan(kind string, r BatchKindReq, li *batchLineInfo, pluginTitle string) (BatchKindPlan, error) {
	if strings.TrimSpace(r.Action) == "" {
		return proposeKind(kind, li, pluginTitle), nil
	}
	kp := BatchKindPlan{Kind: kind, KindName: li.kindName(kind)}
	switch r.Action {
	case "existing":
		rt := li.rtByID(r.ResourceTypeID)
		if rt == nil {
			return kp, fmt.Errorf("「%s」类商品要进的资源类型 #%d 不存在，或者不是这个渠道（%s）的", kp.KindName, r.ResourceTypeID, pluginTitle)
		}
		kp.Action, kp.ResourceTypeID, kp.Name, kp.LineName = "existing", rt.ID, rt.Name, rt.LineName
		kp.Mismatch = rt.LineKind != kind
		return kp, nil
	case "create":
		kp.Action, kp.Name, kp.LineName = "create", strings.TrimSpace(r.Name), kp.KindName
		if kp.Name == "" {
			kp.Name = pluginTitle + "·" + kp.KindName
		}
		if utf8.RuneCountInString(kp.Name) > batchNameMax {
			return kp, fmt.Errorf("资源类型名称超过 %d 个字", batchNameMax)
		}
		return kp, nil
	}
	return kp, fmt.Errorf("资源类型安排只能是 existing（用已有的）或 create（新建）")
}

// ---- 任务 ----

type batchJob struct {
	mu       sync.Mutex
	v        BatchJob
	site     string
	plan     *batchPlan
	ups      []*plugin.UpstreamProduct // 预览读到的全貌，与 v.Items 一一对应
	cancel   context.CancelFunc
	created  time.Time
	finished time.Time
	adminID  int64
}

type batchStore struct {
	mu      sync.Mutex
	jobs    map[string]*batchJob
	preview map[string]string // 站点 → 正在跑的预览
	running map[string]string // 站点 → 正在跑的导入
}

var batchJobs = &batchStore{jobs: map[string]*batchJob{}, preview: map[string]string{}, running: map[string]string{}}

func newBatchJobID(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return prefix + strconv.FormatInt(time.Now().Unix(), 36) + hex.EncodeToString(b)
}

// sweep 清掉跑完超过 2 小时的任务（调用方持锁）。
func (s *batchStore) sweep() {
	for id, j := range s.jobs {
		j.mu.Lock()
		old := j.v.Status != "running" && time.Since(j.finished) > batchJobKeep
		j.mu.Unlock()
		if old {
			delete(s.jobs, id)
		}
	}
}

func (s *batchStore) get(id string) *batchJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id]
}

// snapshot 当前进度的副本（条目是值拷贝；条目里的切片写好以后就不再改）。
func (j *batchJob) snapshot() *BatchJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := j.v
	v.Items = append([]BatchPlanItem{}, j.v.Items...)
	v.Categories = append([]BatchGroupView{}, j.v.Categories...)
	v.Kinds = append([]BatchKindPlan{}, j.v.Kinds...)
	v.CreatedCategories = append([]BatchCreated(nil), j.v.CreatedCategories...)
	v.CreatedResourceTypes = append([]BatchCreated(nil), j.v.CreatedResourceTypes...)
	v.RemovedEmpty = append([]BatchCreated(nil), j.v.RemovedEmpty...)
	v.Summary = map[string]int{}
	for _, it := range v.Items {
		v.Summary[it.Action]++
		if it.HeldOffline {
			v.Summary["held_offline"]++
		}
	}
	if v.Type == "preview" {
		for _, g := range v.Categories {
			if g.Category.Action == "create" {
				v.Summary["categories_to_create"]++
			}
		}
		for _, k := range v.Kinds {
			if k.Action == "create" {
				v.Summary["resource_types_to_create"]++
			}
		}
	}
	return &v
}

func (j *batchJob) setItem(i int, it BatchPlanItem, up *plugin.UpstreamProduct) {
	if it.Warnings == nil {
		it.Warnings = []string{}
	}
	j.mu.Lock()
	j.v.Items[i] = it
	if up != nil && i < len(j.ups) {
		j.ups[i] = up
	}
	j.v.Done++
	j.mu.Unlock()
}

func (j *batchJob) finish(status, errMsg string) {
	j.mu.Lock()
	j.v.Status, j.v.Error = status, errMsg
	j.finished = time.Now()
	j.v.FinishedAt = j.finished.Format(time.RFC3339)
	if j.v.Type == "preview" && status == "done" {
		j.v.ValidUntil = j.finished.Add(batchPreviewValid).Format(time.RFC3339)
	}
	j.mu.Unlock()
}

// GetBatchJob 任务进度与结果。
func GetBatchJob(id string) (*BatchJob, error) {
	j := batchJobs.get(strings.TrimSpace(id))
	if j == nil {
		return nil, fmt.Errorf("任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）")
	}
	return j.snapshot(), nil
}

func baseItem(s batchSel, li *batchLineInfo) BatchPlanItem {
	return BatchPlanItem{UpstreamID: s.item.ID, Name: s.name, GroupID: s.item.GroupID, GroupName: s.groupName,
		Type: s.item.Type, TypeName: s.item.TypeName, Kind: s.kind, KindName: li.kindName(s.kind),
		Action: "pending", Warnings: []string{}}
}

// StartBatchPreview 核好入参、起预览任务，立刻返回。
func StartBatchPreview(ctx context.Context, req *BatchImportReq, adminID int64) (*BatchJob, error) {
	plan, err := resolveBatchPlan(ctx, req)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	j := &batchJob{site: plan.src.Site, plan: plan, created: now, adminID: adminID, ups: make([]*plugin.UpstreamProduct, len(plan.sels))}
	j.v = BatchJob{ID: newBatchJobID("bp"), Type: "preview", Status: "running", Total: len(plan.sels), CreatedAt: now.Format(time.RFC3339),
		Source: plan.src.view(), Settings: plan.settings(), Categories: []BatchGroupView{}, Kinds: []BatchKindPlan{}}
	for _, gid := range plan.groupOrder {
		j.v.Categories = append(j.v.Categories, *plan.groups[gid])
	}
	for _, k := range plan.kindOrder {
		j.v.Kinds = append(j.v.Kinds, *plan.kinds[k])
	}
	for _, s := range plan.sels {
		j.v.Items = append(j.v.Items, baseItem(s, plan.li))
	}
	jctx, cancel := context.WithTimeout(context.Background(), batchPreviewTimeout)
	j.cancel = cancel

	batchJobs.mu.Lock()
	batchJobs.sweep()
	if prev := batchJobs.jobs[batchJobs.preview[j.site]]; prev != nil && prev.cancel != nil {
		prev.cancel() // 改了设置重新预览：上一次不用再跑了
	}
	batchJobs.jobs[j.v.ID] = j
	batchJobs.preview[j.site] = j.v.ID
	batchJobs.mu.Unlock()

	hlog.CtxInfof(ctx, "upstream batch preview %s: admin %d, %s #%d, %d 个商品", j.v.ID, adminID, plan.src.Plugin, plan.src.EndpointID, len(plan.sels))
	go runBatchPreview(jctx, cancel, j)
	return j.snapshot(), nil
}

func runBatchPreview(ctx context.Context, cancel context.CancelFunc, j *batchJob) {
	defer cancel()
	plan := j.plan
	sem := make(chan struct{}, batchPreviewWorkers)
	var wg sync.WaitGroup
	for i, s := range plan.sels {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(i int, s batchSel) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				if r := recover(); r != nil {
					hlog.Errorf("upstream batch preview %s item %s panic: %v\n%s", j.v.ID, s.item.ID, r, debug.Stack())
					it := baseItem(s, plan.li)
					it.Action, it.Reason = "failed", fmt.Sprintf("内部错误：%v", r)
					j.setItem(i, it, nil)
				}
			}()
			it, up := previewBatchItem(ctx, plan, s)
			j.setItem(i, it, up)
		}(i, s)
	}
	wg.Wait()
	status, msg := "done", ""
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		status, msg = "failed", fmt.Sprintf("预览超过 %d 分钟还没跑完（上游太慢或勾得太多），请分批预览", int(batchPreviewTimeout.Minutes()))
	case ctx.Err() != nil:
		status = "canceled" // 同一个上游又提交了预览
	}
	j.finish(status, msg)
	batchJobs.mu.Lock()
	if batchJobs.preview[j.site] == j.v.ID {
		delete(batchJobs.preview, j.site)
	}
	batchJobs.mu.Unlock()
	hlog.Infof("upstream batch preview %s %s", j.v.ID, status)
}

// previewBatchItem 预览一个上游商品：读全貌、算价，或者说清楚为什么跳过 / 不行。
func previewBatchItem(ctx context.Context, plan *batchPlan, s batchSel) (BatchPlanItem, *plugin.UpstreamProduct) {
	it := baseItem(s, plan.li)
	existing := plan.linked[s.item.ID]
	it.Existing = existing
	if s.item.Unsupported != "" {
		it.Action, it.Reason = "unsupported", s.item.Unsupported
		return it, nil
	}
	if len(existing) > 0 && plan.onExisting == "skip" {
		it.Action, it.Reason = "skip", fmt.Sprintf("已导入过（%s），按设置跳过", linkedText(existing))
		return it, nil
	}
	params := plan.params(s.item)
	rtID := int64(0)
	if kp := plan.kinds[s.kind]; kp != nil {
		rtID = kp.ResourceTypeID
	}
	up, err := fetchUpstream(ctx, plan.src.src, rtID, mapToAny(params), false)
	if err != nil {
		it.Action, it.Reason = "failed", "读取上游商品失败："+err.Error()
		return it, nil
	}
	if err := upstreamPriceIncomplete(up); err != nil {
		it.Action, it.Reason = "failed", err.Error()
		return it, nil
	}
	conv, rate, err := upstreamConverter(ctx, up.Currency)
	if err != nil {
		it.Action, it.Reason = "failed", err.Error()
		return it, nil
	}
	it.Currency, it.ConvertRate = up.Currency, rate
	if len(existing) > 0 {
		it.Action = "update"
		// 要不要手填只看上游给没给价，和各商品自己的加价规则无关：按成本价、不加价算一遍就知道
		it.ManualPrices = manualPricesOf(BuildFollowPlan(up, Markup{Type: "fixed", Value: "0", Rounding: "cent"}, conv))
		it.NeedsManualPrice = len(it.ManualPrices) > 0
		it.Updates = previewUpdates(ctx, plan, existing, up, conv)
		bad := 0
		for _, u := range it.Updates {
			if u.Error != "" {
				bad++
			}
		}
		if bad == len(it.Updates) {
			it.Action, it.Reason = "failed", "已导入的商品都更新不了："+it.Updates[0].Error
		}
		return it, up
	}
	if err := checkMarkupBasis(plan.markup, up); err != nil {
		it.Action, it.Reason = "failed", err.Error()
		return it, nil
	}
	fp := BuildFollowPlan(up, plan.markup, conv)
	if len(fp.Cycles) == 0 {
		it.Action, it.Reason = "failed", "上游商品没有一个周期能对应到本地计费周期（月 / 季 / 半年 / 年），无法导入"
		it.Warnings = append(it.Warnings, fp.Warnings...)
		return it, nil
	}
	it.Action = "create"
	for _, cy := range fp.Cycles {
		it.Cycles = append(it.Cycles, BatchCyclePrice{Cycle: cy.Cycle, CycleName: cy.CycleName, UpstreamPrice: cy.UpstreamPrice,
			Price: cy.Price, Margin: cy.Margin, DefaultConfig: cy.DefaultConfig})
	}
	it.Specs = len(fp.Specs)
	for _, sp := range fp.Specs {
		if sp.Priced {
			it.PricedSpecs++
		}
	}
	it.Warnings = append(it.Warnings, fp.Warnings...)
	it.ManualPrices = manualPricesOf(fp)
	it.NeedsManualPrice = len(it.ManualPrices) > 0
	if plan.status == 1 && it.NeedsManualPrice {
		// 导入时会按下架建（见 batchImportRun.create）：预览里就说清楚，别等导完才发现没上架
		it.HeldOffline = true
		it.Warnings = append(it.Warnings, heldOfflineNote(it.ManualPrices))
	}
	if kp := plan.kinds[s.kind]; kp != nil && kp.Mismatch {
		it.Warnings = append(it.Warnings, fmt.Sprintf("会进「%s」业务线（这个渠道没有归到「%s」的资源类型）", kp.LineName, kp.KindName))
	}
	return it, up
}

// previewUpdates 「更新价格和规格」：每个已导入的商品会怎么更新。
func previewUpdates(ctx context.Context, plan *batchPlan, existing []BatchLinkedProduct, up *plugin.UpstreamProduct,
	conv func(string) string) []BatchUpdate {
	var out []BatchUpdate
	for _, lp := range existing {
		u := BatchUpdate{ProductID: lp.ID, Name: lp.Name, Mode: lp.Mode, EndpointID: lp.EndpointID, Changes: -1}
		switch {
		case lp.Mode != "follow":
			u.Note = "自定价商品：同步规格，已有的售价不动；上游新增的档位、放大的数量范围按上游成本价补上，结果里会列出来，请到计价页改成你的售价"
		case lp.EndpointID != plan.src.EndpointID:
			u.Note = fmt.Sprintf("跟随上游，但用的是另一个接入点（#%d）：导入时按它自己的接入点重新读上游再同步", lp.EndpointID)
		default:
			prod := repo.NewProductRepo().FindByID(ctx, lp.ID)
			st, ok := (*FollowState)(nil), false
			if prod != nil {
				st, ok = loadFollowState(prod)
			}
			if !ok {
				u.Error = "读不到这个商品的跟随上游设置"
				break
			}
			mk := st.Markup
			if plan.updateMarkup {
				mk = plan.markup
				u.Note = "跟随上游：按上游重建规格和价格，加价规则换成这次的"
			} else {
				u.Note = "跟随上游：按上游重建规格和价格，用它自己的加价规则"
			}
			if err := checkMarkupBasis(mk, up); err != nil {
				u.Error = err.Error()
				break
			}
			changes, notes, err := diffFollowPlan(ctx, lp.ID, BuildFollowPlan(up, mk, conv))
			if err != nil {
				u.Error = err.Error()
				break
			}
			u.Changes = len(changes)
			if len(notes) > 0 {
				u.Note += "；" + strings.Join(notes, "；")
			}
		}
		out = append(out, u)
	}
	return out
}

func linkedText(ls []BatchLinkedProduct) string {
	parts := make([]string, 0, len(ls))
	for _, l := range ls {
		parts = append(parts, fmt.Sprintf("商品 #%d「%s」", l.ID, l.Name))
	}
	return strings.Join(parts, "、")
}

// StartBatchImport 按一次预览的结果起导入任务，立刻返回。同一个预览重复调用回同一个导入任务。
func StartBatchImport(ctx context.Context, previewID string, adminID int64) (*BatchJob, error) {
	pj := batchJobs.get(strings.TrimSpace(previewID))
	if pj == nil {
		return nil, fmt.Errorf("预览不存在或已过期（服务重启后预览会清空），请重新预览")
	}
	batchJobs.mu.Lock()
	defer batchJobs.mu.Unlock()
	pj.mu.Lock()
	ptype, pstatus, importID, finished := pj.v.Type, pj.v.Status, pj.v.ImportID, pj.finished
	pj.mu.Unlock()
	if ptype != "preview" {
		return nil, fmt.Errorf("任务 %s 不是预览", previewID)
	}
	if importID != "" {
		if ij := batchJobs.jobs[importID]; ij != nil {
			return ij.snapshot(), nil // 重复点导入：回已经起的那个
		}
	}
	switch pstatus {
	case "running":
		return nil, fmt.Errorf("预览还没跑完，请等预览完成后再导入")
	case "canceled":
		return nil, fmt.Errorf("这次预览已被新的预览取代，请用最新的预览导入")
	case "done":
	default:
		return nil, fmt.Errorf("预览没有成功完成，请重新预览")
	}
	if time.Since(finished) > batchPreviewValid {
		return nil, fmt.Errorf("预览已超过 %d 分钟，上游价格可能变了，请重新预览", int(batchPreviewValid.Minutes()))
	}
	if other := batchJobs.running[pj.site]; other != "" {
		return nil, fmt.Errorf("这个上游正在导入（任务 %s），等它跑完再导", other)
	}
	src := pj.snapshot()
	todo := 0
	for _, it := range src.Items {
		if it.Action == "create" || it.Action == "update" {
			todo++
		}
	}
	if todo == 0 {
		return nil, fmt.Errorf("预览里没有要新建或更新的商品")
	}
	now := time.Now()
	j := &batchJob{site: pj.site, plan: pj.plan, created: now, adminID: adminID}
	pj.mu.Lock()
	j.ups = append([]*plugin.UpstreamProduct{}, pj.ups...)
	pj.mu.Unlock()
	j.v = BatchJob{ID: newBatchJobID("bi"), Type: "import", Status: "running", Total: len(src.Items), CreatedAt: now.Format(time.RFC3339),
		PreviewID: src.ID, Source: src.Source, Settings: src.Settings, Categories: src.Categories, Kinds: src.Kinds}
	for _, it := range src.Items {
		it.Action, it.Reason = "pending", pendingReason(it)
		j.v.Items = append(j.v.Items, it)
	}
	batchJobs.sweep()
	batchJobs.jobs[j.v.ID] = j
	batchJobs.running[j.site] = j.v.ID
	pj.mu.Lock()
	pj.v.ImportID = j.v.ID
	pj.mu.Unlock()

	hlog.CtxInfof(ctx, "upstream batch import %s (preview %s): admin %d, %d 个要新建 / 更新", j.v.ID, src.ID, adminID, todo)
	r := &batchImportRun{job: j, plan: pj.plan, preview: src.Items, catIDs: map[string]int64{}, catErrs: map[string]error{},
		rtIDs: map[string]int64{}, rtErrs: map[string]error{}, topByName: map[string]int64{}}
	go r.run()
	return j.snapshot(), nil
}

func pendingReason(it BatchPlanItem) string {
	switch it.Action {
	case "create", "update":
		return ""
	}
	return it.Reason
}

// ---- 导入 ----

type batchImportRun struct {
	job     *batchJob
	plan    *batchPlan
	preview []BatchPlanItem

	catIDs    map[string]int64 // 上游分组 → 本地分类
	catErrs   map[string]error
	topByName map[string]int64 // 这次按名字新建 / 认领的一级分类
	rtIDs     map[string]int64 // 种类 → 资源类型
	rtErrs    map[string]error
	cats      []BatchCreated // 这次新建的分类（按建的顺序）
	rts       []BatchCreated
}

func (r *batchImportRun) run() {
	ctx, cancel := context.WithTimeout(context.Background(), batchImportTimeout)
	defer cancel()
	j := r.job
	for i, pi := range r.preview {
		var up *plugin.UpstreamProduct
		if i < len(j.ups) {
			up = j.ups[i]
		}
		j.setItem(i, r.importOne(ctx, pi, up), nil)
	}
	r.cleanup(ctx)
	j.mu.Lock()
	j.v.CreatedCategories = append([]BatchCreated(nil), r.cats...)
	j.v.CreatedResourceTypes = append([]BatchCreated(nil), r.rts...)
	j.mu.Unlock()
	j.finish("done", "")
	batchJobs.mu.Lock()
	if batchJobs.running[j.site] == j.v.ID {
		delete(batchJobs.running, j.site)
	}
	batchJobs.mu.Unlock()
	s := j.snapshot()
	hlog.Infof("upstream batch import %s done: 新建 %d 更新 %d 跳过 %d 失败 %d", j.v.ID,
		s.Summary["created"], s.Summary["updated"], s.Summary["skipped"], s.Summary["failed"])
}

func (r *batchImportRun) importOne(ctx context.Context, pi BatchPlanItem, up *plugin.UpstreamProduct) (out BatchPlanItem) {
	out = pi
	out.Warnings = append([]string{}, pi.Warnings...)
	defer func() {
		if rec := recover(); rec != nil {
			hlog.Errorf("upstream batch import %s item %s panic: %v\n%s", r.job.v.ID, pi.UpstreamID, rec, debug.Stack())
			out.Action, out.Reason = "failed", fmt.Sprintf("内部错误：%v", rec)
		}
	}()
	switch pi.Action {
	case "create":
		return r.create(ctx, out, up)
	case "update":
		return r.update(ctx, out, up)
	case "skip":
		out.Action = "skipped"
	case "unsupported":
		out.Action, out.Reason = "skipped", "上游不支持："+pi.Reason
	default: // failed / pending（预览被取消前没轮到的不会走到这里：取消的预览不让导入）
		out.Action, out.Reason = "skipped", "预览时没通过："+pi.Reason
	}
	return out
}

func (r *batchImportRun) create(ctx context.Context, out BatchPlanItem, up *plugin.UpstreamProduct) BatchPlanItem {
	fail := func(err error) BatchPlanItem {
		out.Action, out.Reason = "failed", err.Error()
		return out
	}
	if up == nil {
		return fail(fmt.Errorf("预览时读到的上游数据丢了，请重新预览"))
	}
	// 预览之后又有人导了这个上游商品：不建第二个
	linked, err := loadLinkedProducts(ctx, r.plan.src)
	if err != nil {
		return fail(err)
	}
	if ls := linked[out.UpstreamID]; len(ls) > 0 {
		out.Action, out.Reason, out.Existing = "skipped", fmt.Sprintf("预览之后已经导入过（%s），没有再建", linkedText(ls)), ls
		return out
	}
	rtID, err := r.resourceType(ctx, out.Kind)
	if err != nil {
		return fail(err)
	}
	catID, err := r.category(ctx, out.GroupID)
	if err != nil {
		return fail(err)
	}
	var sel plugin.UpstreamCatalogItem
	for _, s := range r.plan.sels {
		if s.item.ID == out.UpstreamID {
			sel = s.item
		}
	}
	params := r.plan.params(sel)
	// 选了「导入后上架」、但有规格要手填价格的（预览里 needs_manual_price）：这几项导入后没有计价项，
	// 上架就是按 0 元或低一档在卖。先按下架建，填好价格再上架（product-3）。
	status, held := r.plan.status, false
	if status == 1 && out.NeedsManualPrice {
		status, held = 2, true
	}
	req := &ImportUpstreamReq{Name: out.Name, CategoryID: catID, ResourceTypeID: rtID, Status: status,
		ProvisionParams: params, Markup: r.plan.markup.Map()}
	res, err := Get().importFollow(ctx, req, r.plan.markup, r.plan.src.src, mapToAny(params), up)
	if err != nil {
		return fail(err)
	}
	out.Action, out.Reason = "created", ""
	out.ProductID, out.CategoryID, out.ResourceTypeID, out.Rules = res.ID, catID, rtID, res.Rules
	out.Specs = res.Specs
	out.HeldOffline = held
	if held {
		out.Warnings = append(out.Warnings, heldOfflineNote(out.ManualPrices))
	}
	out.Warnings = uniqueStrings(append(out.Warnings, res.Warnings...))
	info := map[string]any{"plugin": r.plan.src.Plugin, "endpoint_id": r.plan.src.EndpointID, "upstream_id": out.UpstreamID,
		"group_id": out.GroupID, "group_name": out.GroupName, "type": out.Type, "batch": r.job.v.ID,
		"at": time.Now().Format(time.RFC3339)}
	if err := saveProductExtraKey(ctx, res.ID, batchExtraKey, info); err != nil {
		out.Warnings = append(out.Warnings, "商品建好了，但来源记录没写上："+err.Error())
	}
	return out
}

func (r *batchImportRun) update(ctx context.Context, out BatchPlanItem, up *plugin.UpstreamProduct) BatchPlanItem {
	var errs []string
	ok := 0
	updates := make([]BatchUpdate, 0, len(out.Updates))
	for _, u := range out.Updates {
		res, err := r.updateOne(ctx, u.ProductID, up)
		if res != nil {
			u.Warnings, u.CostPriced, u.Held = res.Warnings, res.CostPriced, res.Held
			u.BelowCost, u.Duplicates = res.BelowCost, res.Duplicates
		}
		if err != nil {
			u.OK, u.Error = false, err.Error()
			errs = append(errs, fmt.Sprintf("商品 #%d：%s", u.ProductID, err.Error()))
		} else {
			u.OK, u.Error = true, ""
			ok++
		}
		updates = append(updates, u)
	}
	out.Updates = updates
	if len(errs) > 0 {
		out.Action, out.Reason = "failed", strings.Join(errs, "；")
		if ok > 0 {
			out.Reason = fmt.Sprintf("%d 个更新成功，其余失败：%s", ok, out.Reason)
		}
		return out
	}
	out.Action, out.Reason = "updated", ""
	return out
}

// updateOne 「更新价格和规格」一个已导入的商品：跟随上游且同一个接入点 → 用预览读到的全貌同步；
// 跟随上游但别的接入点 → 按它自己的接入点重新读上游同步（进货价跟着账号走，不能拿这个接入点的价）；
// 自定价 → 同步规格，已有的售价不动，新增的补成本价（第一个返回值里点名；跟随上游的为 nil）。
func (r *batchImportRun) updateOne(ctx context.Context, productID int64, up *plugin.UpstreamProduct) (*SyncUpstreamSpecsResult, error) {
	prod := repo.NewProductRepo().FindByID(ctx, productID)
	if prod == nil {
		return nil, fmt.Errorf("商品已被删除")
	}
	st, ok := loadFollowState(prod)
	if !ok || st.Mode != "follow" {
		return syncUpstreamSpecsBatch(ctx, productID)
	}
	var mk *Markup
	if r.plan.updateMarkup {
		m := r.plan.markup
		mk = &m
	}
	params := productParams(prod)
	if paramEndpointID(params) == r.plan.src.EndpointID && up != nil {
		_, err := resyncFollow(ctx, prod, st, r.plan.src.src, params, up, true, mk)
		return nil, err
	}
	if _, err := ResyncUpstreamProduct(ctx, productID, true); err != nil {
		return nil, err
	}
	if mk != nil {
		if _, err := SetFollowMarkup(ctx, productID, mk.Map()); err != nil {
			return nil, fmt.Errorf("规格和价格同步了，但加价规则没换成：%w", err)
		}
	}
	return nil, nil
}

// resourceType 这种商品进哪个资源类型；要新建的第一次用到时建。
func (r *batchImportRun) resourceType(ctx context.Context, kind string) (int64, error) {
	if id, ok := r.rtIDs[kind]; ok {
		return id, nil
	}
	if err, ok := r.rtErrs[kind]; ok {
		return 0, err
	}
	id, err := r.ensureResourceType(ctx, kind)
	if err != nil {
		r.rtErrs[kind] = err
		return 0, err
	}
	r.rtIDs[kind] = id
	return id, nil
}

func (r *batchImportRun) ensureResourceType(ctx context.Context, kind string) (int64, error) {
	kp := r.plan.kinds[kind]
	if kp == nil {
		return 0, fmt.Errorf("没有给「%s」类商品安排资源类型", kind)
	}
	pool := globals.DB.Pool
	prov := r.plan.src.Plugin
	if kp.Action == "existing" {
		var got string
		if err := pool.QueryRow(ctx, `SELECT provisioner_type FROM cloud_resource_types WHERE id = $1 AND deleted_at IS NULL`,
			kp.ResourceTypeID).Scan(&got); err != nil {
			return 0, fmt.Errorf("资源类型 #%d 不存在（可能刚被删了）", kp.ResourceTypeID)
		}
		if got != prov {
			return 0, fmt.Errorf("资源类型 #%d 已经不是 %s 渠道的了", kp.ResourceTypeID, prov)
		}
		return kp.ResourceTypeID, nil
	}
	codeVal := prov + "-" + kind
	var taken bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_resource_types WHERE code = $1)`, codeVal).Scan(&taken); err != nil {
		return 0, err
	}
	if taken {
		codeVal = genCode("rt")
	}
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status, created_at, updated_at)
		VALUES ($1, $2, $3, 0, 1, NOW(), NOW()) RETURNING id`, codeVal, kp.Name, prov).Scan(&id); err != nil {
		return 0, fmt.Errorf("新建资源类型「%s」失败：%w", kp.Name, err)
	}
	r.rts = append(r.rts, BatchCreated{ID: id, Name: kp.Name})
	if _, c := productline_service.AssignChannel(ctx, id, kind); c != code.Success {
		hlog.CtxWarnf(ctx, "upstream batch: 资源类型 %d 归到业务线 %s 失败（code %d）", id, kind, c)
	}
	return id, nil
}

// category 这个上游分组进哪个本地分类；要新建的第一次用到时建。
func (r *batchImportRun) category(ctx context.Context, gid string) (int64, error) {
	if id, ok := r.catIDs[gid]; ok {
		return id, nil
	}
	if err, ok := r.catErrs[gid]; ok {
		return 0, err
	}
	g := r.plan.groups[gid]
	if g == nil {
		return 0, fmt.Errorf("没有给这个上游分组安排分类")
	}
	id, err := r.ensureCategory(ctx, g.Category)
	if err != nil {
		err = fmt.Errorf("分类「%s」：%w", g.Category.Name, err)
		r.catErrs[gid] = err
		return 0, err
	}
	r.catIDs[gid] = id
	return id, nil
}

func (r *batchImportRun) ensureCategory(ctx context.Context, cp BatchCategoryPlan) (int64, error) {
	pool := globals.DB.Pool
	if cp.Action == "existing" {
		var id int64
		if err := pool.QueryRow(ctx, `SELECT id FROM product_categories WHERE id = $1 AND deleted_at IS NULL`, cp.CategoryID).Scan(&id); err != nil {
			return 0, fmt.Errorf("分类 #%d 不存在（可能刚被删了）", cp.CategoryID)
		}
		return id, nil
	}
	parentID := cp.ParentID
	if parentID > 0 {
		var pp int64
		if err := pool.QueryRow(ctx, `SELECT COALESCE(parent_id, 0) FROM product_categories WHERE id = $1 AND deleted_at IS NULL`,
			parentID).Scan(&pp); err != nil {
			return 0, fmt.Errorf("上级分类 #%d 不存在（可能刚被删了）", parentID)
		}
		if pp != 0 {
			return 0, fmt.Errorf("上级分类 #%d 不是一级分类", parentID)
		}
	} else if cp.ParentName != "" {
		id, err := r.topCategory(ctx, cp.ParentName, cp.parentCode)
		if err != nil {
			return 0, err
		}
		parentID = id
	}
	return r.createCategory(ctx, cp.Name, cp.code, parentID)
}

// topCategory 按名字要一个一级分类：这次建过的 / 上次为同一个上游一级分组建的 / 同名的一级分类都直接用，没有就建。
func (r *batchImportRun) topCategory(ctx context.Context, name, codeVal string) (int64, error) {
	if id, ok := r.topByName[name]; ok {
		return id, nil
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM product_categories
		WHERE deleted_at IS NULL AND COALESCE(parent_id, 0) = 0 AND (code = $1 OR name = $2)
		ORDER BY (code = $1) DESC, sort_order, id LIMIT 1`, codeVal, name).Scan(&id)
	if err != nil {
		if id, err = r.createCategory(ctx, name, codeVal, 0); err != nil {
			return 0, err
		}
	}
	r.topByName[name] = id
	return id, nil
}

// createCategory 新建分类。编码被占了（含软删的）就另起一个。
func (r *batchImportRun) createCategory(ctx context.Context, name, codeVal string, parentID int64) (int64, error) {
	pool := globals.DB.Pool
	if codeVal == "" {
		codeVal = genCode("cat")
	} else {
		var taken bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM product_categories WHERE code = $1)`, codeVal).Scan(&taken); err != nil {
			return 0, err
		}
		if taken {
			codeVal = genCode("cat")
		}
	}
	var parent any
	if parentID > 0 {
		parent = parentID
	}
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, sort_order, status, created_at, updated_at)
		VALUES ($1, $2, $3, 0, 1, NOW(), NOW()) RETURNING id`, parent, name, codeVal).Scan(&id); err != nil {
		return 0, fmt.Errorf("新建分类「%s」失败：%w", name, err)
	}
	r.cats = append(r.cats, BatchCreated{ID: id, Name: name})
	return id, nil
}

// cleanup 这次新建、却一个商品都没进的分类 / 资源类型删掉（组里的商品全失败了），不留空壳。
func (r *batchImportRun) cleanup(ctx context.Context) {
	pool := globals.DB.Pool
	var kept []BatchCreated
	for i := len(r.cats) - 1; i >= 0; i-- { // 倒着删：子分类建在上级之后
		c := r.cats[i]
		var n int64
		if err := pool.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM products WHERE category_id = $1)
			+ (SELECT COUNT(*) FROM product_categories WHERE parent_id = $1)`, c.ID).Scan(&n); err != nil || n > 0 {
			kept = append([]BatchCreated{c}, kept...)
			continue
		}
		if _, err := pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, c.ID); err != nil {
			hlog.CtxWarnf(ctx, "upstream batch: 删除空分类 %d 失败: %v", c.ID, err)
			kept = append([]BatchCreated{c}, kept...)
			continue
		}
		r.job.mu.Lock()
		r.job.v.RemovedEmpty = append(r.job.v.RemovedEmpty, BatchCreated{ID: c.ID, Name: "分类「" + c.Name + "」"})
		r.job.mu.Unlock()
	}
	r.cats = kept
	var keptRT []BatchCreated
	for _, rt := range r.rts {
		var n int64
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM products WHERE resource_type_id = $1`, rt.ID).Scan(&n); err != nil || n > 0 {
			keptRT = append(keptRT, rt)
			continue
		}
		_, _ = pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, "rt-"+strconv.FormatInt(rt.ID, 10))
		if _, err := pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt.ID); err != nil {
			hlog.CtxWarnf(ctx, "upstream batch: 删除没用上的资源类型 %d 失败: %v", rt.ID, err)
			keptRT = append(keptRT, rt)
			continue
		}
		r.job.mu.Lock()
		r.job.v.RemovedEmpty = append(r.job.v.RemovedEmpty, BatchCreated{ID: rt.ID, Name: "资源类型「" + rt.Name + "」"})
		r.job.mu.Unlock()
	}
	r.rts = keptRT
}

// saveProductExtraKey 往 products.extra 里合并写一个键。
func saveProductExtraKey(ctx context.Context, productID int64, key string, v any) error {
	b, err := sonic.Marshal(map[string]any{key: v})
	if err != nil {
		return err
	}
	_, err = globals.DB.Pool.Exec(ctx, `UPDATE products SET extra = COALESCE(extra,'{}'::jsonb) || $2::jsonb, updated_at = NOW() WHERE id = $1`,
		productID, string(b))
	return err
}
