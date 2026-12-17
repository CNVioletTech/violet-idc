package product_service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

// ---- 纯函数 ----

func TestBatchSiteKey(t *testing.T) {
	if a, b := siteKey("zjmf", "https://V10.Example.com/", 3), siteKey("zjmf", "http://v10.example.com", 0); a != b {
		t.Errorf("同一个上游换了协议 / 大小写 / 结尾斜杠、换了接入点应算同一个站点：%q %q", a, b)
	}
	if siteKey("zjmf", "https://a.com", 1) == siteKey("mofang_finance", "https://a.com", 1) {
		t.Error("不同插件不能算同一个站点")
	}
	if siteKey("zjmf", "", 1) == siteKey("zjmf", "", 2) {
		t.Error("没填 base_url 时按接入点区分")
	}
	if p := batchCodePrefix("zjmf|a.com"); p != batchCodePrefix("zjmf|a.com") || !strings.HasPrefix(p, "up") || len(p) != 10 {
		t.Errorf("编码前缀要稳定：%q", p)
	}
}

func TestProposeCategory(t *testing.T) {
	cats := []localCategory{
		{ID: 1, Name: "云服务器", Code: "cat-1"},
		{ID: 2, ParentID: 1, Name: "香港", Code: "cat-2"},
		{ID: 3, Name: "旧名字", Code: "upabc-g7"},
		{ID: 4, Name: "物理机", Code: "upabc-f9"},
	}
	g := func(id, name, pid, pname string) plugin.UpstreamCatalogGroup {
		return plugin.UpstreamCatalogGroup{ID: id, Name: name, ParentID: pid, ParentName: pname}
	}
	// 上次为这个分组建的（按编码认，改过名也认）
	if p := proposeCategory(g("7", "美国", "", ""), "美国", cats, "upabc"); p.Action != "existing" || p.CategoryID != 3 {
		t.Errorf("按编码：%+v", p)
	}
	// 同名
	if p := proposeCategory(g("8", "香港", "", ""), "香港", cats, "upabc"); p.Action != "existing" || p.CategoryID != 2 {
		t.Errorf("同名：%+v", p)
	}
	// 新建；上游一级分组名对上同名一级分类
	if p := proposeCategory(g("10", "日本", "1", "云服务器"), "日本", cats, "upabc"); p.Action != "create" || p.ParentID != 1 || p.ParentName != "" || p.code != "upabc-g10" {
		t.Errorf("新建挂到同名一级：%+v", p)
	}
	// 上游一级分组上次建过（按编码）
	if p := proposeCategory(g("11", "十堰", "9", "独立服务器"), "十堰", cats, "upabc"); p.ParentID != 4 {
		t.Errorf("上级按编码：%+v", p)
	}
	// 上级也要新建
	if p := proposeCategory(g("12", "韩国", "5", "海外"), "韩国", cats, "upabc"); p.ParentID != 0 || p.ParentName != "海外" || p.parentCode != "upabc-f5" {
		t.Errorf("上级新建：%+v", p)
	}
	// 没有上级：建成一级
	if p := proposeCategory(g("13", "新加坡", "", ""), "新加坡", cats, "upabc"); p.Action != "create" || p.ParentID != 0 || p.ParentName != "" {
		t.Errorf("一级：%+v", p)
	}
	// 上游「独立服务器 / 香港」不并进本地「云服务器 / 香港」：上级对不上就新建（上级也新建）
	if p := proposeCategory(g("14", "香港", "3", "独立服务器"), "香港", cats, "upabc"); p.Action != "create" || p.ParentName != "独立服务器" {
		t.Errorf("同名但上级不同：%+v", p)
	}
	// 上游「云服务器 / 香港」并进本地「云服务器 / 香港」
	if p := proposeCategory(g("15", "香港", "1", "云服务器"), "香港", cats, "upabc"); p.Action != "existing" || p.CategoryID != 2 {
		t.Errorf("同名且上级对得上：%+v", p)
	}
	// 上游「物理机（上次建的一级）/ 香港」：上级按编码认出本地 #4，本地 #4 下没有香港 → 在 #4 下新建
	if p := proposeCategory(g("16", "香港", "9", "物理机房"), "香港", cats, "upabc"); p.Action != "create" || p.ParentID != 4 {
		t.Errorf("上级按编码、同名分类在别的上级下：%+v", p)
	}
}

