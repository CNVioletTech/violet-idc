package product_service

// 渠道插件改了规格 / 价格口径之后，旧口径同步出来的商品要「同步上游」一次才对。
//
// 例：mofang_finance 1.0.3 起，老财务的数量型配置项（IP 数量、数据盘…）从「下拉选子项 id」
// 改成「按数量」，整机价也补上了默认量的价。升级前同步的商品还是旧规格：下单把子项 id（87529）
// 当数量发给上游，按 id 分档的价也对不上。
//
// 后台商品列表据此挂一条提示「有 N 个老财务商品需要重新同步」+「一键同步」（逐个走正常的同步上游），
// 另外把这些商品下规格快照里还存着旧取值（超出新范围 / 正是旧的子项 id）的实例与待支付订单列出来，
// 交给运营人工处理——只列不改：实例的价格、上游主机的配置都是按旧值成交的，自动改写比留着更危险。
// 启动时不自动同步：要打上游、会改价，得运营看着点。
//
// 「上次同步时的插件版本」记在商品 extra 里：跟随上游的在 upstream_follow.plugin_version，
// 自定价（只用「同步上游规格」）的在 upstream_specs_sync.plugin_version。升级前同步的商品没有
// 这个字段，按「旧版本」算——不用另跑迁移去标记。

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// resyncRequiredSince 渠道插件 → 从这个版本起，更早版本同步出来的商品必须重新同步一次。
var resyncRequiredSince = map[string]string{
	"mofang_finance": "1.0.3", // 数量型配置项按数量下单 / 计价，整机价含默认量
}

// customResyncRequiredSince 同上，自定价（只用「同步上游规格」）的商品；没列的渠道与跟随上游同。
// mofang_finance 1.0.3 给自定价商品写的档位价是相对默认配置的差价，基础价却还是运营定的不含默认配置的价
// （默认 1 个 IP 的钱没人收）；上游报价不全时还会留下按子项 id 分档的旧价。1.0.4 起按绝对价写、
// 写不全就不保存——1.0.3 同步过的自定价商品要再同步一次。跟随上游的基础价就是整机价，不受影响。
var customResyncRequiredSince = map[string]string{
	"mofang_finance": "1.0.4",
}

const (
	specSyncExtraKey     = "upstream_specs_sync"    // 自定价商品上次「同步上游规格」的插件版本
	legacyValuesExtraKey = "upstream_legacy_values" // 规格改成数量型前的旧取值（code → 值列表）
)

// PendingResyncProduct 一个需要重新同步的商品。
type PendingResyncProduct struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Provisioner string `json:"provisioner"`
	// Mode follow = 跟随上游（可一键同步）；custom = 自定价，要运营打开商品点「同步上游规格」
	Mode            string `json:"mode"`
	SyncedVersion   string `json:"synced_version"` // 上次同步时的插件版本；升级前同步的为空
	SyncedAt        string `json:"synced_at,omitempty"`
	RequiredVersion string `json:"required_version"`
}

// LegacySpecIssue 规格快照里一处对不上新规格的取值。
type LegacySpecIssue struct {
	SpecCode string `json:"spec_code"`
	SpecName string `json:"spec_name"`
	Value    string `json:"value"`
	Expect   string `json:"expect"` // 「1–256个」
}

// LegacyInstance 规格快照还是旧取值的实例。
type LegacyInstance struct {
	ID          int64             `json:"id"`
	TenantID    int64             `json:"tenant_id"`
	ProductID   int64             `json:"product_id"`
	ProductName string            `json:"product_name"`
	Name        string            `json:"name"`
	Status      int16             `json:"status"`
	Issues      []LegacySpecIssue `json:"issues"`
}

// LegacyOrder 规格快照还是旧取值的待支付订单（一条订单项一行）。
type LegacyOrder struct {
	OrderID     int64             `json:"order_id"`
	OrderNo     string            `json:"order_no"`
	ItemID      int64             `json:"item_id"`
	TenantID    int64             `json:"tenant_id"`
	ProductID   int64             `json:"product_id"`
	ProductName string            `json:"product_name"`
	Issues      []LegacySpecIssue `json:"issues"`
}

// PendingResyncReport 后台商品列表那条提示要的全部东西。
type PendingResyncReport struct {
	Products       []PendingResyncProduct `json:"products"`        // 跟随上游，一键同步
	CustomProducts []PendingResyncProduct `json:"custom_products"` // 自定价，逐个点「同步上游规格」
	Instances      []LegacyInstance       `json:"instances"`
	Orders         []LegacyOrder          `json:"orders"`
}