func TestProposeKind(t *testing.T) {
	li := &batchLineInfo{builtinName: map[string]string{"vm": "云服务器", "dedicated": "物理服务器", "generic": "其他"}}
	if p := proposeKind("vm", li, "V10 上游"); p.Action != "create" || p.Name != "V10 上游·云服务器" || p.Mismatch {
		t.Errorf("没有资源类型时新建：%+v", p)
	}
	li.rts = []BatchResourceType{
		{ID: 5, Name: "V10 云", Status: 1, LineName: "云服务器", LineKind: "vm"},
		{ID: 6, Name: "停用的物理", Status: 2, LineName: "物理服务器", LineKind: "dedicated"},
	}
	if p := proposeKind("vm", li, "V10 上游"); p.Action != "existing" || p.ResourceTypeID != 5 || p.Mismatch {
		t.Errorf("对得上：%+v", p)
	}
	// 物理的只有停用的：给默认（第一个启用的），标对不上
	if p := proposeKind("dedicated", li, "V10 上游"); p.Action != "existing" || p.ResourceTypeID != 5 || !p.Mismatch || p.Hint == "" {
		t.Errorf("给默认：%+v", p)
	}
	// 自建线按页面样式比
	li.rts = append(li.rts, BatchResourceType{ID: 7, Name: "我的物理线", Status: 1, LineKey: "cl-1", LineName: "高防物理", LineKind: "dedicated"})
	if p := proposeKind("dedicated", li, "V10 上游"); p.ResourceTypeID != 7 || p.Mismatch || p.LineName != "高防物理" {
		t.Errorf("自建线：%+v", p)
	}
}

// ---- 带库的整条流程 ----

// fakeBatchUpstream 假上游：目录 + 每个商品的全貌（用 fakeCatalog 的形状，改 id / 名字 / 价）。
type fakeBatchUpstream struct {
	mu      sync.Mutex
	cat     plugin.UpstreamCatalog
	cpu2    map[string]string // 上游商品 id → 2 核月付差价
	broken  map[string]bool   // 报价不全
	paidImg map[string]bool   // 上游有付费镜像（渠道标「要手填」）
	fetches map[string]int
	gate    chan struct{} // 非 nil：读全貌先等它（模拟上游很慢）
}

func (f *fakeBatchUpstream) ListUpstreamCatalog(ctx context.Context) (*plugin.UpstreamCatalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.cat
	c.Groups = append([]plugin.UpstreamCatalogGroup{}, f.cat.Groups...)
	c.Items = append([]plugin.UpstreamCatalogItem{}, f.cat.Items...)
	return &c, nil
}

func (f *fakeBatchUpstream) UpstreamProductRef(params map[string]any) string {
	return strings.TrimSpace(fmt.Sprint(params["upstream_product_id"]))
}

func (f *fakeBatchUpstream) GetUpstreamProduct(ctx context.Context, params map[string]any) (*plugin.UpstreamProduct, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	id := fmt.Sprint(params["upstream_product_id"])
	f.mu.Lock()
	f.fetches[id]++
	cpu2, broken, paidImg := f.cpu2[id], f.broken[id], f.paidImg[id]
	f.mu.Unlock()
	if cpu2 == "" {
		cpu2 = "18.00"
	}
	up, _ := (&fakeCatalog{cpu2Month: cpu2}).GetUpstreamProduct(ctx, nil)
	up.ID, up.Name = id, "上游商品 "+id
	if broken {
		up.PriceErrors = []string{"年付 2 核算价超时"}
	}
	if paidImg {
		up.Specs = append(up.Specs, plugin.ProductSpec{Code: "image_id", Name: "镜像", Type: "select",
			Options: []plugin.ProductSpecOption{{Label: "CentOS 7", Value: "262"}, {Label: "Windows 2019", Value: "263"}}})
		up.Warnings = append(up.Warnings, "上游有付费镜像（Windows 2019），镜像加价需手填")
		up.MarkManualPrice("image_id", "上游有付费镜像（Windows 2019）")
	}
	return up, nil
}