// ResyncRunResult 一键同步里一个商品的结果。
type ResyncRunResult struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Changes  int      `json:"changes"` // 价格变化条数
	Specs    int      `json:"specs"`
	Warnings []string `json:"warnings,omitempty"`
}

// ListPendingUpstreamResync 需要重新同步的商品 + 快照里还是旧取值的实例 / 订单。
func ListPendingUpstreamResync(ctx context.Context) (*PendingResyncReport, error) {
	out := &PendingResyncReport{Products: []PendingResyncProduct{}, CustomProducts: []PendingResyncProduct{},
		Instances: []LegacyInstance{}, Orders: []LegacyOrder{}}
	provs := make([]string, 0, len(resyncRequiredSince))
	for k := range resyncRequiredSince {
		provs = append(provs, k)
	}
	pool := globals.DB.Pool
	rows, err := pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.code,''), rt.provisioner_type,
		       COALESCE(p.extra::text,'{}'), COALESCE(p.provision_params->>'spec_map','')
		  FROM products p JOIN cloud_resource_types rt ON rt.id = p.resource_type_id
		 WHERE p.deleted_at IS NULL AND rt.provisioner_type = ANY($1)
		 ORDER BY p.id`, provs)
	if err != nil {
		return nil, err
	}
	productNames := map[int64]string{} // 这些渠道下的全部商品（扫实例 / 订单用）
	legacy := map[int64]map[string]map[string]bool{}
	fromUpstream := map[int64]bool{} // 规格是从上游同步来的（下拉项的取值也按上游走）
	for rows.Next() {
		var (
			id                          int64
			name, code, prov, extraJSON string
			specMap                     string
		)
		if err := rows.Scan(&id, &name, &code, &prov, &extraJSON, &specMap); err != nil {
			rows.Close()
			return nil, err
		}
		productNames[id] = name
		var extra map[string]any
		_ = sonic.UnmarshalString(extraJSON, &extra)
		legacy[id] = parseLegacyValues(extra[legacyValuesExtraKey])
		need := resyncRequiredSince[prov]
		item := PendingResyncProduct{ID: id, Name: name, Code: code, Provisioner: prov, RequiredVersion: need}
		if st := followStateFromExtra(extra); st != nil && st.Mode == "follow" {
			fromUpstream[id] = true
			if versionLess(st.PluginVersion, need) {
				item.Mode, item.SyncedVersion, item.SyncedAt = "follow", st.PluginVersion, st.SyncedAt
				out.Products = append(out.Products, item)
			}
			continue
		}
		// 自定价：只有从上游同步过规格的才受影响
		if !specMapFromUpstream(specMap) {
			continue
		}
		fromUpstream[id] = true
		ver, at := specSyncVersion(extra), ""
		if m, ok := extra[specSyncExtraKey].(map[string]any); ok {
			at = strings.TrimSpace(plugin.FmtAny(m["synced_at"]))
		}
		if c := customResyncRequiredSince[prov]; c != "" {
			need = c
		}
		if versionLess(ver, need) {
			item.Mode, item.SyncedVersion, item.SyncedAt, item.RequiredVersion = "custom", ver, at, need
			out.CustomProducts = append(out.CustomProducts, item)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(productNames) == 0 {
		return out, nil
	}
	if err := scanLegacySnapshots(ctx, productNames, legacy, fromUpstream, out); err != nil {
		return nil, err
	}
	return out, nil
}

// qtySpec 一个数量型规格的现行范围。
type qtySpec struct {
	code, name, unit string
	min, max         *float64
}

func (q qtySpec) expect() string {
	switch {
	case q.min != nil && q.max != nil:
		return fmtFloat(*q.min) + "–" + fmtFloat(*q.max) + q.unit
	case q.min != nil:
		return "≥" + fmtFloat(*q.min) + q.unit
	case q.max != nil:
		return "≤" + fmtFloat(*q.max) + q.unit
	}
	return "数量"
}

// check 快照里这个值对不对得上：不是数、超出范围，或正是改成数量型前的旧取值（子项 id）。
func (q qtySpec) check(v any, legacy map[string]bool) (string, bool) {
	s := strings.TrimSpace(plugin.FmtAny(v))
	if s == "" {
		return s, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || (q.min != nil && f < *q.min) || (q.max != nil && f > *q.max) {
		return s, false
	}
	if legacy[s] {
		return s, false
	}
	return s, true
}

// selSpec 一个下拉规格的现行选项。
type selSpec struct {
	code, name string
	values     map[string]bool
	labels     []string
}

func (s selSpec) expect() string {
	if len(s.labels) > 0 && len(s.labels) <= 6 {
		return strings.Join(s.labels, " / ")
	}
	return "现行选项之一"
}

// scanLegacySnapshots 扫这些商品下未终止的实例与待支付订单的规格快照。
// 看现行是数量型的规格（同步完才知道哪些项改成了数量，同步前这里扫不出东西），以及从上游同步来的
// 下拉规格里取值已经不在选项里的（老财务是否型从子项 id 改成 0/1、区域从子项 id 改成 area id）：
// 开通 / 变配时插件能把这两种旧值翻译过去，但续费、升配算价按快照里的旧值对不上计价项。
func scanLegacySnapshots(ctx context.Context, productNames map[int64]string, legacy map[int64]map[string]map[string]bool,
	fromUpstream map[int64]bool, out *PendingResyncReport) error {
	pool := globals.DB.Pool
	ids := make([]int64, 0, len(productNames))
	for id := range productNames {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	rows, err := pool.Query(ctx, `
		SELECT product_id, code, name, COALESCE(unit,''), min_value::text, max_value::text
		  FROM spec_templates
		 WHERE product_id = ANY($1) AND deleted_at IS NULL AND status = 1
		   AND COALESCE(input_type,'') IN ('number','slider','input')
		 ORDER BY product_id, sort_order, id`, ids)
	if err != nil {
		return err
	}
	qty := map[int64][]qtySpec{}
	for rows.Next() {
		var pid int64
		var q qtySpec
		var minV, maxV *string
		if err := rows.Scan(&pid, &q.code, &q.name, &q.unit, &minV, &maxV); err != nil {
			rows.Close()
			return err
		}
		q.min, q.max = parseFloatPtr(minV), parseFloatPtr(maxV)
		qty[pid] = append(qty[pid], q)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	upIDs := make([]int64, 0, len(fromUpstream))
	for _, id := range ids {
		if fromUpstream[id] {
			upIDs = append(upIDs, id)
		}
	}
	sel := map[int64][]selSpec{}
	if len(upIDs) > 0 {
		srows, err := pool.Query(ctx, `
			SELECT t.product_id, t.code, t.name, COALESCE(o.value,''), COALESCE(o.label,'')
			  FROM spec_templates t JOIN spec_options o ON o.template_id = t.id
			 WHERE t.product_id = ANY($1) AND t.deleted_at IS NULL AND t.status = 1
			   AND COALESCE(t.input_type,'') = 'select'
			 ORDER BY t.product_id, t.sort_order, t.id, o.sort_order, o.id`, upIDs)
		if err != nil {
			return err
		}
		for srows.Next() {
			var pid int64
			var code, name, value, label string
			if err := srows.Scan(&pid, &code, &name, &value, &label); err != nil {
				srows.Close()
				return err
			}
			list := sel[pid]
			if n := len(list); n == 0 || list[n-1].code != code {
				list = append(list, selSpec{code: code, name: name, values: map[string]bool{}})
			}
			last := &list[len(list)-1]
			last.values[strings.TrimSpace(value)] = true
			last.labels = append(last.labels, label)
			sel[pid] = list
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return err
		}
	}
	if len(qty) == 0 && len(sel) == 0 {
		return nil
	}
	scanIDs := make([]int64, 0, len(qty)+len(sel))
	for _, id := range ids {
		if len(qty[id]) > 0 || len(sel[id]) > 0 {
			scanIDs = append(scanIDs, id)
		}
	}
	issuesOf := func(pid int64, specsJSON string) []LegacySpecIssue {
		var specs map[string]any
		if sonic.UnmarshalString(specsJSON, &specs) != nil || len(specs) == 0 {
			return nil
		}
		var issues []LegacySpecIssue
		for _, q := range qty[pid] {
			v, ok := specs[q.code]
			if !ok {
				continue
			}
			if s, good := q.check(v, legacy[pid][q.code]); !good {
				issues = append(issues, LegacySpecIssue{SpecCode: q.code, SpecName: q.name, Value: s, Expect: q.expect()})
			}
		}
		for _, sp := range sel[pid] {
			v, ok := specs[sp.code]
			if !ok {
				continue
			}
			if s := strings.TrimSpace(plugin.FmtAny(v)); s != "" && !sp.values[s] {
				issues = append(issues, LegacySpecIssue{SpecCode: sp.code, SpecName: sp.name, Value: s, Expect: sp.expect()})
			}
		}
		return issues
	}

	irows, err := pool.Query(ctx, `
		SELECT id, tenant_id, product_id, name, status, COALESCE(specs::text,'{}')
		  FROM service_instances
		 WHERE product_id = ANY($1) AND deleted_at IS NULL AND status <> 4
		 ORDER BY id`, scanIDs)
	if err != nil {
		return err
	}
	for irows.Next() {
		var it LegacyInstance
		var specsJSON string
		if err := irows.Scan(&it.ID, &it.TenantID, &it.ProductID, &it.Name, &it.Status, &specsJSON); err != nil {
			irows.Close()
			return err
		}
		if it.Issues = issuesOf(it.ProductID, specsJSON); len(it.Issues) > 0 {
			it.ProductName = productNames[it.ProductID]
			out.Instances = append(out.Instances, it)
		}
	}
	irows.Close()
	if err := irows.Err(); err != nil {
		return err
	}

	orows, err := pool.Query(ctx, `
		SELECT o.id, o.order_no, o.tenant_id, oi.id, oi.product_id, COALESCE(oi.specs_snapshot::text,'{}')
		  FROM order_items oi JOIN orders o ON o.id = oi.order_id
		 WHERE oi.product_id = ANY($1) AND o.status = 0 AND o.cancelled_at IS NULL
		   AND (o.expires_at IS NULL OR o.expires_at > NOW())
		 ORDER BY o.id, oi.id`, scanIDs)
	if err != nil {
		return err
	}
	defer orows.Close()
	for orows.Next() {
		var it LegacyOrder
		var specsJSON string
		if err := orows.Scan(&it.OrderID, &it.OrderNo, &it.TenantID, &it.ItemID, &it.ProductID, &specsJSON); err != nil {
			return err
		}
		if it.Issues = issuesOf(it.ProductID, specsJSON); len(it.Issues) > 0 {
			it.ProductName = productNames[it.ProductID]
			out.Orders = append(out.Orders, it)
		}
	}
	return orows.Err()
}

// RunPendingUpstreamResync 「一键同步」：对需要重新同步的跟随上游商品逐个走正常的同步上游（apply）。
// ids 为空 = 全部；给了只同步其中仍在待同步列表里的。逐个串行：每个都要打上游，别把上游打限流。
// 单个失败不影响其它，结果逐个回给运营看。
func RunPendingUpstreamResync(ctx context.Context, ids []int64) ([]ResyncRunResult, error) {
	rep, err := ListPendingUpstreamResync(ctx)
	if err != nil {
		return nil, err
	}
	want := map[int64]bool{}
	for _, id := range ids {
		want[id] = true
	}
	results := []ResyncRunResult{}
	for _, p := range rep.Products {
		if len(want) > 0 && !want[p.ID] {
			continue
		}
		r := ResyncRunResult{ID: p.ID, Name: p.Name}
		rs, err := ResyncUpstreamProduct(ctx, p.ID, true)
		if err != nil {
			r.Error = err.Error()
			hlog.CtxWarnf(ctx, "pending upstream resync: product %d failed: %v", p.ID, err)
		} else {
			r.OK, r.Changes, r.Specs, r.Warnings = true, len(rs.Changes), rs.Specs, rs.Warnings
		}
		results = append(results, r)
	}
	return results, nil
}

// recordLegacySpecValues 规格从「下拉」改成「数量」前，把旧下拉的取值（老财务的子项 id）记进
// products.extra.upstream_legacy_values：实例 / 待支付订单里还存着这些值，后台据此列出来人工处理。
// 只增不删，多次同步取并集。返回这次从下拉改成数量的规格 code。
func recordLegacySpecValues(ctx context.Context, tx pgx.Tx, productID int64, specs []plugin.ProductSpec) (map[string]bool, error) {
	var codes []string
	for _, sp := range specs {
		if sp.Type == "number" && strings.TrimSpace(sp.Code) != "" {
			codes = append(codes, sp.Code)
		}
	}
	if len(codes) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT t.code, o.value FROM spec_templates t JOIN spec_options o ON o.template_id = t.id
		 WHERE t.product_id = $1 AND t.deleted_at IS NULL AND t.code = ANY($2) AND COALESCE(t.input_type,'') = 'select'`,
		productID, codes)
	if err != nil {
		return nil, err
	}
	found := map[string][]string{}
	for rows.Next() {
		var code, v string
		if err := rows.Scan(&code, &v); err != nil {
			rows.Close()
			return nil, err
		}
		if v = strings.TrimSpace(v); v != "" {
			found[code] = append(found[code], v)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, nil
	}
	var raw string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(extra->'`+legacyValuesExtraKey+`','{}')::text FROM products WHERE id = $1`, productID).Scan(&raw); err != nil {
		return nil, err
	}
	var cur map[string]any
	_ = sonic.UnmarshalString(raw, &cur)
	merged := map[string][]string{}
	for code, set := range parseLegacyValues(cur) {
		for v := range set {
			merged[code] = append(merged[code], v)
		}
	}
	for code, vs := range found {
		merged[code] = append(merged[code], vs...)
	}
	for code, vs := range merged {
		merged[code] = uniqueStrings(vs)
		sort.Strings(merged[code])
	}
	b, _ := sonic.Marshal(map[string]any{legacyValuesExtraKey: merged})
	if _, err := tx.Exec(ctx, `UPDATE products SET extra = COALESCE(extra,'{}'::jsonb) || $2::jsonb, updated_at = NOW() WHERE id = $1`,
		productID, string(b)); err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	for code := range found {
		changed[code] = true
	}
	return changed, nil
}

// specMapFromUpstream 开通参数里的 spec_map 是不是「同步上游规格」写的：同步写的是
// 「本地 code = 上游配置项 id」（writeUpstreamSpecs），手写的多半是 {"cpu":"12"} 这种。
// 手配规格的商品不该被提示去同步——那会用上游规格覆盖掉运营自己建的。
func specMapFromUpstream(raw string) bool {
	var m map[string]any
	if sonic.UnmarshalString(strings.TrimSpace(raw), &m) != nil || len(m) == 0 {
		return false
	}
	for k, v := range m {
		if strings.TrimSpace(plugin.FmtAny(v)) != k {
			return false
		}
	}
	return true
}

// specSyncVersion 自定价商品上次「同步上游规格」时的插件版本（没同步过 / 升级前同步的为空）。
func specSyncVersion(extra map[string]any) string {
	m, _ := extra[specSyncExtraKey].(map[string]any)
	return strings.TrimSpace(plugin.FmtAny(m["plugin_version"]))
}

func productExtra(prod *entity.Product) map[string]any {
	extra, _ := any(prod.Extra).(map[string]any)
	return extra
}

// stampSpecSync 自定价商品「同步上游规格」成功：记下插件与版本。
func stampSpecSync(ctx context.Context, tx pgx.Tx, productID int64, provisioner, version string) error {
	b, _ := sonic.Marshal(map[string]any{specSyncExtraKey: map[string]any{
		"plugin": provisioner, "plugin_version": version, "synced_at": time.Now().Format(time.RFC3339)}})
	_, err := tx.Exec(ctx, `UPDATE products SET extra = COALESCE(extra,'{}'::jsonb) || $2::jsonb, updated_at = NOW() WHERE id = $1`,
		productID, string(b))
	return err
}

func parseLegacyValues(v any) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	m, _ := v.(map[string]any)
	for code, list := range m {
		arr, _ := list.([]any)
		for _, it := range arr {
			if s := strings.TrimSpace(plugin.FmtAny(it)); s != "" {
				if out[code] == nil {
					out[code] = map[string]bool{}
				}
				out[code][s] = true
			}
		}
	}
	return out
}

// followStateFromExtra 从已解析的 products.extra 里取跟随上游状态。
func followStateFromExtra(extra map[string]any) *FollowState {
	raw, ok := extra[followExtraKey]
	if !ok || raw == nil {
		return nil
	}
	b, err := sonic.Marshal(raw)
	if err != nil {
		return nil
	}
	var st FollowState
	if sonic.Unmarshal(b, &st) != nil {
		return nil
	}
	return &st
}

// versionLess a < b（x.y.z 逐段按数字比；空串 = 比任何版本都旧）。
func versionLess(a, b string) bool {
	a, b = strings.TrimPrefix(strings.TrimSpace(a), "v"), strings.TrimPrefix(strings.TrimSpace(b), "v")
	if a == "" {
		return b != ""
	}
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func parseFloatPtr(p *string) *float64 {
	if p == nil {
		return nil
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(*p), 64)
	if err != nil {
		return nil
	}
	return &f
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