type batchTestEnv struct {
	ts       int64
	plug     string
	fake     *fakeBatchUpstream
	rtID     int64 // 归在云服务器线的资源类型
	topID    int64 // 已有的一级分类「云服务器BI<ts>」
	ids      map[string]string
	products []int64
	extraRTs []int64
	cats     []int64
}

func (e *batchTestEnv) id(k string) string { return e.ids[k] }

func setupBatchTest(t *testing.T) (*batchTestEnv, context.Context) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	e := &batchTestEnv{ts: time.Now().UnixNano(), ids: map[string]string{}}
	e.plug = fmt.Sprintf("bitest%d", e.ts)
	for _, k := range []string{"u1", "u2", "u3", "u4", "u5", "u6"} {
		e.ids[k] = fmt.Sprintf("%s-%d", k, e.ts)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (code, name, provisioner_type, status, created_at, updated_at)
		VALUES ($1, 'BI 云服务器', $2, 1, NOW(), NOW()) RETURNING id`, "bi-rt-"+fmt.Sprint(e.ts), e.plug).Scan(&e.rtID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, created_at, updated_at)
		VALUES ($1, $2, 1, NOW(), NOW()) RETURNING id`, fmt.Sprintf("云服务器BI%d", e.ts), fmt.Sprintf("bi-top-%d", e.ts)).Scan(&e.topID); err != nil {
		t.Fatal(err)
	}
	e.cats = append(e.cats, e.topID)
	g := func(s string) string { return fmt.Sprintf("%s%d", s, e.ts) }
	e.fake = &fakeBatchUpstream{cpu2: map[string]string{}, broken: map[string]bool{e.id("u2"): true}, fetches: map[string]int{},
		paidImg: map[string]bool{e.id("u3"): true},
		cat: plugin.UpstreamCatalog{Currency: "CNY",
			Groups: []plugin.UpstreamCatalogGroup{
				{ID: g("10"), Name: g("香港CN2"), ParentID: "1", ParentName: g("云服务器BI")},
				{ID: g("20"), Name: g("十堰物理")},
				{ID: g("30"), Name: g("要失败的组")},
			},
			Items: []plugin.UpstreamCatalogItem{
				{ID: e.id("u1"), Name: "香港 A", GroupID: g("10"), Type: "mf_cloud", Kind: "vm", Params: map[string]string{"upstream_product_id": e.id("u1")}},
				{ID: e.id("u2"), Name: "香港 B（报价不全）", GroupID: g("10"), Type: "mf_cloud", Kind: "vm", Params: map[string]string{"upstream_product_id": e.id("u2")}},
				{ID: e.id("u3"), Name: "十堰物理机", GroupID: g("20"), Type: "mf_dcim", Kind: "dedicated", Params: map[string]string{"upstream_product_id": e.id("u3")}},
				{ID: e.id("u4"), Name: "通用产品", GroupID: g("10"), Type: "idcsmart_common", Kind: "generic", Unsupported: "通用产品不支持", Params: map[string]string{"upstream_product_id": e.id("u4")}},
				{ID: e.id("u5"), Name: "早就导过的", Type: "mf_cloud", Kind: "vm", Params: map[string]string{"upstream_product_id": e.id("u5")}},
				{ID: e.id("u6"), Name: "导入时失败", GroupID: g("30"), Type: "mf_cloud", Kind: "vm", Params: map[string]string{"upstream_product_id": e.id("u6")}},
			}}}
	old := resolveBatchSource
	resolveBatchSource = func(ctx context.Context, endpointID int64, pluginName string) (*batchSource, error) {
		return &batchSource{Plugin: e.plug, PluginTitle: "BI 上游", Title: "全局配置", Site: siteKey(e.plug, "", 0),
			src: e.fake, lister: e.fake}, nil
	}
	// u5 早就导过：本地已有一个商品指着它（自定价）
	p := &entity.Product{CategoryId: e.topID, ResourceTypeId: e.rtID, Name: "老商品", Code: fmt.Sprintf("bi-old-%d", e.ts),
		BillingTypes: map[string]any{"billing_type": 1}, SetupFee: "0", MinPurchaseQuantity: 1, MaxPurchaseQuantity: 999, Status: 1,
		ProvisionParams: map[string]any{"upstream_product_id": e.id("u5")}}
	if !Get().productRepo.Create(ctx, p) {
		t.Fatal("seed product")
	}
	e.products = append(e.products, p.Id)
	t.Cleanup(func() {
		resolveBatchSource = old
		e.purge(ctx)
	})
	return e, ctx
}

func (e *batchTestEnv) purge(ctx context.Context) {
	pool := globals.DB.Pool
	var ids []int64
	rows, err := pool.Query(ctx, `SELECT p.id FROM products p JOIN cloud_resource_types rt ON rt.id = p.resource_type_id WHERE rt.provisioner_type = $1`, e.plug)
	if err == nil {
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	for _, id := range ids {
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_rules WHERE product_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
	}
	prefix := batchCodePrefix(siteKey(e.plug, "", 0))
	_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE code LIKE $1 AND parent_id IS NOT NULL`, prefix+"-%")
	_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE code LIKE $1`, prefix+"-%")
	_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = ANY($1)`, e.cats)
	_, _ = pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key IN (SELECT 'rt-' || id FROM cloud_resource_types WHERE provisioner_type = $1)`, e.plug)
	_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE provisioner_type = $1`, e.plug)
}

func waitBatchJob(t *testing.T, id string) *BatchJob {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		j, err := GetBatchJob(id)
		if err != nil {
			t.Fatal(err)
		}
		if j.Status != "running" {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("任务 %s 20 秒没跑完：%+v", id, j)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// writeSample 设了 BI_SAMPLE_DIR 时把接口出参存成 JSON 样例（给前端对字段用）。
func writeSample(t *testing.T, name string, v any) {
	dir := os.Getenv("BI_SAMPLE_DIR")
	if dir == "" {
		return
	}
	// 信封就用接口回包的那个结构体（utils.ApiResult）和成功码常量，message 是 zh.json 里 60100 的文案
	b, err := json.MarshalIndent(utils.ApiResult{Code: code.ProductSuccess, Success: true, Message: "操作成功", Data: v}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func jobItem(j *BatchJob, upstreamID string) *BatchPlanItem {
	for i := range j.Items {
		if j.Items[i].UpstreamID == upstreamID {
			return &j.Items[i]
		}
	}
	return nil
}

func TestBatchImport_EndToEnd(t *testing.T) {
	e, ctx := setupBatchTest(t)
	pool := globals.DB.Pool

	// 目录：已导入、不支持、分组建议
	cat, err := GetBatchCatalog(ctx, 0, e.plug, true)
	if err != nil {
		t.Fatal(err)
	}
	writeSample(t, "catalog.json", cat)
	if len(cat.Items) != 6 || len(cat.Groups) != 4 { // 三个分组 + 未分组
		t.Fatalf("目录：%d 个商品 %d 个分组", len(cat.Items), len(cat.Groups))
	}
	var u5 *BatchCatalogItem
	for i := range cat.Items {
		if cat.Items[i].ID == e.id("u5") {
			u5 = &cat.Items[i]
		}
	}
	if u5 == nil || len(u5.Imported) != 1 || u5.Imported[0].Mode != "custom" || u5.GroupID != batchUngroupedID {
		t.Fatalf("u5 应标已导入、归未分组：%+v", u5)
	}
	hk := cat.Groups[0]
	if hk.Category.Action != "create" || hk.Category.ParentID != e.topID || hk.Count != 3 || hk.Unsupported != 1 {
		t.Errorf("香港组：建议在已有一级分类下新建，%+v", hk)
	}
	if last := cat.Groups[3]; last.ID != batchUngroupedID || last.Name != "上游商品" || last.Imported != 1 {
		t.Errorf("未分组：%+v", last)
	}
	kinds := map[string]BatchKindPlan{}
	for _, k := range cat.Kinds {
		kinds[k.Kind] = k
	}
	if kinds["vm"].ResourceTypeID != e.rtID || kinds["vm"].Mismatch || !kinds["dedicated"].Mismatch || kinds["dedicated"].ResourceTypeID != e.rtID {
		t.Errorf("资源类型建议：%+v", cat.Kinds)
	}

	// 预览：物理机改成新建资源类型；u1 勾两次只算一次
	req := &BatchImportReq{Plugin: e.plug,
		Items:         []BatchItemReq{{ID: e.id("u1")}, {ID: e.id("u1")}, {ID: e.id("u2")}, {ID: e.id("u3"), Name: "十堰 E5"}, {ID: e.id("u4")}, {ID: e.id("u5")}, {ID: e.id("u6")}},
		ResourceTypes: map[string]BatchKindReq{"dedicated": {Action: "create"}},
		Markup:        map[string]any{"type": "percent", "value": "50"},
	}
	pv, err := StartBatchPreview(ctx, req, 1)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Total != 6 || pv.Settings.Status != 2 || pv.Settings.OnExisting != "skip" {
		t.Fatalf("预览任务：%+v", pv)
	}
	pv = waitBatchJob(t, pv.ID)
	if pv.Status != "done" || pv.ValidUntil == "" {
		t.Fatalf("预览状态：%+v", pv)
	}
	writeSample(t, "preview-job.json", pv)
	want := map[string]string{"u1": "create", "u2": "failed", "u3": "create", "u4": "unsupported", "u5": "skip", "u6": "create"}
	for k, a := range want {
		if it := jobItem(pv, e.id(k)); it == nil || it.Action != a {
			t.Errorf("%s 预览应是 %s：%+v", k, a, it)
		}
	}
	u1 := jobItem(pv, e.id("u1"))
	if len(u1.Cycles) != 2 || u1.Cycles[0].Price != "54.15" || u1.Cycles[0].UpstreamPrice != "36.10" || u1.Specs != 5 {
		t.Errorf("u1 预览价：%+v", u1)
	}
	if u2 := jobItem(pv, e.id("u2")); !strings.Contains(u2.Reason, "报价没有拿全") {
		t.Errorf("u2 原因：%q", u2.Reason)
	}
	if u3 := jobItem(pv, e.id("u3")); u3.Name != "十堰 E5" || u3.KindName != "物理服务器" {
		t.Errorf("u3 改名 / 种类：%+v", u3)
	}
	// 要手填价格：结构化标记（不靠提示文字里的「手填」）
	if u3 := jobItem(pv, e.id("u3")); !u3.NeedsManualPrice || len(u3.ManualPrices) != 1 || u3.ManualPrices[0].SpecCode != "image_id" ||
		u3.ManualPrices[0].Reason != "上游有付费镜像（Windows 2019）" || len(u3.ManualPrices[0].Cycles) != 0 {
		t.Errorf("u3 应标付费镜像要手填：%+v", u3)
	}
	if u1.NeedsManualPrice || len(u1.ManualPrices) != 0 {
		t.Errorf("u1 价格齐全，不该标要手填：%+v", u1)
	}
	if pv.Summary["create"] != 3 || pv.Summary["categories_to_create"] != 3 || pv.Summary["resource_types_to_create"] != 1 {
		t.Errorf("预览汇总：%+v", pv.Summary)
	}
	if e.fake.fetches[e.id("u4")] != 0 || e.fake.fetches[e.id("u5")] != 0 {
		t.Errorf("不支持的、跳过的不该读上游：%v", e.fake.fetches)
	}

	// u6 的全貌在预览之后「变坏」（币种没有汇率）：导入时它失败，它那组新建的分类要删掉
	j := batchJobs.get(pv.ID)
	for i, it := range pv.Items {
		if it.UpstreamID == e.id("u6") {
			bad := *j.ups[i]
			bad.Currency = "ZZZ"
			j.ups[i] = &bad
		}
	}
	fetchesBefore := e.fake.fetches[e.id("u1")]

	im, err := StartBatchImport(ctx, pv.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	again, err := StartBatchImport(ctx, pv.ID, 1)
	if err != nil || again.ID != im.ID {
		t.Fatalf("重复点导入应回同一个任务：%v %v", again, err)
	}
	im = waitBatchJob(t, im.ID)
	if im.Status != "done" {
		t.Fatalf("导入状态：%+v", im)
	}
	if e.fake.fetches[e.id("u1")] != fetchesBefore {
		t.Error("导入应该用预览读到的全貌，不再读上游价")
	}
	writeSample(t, "import-job.json", im)
	wantIm := map[string]string{"u1": "created", "u2": "skipped", "u3": "created", "u4": "skipped", "u5": "skipped", "u6": "failed"}
	for k, a := range wantIm {
		if it := jobItem(im, e.id(k)); it == nil || it.Action != a {
			t.Errorf("%s 导入应是 %s：%+v", k, a, it)
		}
	}
	if im.Summary["created"] != 2 || im.Summary["failed"] != 1 || im.Summary["skipped"] != 3 {
		t.Errorf("导入汇总：%+v", im.Summary)
	}
	if len(im.RemovedEmpty) != 1 || !strings.Contains(im.RemovedEmpty[0].Name, "要失败的组") {
		t.Errorf("u6 那组新建的空分类应删掉：%+v", im.RemovedEmpty)
	}

	// u1：在已有一级分类下新建的「香港CN2」，下架，跟随上游，加价规则是这一批的，来源记了批次
	r1 := jobItem(im, e.id("u1"))
	prod := Get().productRepo.FindByID(ctx, r1.ProductID)
	if prod == nil || prod.Status != 2 || prod.ResourceTypeId != e.rtID || prod.Name != "香港 A" {
		t.Fatalf("u1 商品：%+v", prod)
	}
	var catName, catCode string
	var catParent int64
	if err := pool.QueryRow(ctx, `SELECT name, code, COALESCE(parent_id,0) FROM product_categories WHERE id = $1`, prod.CategoryId).Scan(&catName, &catCode, &catParent); err != nil {
		t.Fatal(err)
	}
	prefix := batchCodePrefix(siteKey(e.plug, "", 0))
	if catName != fmt.Sprintf("香港CN2%d", e.ts) || catParent != e.topID || catCode != prefix+"-g10"+fmt.Sprint(e.ts) {
		t.Errorf("u1 分类：%s %s %d", catName, catCode, catParent)
	}
	st, ok := loadFollowState(prod)
	if !ok || st.Mode != "follow" || st.Markup.Type != "percent" || st.Markup.Value != "50" {
		t.Errorf("u1 跟随状态：%+v", st)
	}
	if params := productParams(prod); fmt.Sprint(params["upstream_product_id"]) != e.id("u1") {
		t.Errorf("u1 开通参数：%v", params)
	}
	var batch string
	_ = pool.QueryRow(ctx, `SELECT COALESCE(extra->'upstream_import'->>'batch','') FROM products WHERE id = $1`, prod.Id).Scan(&batch)
	if batch != im.ID {
		t.Errorf("来源批次：%q", batch)
	}
	var base string
	_ = pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly'`, prod.Id).Scan(&base)
	if base != "54.15" {
		t.Errorf("u1 月付基础价：%q", base)
	}

	// u3：新建的资源类型，归到物理服务器线；新建的一级分类
	r3 := jobItem(im, e.id("u3"))
	if !r3.NeedsManualPrice || len(r3.ManualPrices) != 1 {
		t.Errorf("导入结果里也要带着要手填的规格（结果页给「去计价页」）：%+v", r3)
	}
	if r3.ResourceTypeID == 0 || r3.ResourceTypeID == e.rtID || len(im.CreatedResourceTypes) != 1 {
		t.Fatalf("u3 资源类型：%+v / %+v", r3, im.CreatedResourceTypes)
	}
	var lineKind string
	_ = pool.QueryRow(ctx, `SELECT kind FROM product_line_settings WHERE line_key = $1`, fmt.Sprintf("rt-%d", r3.ResourceTypeID)).Scan(&lineKind)
	if lineKind != "dedicated" {
		t.Errorf("新建的资源类型应归到物理服务器线：%q", lineKind)
	}
	var p3Name string
	_ = pool.QueryRow(ctx, `SELECT name FROM products WHERE id = $1`, r3.ProductID).Scan(&p3Name)
	if p3Name != "十堰 E5" {
		t.Errorf("u3 改名：%q", p3Name)
	}

	// 再拉目录：u1、u3 已导入；香港组的分类建议变成「上次建的」
	cat, err = GetBatchCatalog(ctx, 0, e.plug, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range cat.Items {
		if (it.ID == e.id("u1") || it.ID == e.id("u3")) && len(it.Imported) != 1 {
			t.Errorf("%s 应标已导入：%+v", it.ID, it.Imported)
		}
	}
	if cat.Groups[0].Category.Action != "existing" || cat.Groups[0].Category.CategoryID != prod.CategoryId {
		t.Errorf("再导同一组应建议用上次建的分类：%+v", cat.Groups[0].Category)
	}

	// 再预览一遍（默认跳过）：不会建出第二个
	pv2, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	pv2 = waitBatchJob(t, pv2.ID)
	if it := jobItem(pv2, e.id("u1")); it.Action != "skip" || len(it.Existing) != 1 {
		t.Errorf("已导入的应跳过：%+v", it)
	}
	if _, err := StartBatchImport(ctx, pv2.ID, 1); err == nil || !strings.Contains(err.Error(), "没有要新建或更新") {
		t.Errorf("全是跳过的预览不该能导入：%v", err)
	}

	// 上游调价 + 选「更新价格和规格」并换加价规则：u1 按新价、新规则重算
	e.fake.mu.Lock()
	e.fake.cpu2[e.id("u1")] = "20.00"
	e.fake.mu.Unlock()
	catalogCache.Range(func(k, _ any) bool { // 预览用的是 10 分钟缓存，模拟缓存过期
		if strings.Contains(k.(string), e.id("u1")) {
			catalogCache.Delete(k)
		}
		return true
	})
	pv3, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}}, OnExisting: "update",
		UpdateMarkup: true, Markup: map[string]any{"type": "fixed", "value": "10"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	pv3 = waitBatchJob(t, pv3.ID)
	it3 := jobItem(pv3, e.id("u1"))
	if it3.Action != "update" || len(it3.Updates) != 1 || it3.Updates[0].Changes <= 0 || it3.Updates[0].Mode != "follow" {
		t.Fatalf("更新预览：%+v", it3)
	}
	im3, err := StartBatchImport(ctx, pv3.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	im3 = waitBatchJob(t, im3.ID)
	writeSample(t, "update-preview-job.json", pv3)
	writeSample(t, "update-import-job.json", im3)
	if r := jobItem(im3, e.id("u1")); r.Action != "updated" || !r.Updates[0].OK {
		t.Fatalf("更新结果：%+v", r)
	}
	prod = Get().productRepo.FindByID(ctx, r1.ProductID)
	if st, _ := loadFollowState(prod); st.Markup.Type != "fixed" || st.Markup.Value != "10" {
		t.Errorf("加价规则应换成这次的：%+v", st.Markup)
	}
	_ = pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly'`, prod.Id).Scan(&base)
	if base != "46.10" { // 36.10 + 10
		t.Errorf("更新后月付基础价：%q", base)
	}
	var cpu2 string
	_ = pool.QueryRow(ctx, `SELECT pt.flat_fee::text FROM pricing_tiers pt JOIN pricing_items pi ON pi.id = pt.pricing_item_id
		JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pp.billing_cycle = 'monthly' AND pi.spec_code = 'cpu' AND pt.tier_start = 2`, prod.Id).Scan(&cpu2)
	if cpu2 != "20.00" { // 固定加价不加在差价上
		t.Errorf("更新后 2 核差价：%q", cpu2)
	}
	var cnt int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM products WHERE deleted_at IS NULL AND provision_params->>'upstream_product_id' = $1`, e.id("u1")).Scan(&cnt)
	if cnt != 1 {
		t.Errorf("u1 只能有一个本地商品，现在 %d 个", cnt)
	}
}

// 入参核对：认不出的东西当场报错，不起任务。
func TestBatchImport_Validate(t *testing.T) {
	e, ctx := setupBatchTest(t)
	cases := []struct {
		name string
		req  BatchImportReq
		want string
	}{
		{"没勾", BatchImportReq{Plugin: e.plug}, "没有勾选"},
		{"目录里没有", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: "nope"}}}, "找不到这些商品：nope"},
		{"状态", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}}, Status: 9}, "导入后的状态"},
		{"已导入处理", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}}, OnExisting: "overwrite"}, "skip"},
		{"加价", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}}, Markup: map[string]any{"type": "percent", "value": "-5"}}, "负数"},
		{"种类", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1"), Kind: "phone"}}}, "不认识"},
		{"名称太长", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1"), Name: strings.Repeat("长", 129)}}}, "超过 128 个字"},
		{"分类不存在", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}},
			Groups: map[string]BatchGroupReq{fmt.Sprintf("10%d", e.ts): {Action: "existing", CategoryID: -1}}}, "不存在"},
		{"别的渠道的资源类型", BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}},
			ResourceTypes: map[string]BatchKindReq{"vm": {Action: "existing", ResourceTypeID: -3}}}, "不是这个渠道"},
	}
	for _, c := range cases {
		_, err := StartBatchPreview(ctx, &c.req, 1)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s：应报含「%s」的错，实际 %v", c.name, c.want, err)
		}
	}
	// 上级分类只能是一级分类
	var child int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO product_categories (parent_id, name, code, status, created_at, updated_at)
		VALUES ($1, 'BI 子分类', $2, 1, NOW(), NOW()) RETURNING id`, e.topID, fmt.Sprintf("bi-child-%d", e.ts)).Scan(&child); err != nil {
		t.Fatal(err)
	}
	e.cats = append([]int64{child}, e.cats...)
	_, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}},
		Groups: map[string]BatchGroupReq{fmt.Sprintf("10%d", e.ts): {Action: "create", ParentID: child}}}, 1)
	if err == nil || !strings.Contains(err.Error(), "不是一级分类") {
		t.Errorf("挂到二级分类下应报错：%v", err)
	}
	if _, err := StartBatchImport(ctx, "bp-nope", 1); err == nil || !strings.Contains(err.Error(), "重新预览") {
		t.Errorf("没有的预览：%v", err)
	}
}

// 同一个上游再提交预览：上一次还在跑的被取消，取消的预览不能导入；没跑完的预览也不能导入。
func TestBatchImport_PreviewSuperseded(t *testing.T) {
	e, ctx := setupBatchTest(t)
	e.fake.gate = make(chan struct{})
	first, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}, {ID: e.id("u3")}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartBatchImport(ctx, first.ID, 1); err == nil || !strings.Contains(err.Error(), "还没跑完") {
		t.Errorf("预览没跑完不能导入：%v", err)
	}
	second, err := StartBatchPreview(ctx, &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if j := waitBatchJob(t, first.ID); j.Status != "canceled" {
		t.Errorf("上一次预览应被取消：%s", j.Status)
	}
	if _, err := StartBatchImport(ctx, first.ID, 1); err == nil || !strings.Contains(err.Error(), "取代") {
		t.Errorf("取消的预览不能导入：%v", err)
	}
	close(e.fake.gate)
	if j := waitBatchJob(t, second.ID); j.Status != "done" || j.Items[0].Action != "create" {
		t.Errorf("新的预览应正常跑完：%+v", j)
	}
}
