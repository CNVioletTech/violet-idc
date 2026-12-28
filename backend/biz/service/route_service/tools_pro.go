package route_service

// 两个迁移小工具（只在商业版，edition.RouteMigrateTools 跟着 upstream 走）：给已经在用魔方 V10 线路的站点用。
//
//  1. 从规格生成线路：商品带上游同步出来的 line_id 规格时，把每个选项生成为一条本地线路
//     （upstream_params = {"line_id": 选项值}，管理员指定可用区，可选一并写 data_center_id），
//     并自动勾进这个商品的可售范围。同一可用区里已经有同样 line_id 的线路就直接复用，不重复建。
//  2. 把已有实例归到线路上：只改标签（service_instance_routes，实例 domain_id 为空时顺带补上可用区），
//     不碰远端——实例的接入点早就固化在主机行上，以后的运维动作不受影响。打上之后这些实例开始受线路的
//     续费 / 升级开关和保留天数约束。
//
// 两个工具都是「先预览、确认后才写入」：预览只读，回一个 token（预览内容的摘要）；写入时必须带同一个 token，
// 服务端重新算一遍，和预览对不上（这期间有人改了数据）就拒绝，要求重新预览。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// FromSpecsInput 从规格生成线路的参数。
type FromSpecsInput struct {
	ZoneID int64 `json:"zone_id"`
	// Values 只生成这几个 line_id 选项；空 = 全部选项
	Values []string `json:"values"`
	// DataCenterID 可选：一并写进每条线路的 data_center_id（要在商品「区域」规格的选项里）
	DataCenterID string `json:"data_center_id"`
	// Token 写入时带上预览返回的 token
	Token string `json:"token"`
}

// FromSpecsItem 预览里的一条。
type FromSpecsItem struct {
	LineID string `json:"line_id"`
	Label  string `json:"label"`
	// Action create 新建 / reuse 复用同一可用区里已有的同 line_id 线路
	Action         string            `json:"action"`
	RouteID        int64             `json:"route_id"`
	Name           string            `json:"name"`
	Code           string            `json:"code"`
	UpstreamParams map[string]string `json:"upstream_params"`
	// AlreadySelected 这条（复用的）线路已经勾在商品上了
	AlreadySelected bool `json:"already_selected"`
}

// FromSpecsPreview 预览结果。
type FromSpecsPreview struct {
	ProductID   int64           `json:"product_id"`
	ProductName string          `json:"product_name"`
	ZoneID      int64           `json:"zone_id"`
	ZoneName    string          `json:"zone_name"`
	Items       []FromSpecsItem `json:"items"`
	// ScopeOK 生成并勾选后，商品的可售范围是否满足一期限制；不满足时写入会被拒，Problems 说明原因
	ScopeOK  bool     `json:"scope_ok"`
	Problems []string `json:"problems"`
	Token    string   `json:"token"`
}

type specOption struct{ Value, Label string }

func lineOptions(ctx context.Context, productID int64) ([]specOption, error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT so.value, so.label FROM spec_templates st JOIN spec_options so ON so.template_id = st.id
		 WHERE st.product_id = $1 AND st.code = 'line_id' AND st.deleted_at IS NULL AND COALESCE(so.status, 1) = 1
		 ORDER BY so.sort_order, so.id`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []specOption
	for rows.Next() {
		var o specOption
		if rows.Scan(&o.Value, &o.Label) == nil && strings.TrimSpace(o.Value) != "" {
			out = append(out, o)
		}
	}
	return out, rows.Err()
}

func digest(v any) string {
	b, _ := sonic.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:12])
}

// PreviewFromSpecs 从规格生成线路（只读预览）。
func PreviewFromSpecs(ctx context.Context, productID int64, in FromSpecsInput) (*FromSpecsPreview, *Fail) {
	pc, err := route_policy.LoadProductChannel(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if pc == nil {
		return nil, fail(code.RouteProductNotFound)
	}
	if pc.Provisioner != "zjmf" || !pc.HasSpec("line_id") {
		return nil, failDetail(code.RouteToolNoLineSpec, "只有魔方 V10 转售、带「线路（line_id）」规格的商品能用")
	}
	if !pc.SpecMapKeys["line_id"] {
		return nil, failDetail(code.RouteToolNoLineSpec, "商品开通参数的规格映射（spec_map）里没有 line_id，选了线路也传不到上游，先在 spec_map 里补上 line_id")
	}
	if !zoneOK(ctx, in.ZoneID) {
		return nil, fail(code.RouteZoneInvalid)
	}
	dc := strings.TrimSpace(in.DataCenterID)
	if dc != "" && (!pc.SpecOptions["data_center_id"][dc] || !pc.SpecMapKeys["data_center_id"]) {
		return nil, failDetail(code.RouteUpstreamInvalid, "data_center_id="+dc+" 不在商品「区域」规格的选项里，或 spec_map 没有映射 data_center_id")
	}
	opts, err := lineOptions(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	want := map[string]bool{}
	for _, v := range in.Values {
		if v = strings.TrimSpace(v); v != "" {
			want[v] = true
		}
	}
	out := &FromSpecsPreview{ProductID: productID, ProductName: pc.Name, ZoneID: in.ZoneID, Items: []FromSpecsItem{}, Problems: []string{}}
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT name FROM resource_domains WHERE id = $1`, in.ZoneID).Scan(&out.ZoneName)
	selected, err := route_policy.ProductRoutes(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	picked := map[int64]bool{}
	for _, r := range selected {
		picked[r.ID] = true
	}
	trial := append([]*route_policy.Info{}, selected...)
	for _, o := range opts {
		if len(want) > 0 && !want[o.Value] {
			continue
		}
		params := map[string]string{"line_id": o.Value}
		if dc != "" {
			params["data_center_id"] = dc
		}
		it := FromSpecsItem{LineID: o.Value, Label: o.Label, UpstreamParams: params}
		// 同一可用区里已有同样上游参数的线路：复用
		var rid int64
		q := `SELECT id FROM routes WHERE deleted_at IS NULL AND zone_id = $1 AND upstream_params->>'line_id' = $2
		      AND COALESCE(upstream_params->>'data_center_id', '') = $3 ORDER BY id LIMIT 1`
		if err := globals.DB.Pool.QueryRow(ctx, q, in.ZoneID, o.Value, dc).Scan(&rid); err == nil && rid > 0 {
			r, _ := route_policy.Load(ctx, rid)
			if r != nil {
				it.Action, it.RouteID, it.Name, it.Code = "reuse", rid, r.Name, r.Code
				it.AlreadySelected = picked[rid]
				if !picked[rid] {
					trial = append(trial, r)
				}
				out.Items = append(out.Items, it)
				continue
			}
		}
		it.Action = "create"
		it.Name = strings.TrimSpace(o.Label)
		if it.Name == "" {
			it.Name = "线路 " + o.Value
		}
		if len([]rune(it.Name)) > 64 {
			it.Name = string([]rune(it.Name)[:64])
		}
		it.Code = fmt.Sprintf("v10-p%d-z%d-l%s", productID, in.ZoneID, o.Value)
		if dc != "" {
			it.Code += "-d" + dc
		}
		if len(it.Code) > 64 {
			it.Code = it.Code[:64]
		}
		// 用一个不落库的 Info 参与限制判定
		var zoneEP int64
		var epTitle string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(zs.endpoint_id, 0), COALESCE(pe.title, '') FROM zone_settings zs
			LEFT JOIN provisioner_endpoints pe ON pe.id = zs.endpoint_id WHERE zs.zone_id = $1`, in.ZoneID).Scan(&zoneEP, &epTitle)
		trial = append(trial, &route_policy.Info{ID: -int64(len(out.Items) + 1), ZoneID: in.ZoneID, ZoneName: out.ZoneName,
			Name: it.Name, UpstreamParams: params, BusinessLines: newRouteLines(pc), Status: entity.RouteStatusEnabled,
			ZoneEndpointID: zoneEP, ZoneEndpointTitle: epTitle})
		out.Items = append(out.Items, it)
	}
	if len(out.Items) == 0 {
		return nil, fail(code.RouteToolNothingToDo)
	}
	res := route_policy.CheckScope(pc, trial)
	out.ScopeOK = res.OK
	for i, c := range res.Checks {
		if !c.OK {
			out.Problems = append(out.Problems, "「"+trial[i].Name+"」"+c.Reason)
		}
	}
	out.Token = digest([]any{productID, in.ZoneID, dc, out.Items})
	return out, nil
}

// newRouteLines 新建的线路只适用这个商品的业务线（商品没有业务线时不限）。
func newRouteLines(pc *route_policy.ProductChannel) []string {
	if pc.LineKey == "" {
		return []string{}
	}
	return []string{pc.LineKey}
}

// FromSpecsResult 写入结果。
type FromSpecsResult struct {
	Created  []int64 `json:"created"`
	Reused   []int64 `json:"reused"`
	RouteIDs []int64 `json:"route_ids"`
	Scope    *Scope  `json:"scope"`
}

// ApplyFromSpecs 从规格生成线路（写入）：新建线路、勾进商品的可售范围。token 必须和预览一致。
func ApplyFromSpecs(ctx context.Context, productID int64, in FromSpecsInput) (*FromSpecsResult, *Fail) {
	pv, f := PreviewFromSpecs(ctx, productID, in)
	if f != nil {
		return nil, f
	}
	if strings.TrimSpace(in.Token) == "" || in.Token != pv.Token {
		return nil, fail(code.RouteToolStale)
	}
	if !pv.ScopeOK {
		return nil, failDetail(code.RouteScopeInvalid, strings.Join(pv.Problems, "；"))
	}
	pc, err := route_policy.LoadProductChannel(ctx, productID)
	if err != nil || pc == nil {
		return nil, fail(code.SystemError)
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, fail(code.RouteSaveFailed)
	}
	defer tx.Rollback(ctx)
	res := &FromSpecsResult{Created: []int64{}, Reused: []int64{}, RouteIDs: []int64{}}
	var next int32
	_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(sort_order), -1) + 1 FROM product_routes WHERE product_id = $1`, productID).Scan(&next)
	for _, it := range pv.Items {
		rid := it.RouteID
		if it.Action == "create" {
			err := tx.QueryRow(ctx, `
				INSERT INTO routes (zone_id, name, code, business_lines, upstream_params, upstream_labels)
				VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6::jsonb) RETURNING id`,
				in.ZoneID, it.Name, it.Code, jsonText(newRouteLines(pc)), jsonText(it.UpstreamParams),
				jsonText(map[string]string{"line_id": it.Label})).Scan(&rid)
			if err != nil {
				if isUniqueViolation(err) {
					return nil, failDetail(code.RouteCodeExists, it.Code)
				}
				hlog.CtxErrorf(ctx, "route tools: 新建线路失败: %v", err)
				return nil, fail(code.RouteSaveFailed)
			}
			res.Created = append(res.Created, rid)
		} else {
			res.Reused = append(res.Reused, rid)
		}
		res.RouteIDs = append(res.RouteIDs, rid)
		if _, err := tx.Exec(ctx, `INSERT INTO product_routes (product_id, route_id, sort_order) VALUES ($1, $2, $3)
			ON CONFLICT (product_id, route_id) DO NOTHING`, productID, rid, next); err != nil {
			hlog.CtxErrorf(ctx, "route tools: 勾选线路失败: %v", err)
			return nil, fail(code.RouteSaveFailed)
		}
		next++
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fail(code.RouteSaveFailed)
	}
	hlog.CtxInfof(ctx, "route tools: 商品 %d 从规格生成线路：新建 %v，复用 %v", productID, res.Created, res.Reused)
	res.Scope, _ = GetProductScope(ctx, productID)
	return res, nil
}

// AssignInput 把已有实例归到线路的参数。
type AssignInput struct {
	ProductID int64 `json:"product_id"`
	// RouteID 指定一条线路（要在商品的可售范围里）；0 = 自动：按实例规格里的上游线路（line_id 等）对应商品勾的线路
	RouteID int64  `json:"route_id"`
	Token   string `json:"token"`
}

// AssignItem 预览里会被归线路的一台实例。
type AssignItem struct {
	InstanceID int64  `json:"instance_id"`
	InstanceNo string `json:"instance_no"`
	Name       string `json:"name"`
	TenantID   int64  `json:"tenant_id"`
	Status     int16  `json:"status"`
	RouteID    int64  `json:"route_id"`
	RouteName  string `json:"route_name"`
	ZoneID     int64  `json:"zone_id"`
	ZoneName   string `json:"zone_name"`
	// SetDomain 实例原来没有可用区，写入时顺带补上
	SetDomain bool `json:"set_domain"`
	// Match 按什么对上的（如 line_id=58；指定线路时为空）
	Match string `json:"match"`
	// WillTerminate 写入后下一轮出账就会被终止：实例已过期 / 欠费暂停的时间超过了目标线路的保留天数
	// （RetainDays，线路没设 = 全站的）。终止会删上游机器，不可恢复。TerminateReason 是给管理员看的原因
	WillTerminate   bool   `json:"will_terminate"`
	RetainDays      int    `json:"retain_days"`
	TerminateReason string `json:"terminate_reason"`
}

// AssignSkip 不会被处理的实例与原因。
type AssignSkip struct {
	InstanceID int64  `json:"instance_id"`
	Name       string `json:"name"`
	Reason     string `json:"reason"`
}

// AssignPreview 预览结果。
type AssignPreview struct {
	ProductID int64        `json:"product_id"`
	Items     []AssignItem `json:"items"`
	Skipped   []AssignSkip `json:"skipped"`
	// WillTerminateCount Items 里 will_terminate 的台数；大于 0 时 Notices 里有一句醒目提示
	WillTerminateCount int      `json:"will_terminate_count"`
	Notices            []string `json:"notices"`
	Token              string   `json:"token"`
}

// PreviewAssign 把已有实例归到线路（只读预览）：这个商品下还没归线路、没终止的实例。
func PreviewAssign(ctx context.Context, in AssignInput) (*AssignPreview, *Fail) {
	pc, err := route_policy.LoadProductChannel(ctx, in.ProductID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if pc == nil {
		return nil, fail(code.RouteProductNotFound)
	}
	routes, err := route_policy.ProductRoutes(ctx, in.ProductID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if len(routes) == 0 {
		return nil, failDetail(code.RouteNotForProduct, "商品还没有勾任何线路，先在「可售范围」里勾选")
	}
	var fixed *route_policy.Info
	if in.RouteID > 0 {
		for _, r := range routes {
			if r.ID == in.RouteID {
				fixed = r
			}
		}
		if fixed == nil {
			return nil, fail(code.RouteNotForProduct)
		}
	}
	globalDays := GlobalRetainDays(ctx) // 要另查库，得在下面的结果集打开之前
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.name, COALESCE(si.identifier, ''), si.tenant_id, si.status, COALESCE(si.domain_id, 0),
		       COALESCE(si.specs, '{}'::jsonb)::text, COALESCE(si.billing_status, ''), si.expires_at,
		       CASE WHEN si.suspended_at IS NOT NULL THEN `+repo.OverdueRetainFromSQL("si", "$2::int")+` END
		  FROM service_instances si
		 WHERE si.product_id = $1 AND si.deleted_at IS NULL AND si.status <> 4
		   AND NOT EXISTS (SELECT 1 FROM service_instance_routes sir WHERE sir.service_instance_id = si.id)
		 ORDER BY si.id LIMIT 5000`, in.ProductID, GlobalGraceDays(ctx))
	if err != nil {
		if route_policy.IsUndefinedTable(err) {
			return nil, fail(code.SystemError)
		}
		hlog.CtxErrorf(ctx, "route tools: 查实例失败: %v", err)
		return nil, fail(code.SystemError)
	}
	out := &AssignPreview{ProductID: in.ProductID, Items: []AssignItem{}, Skipped: []AssignSkip{}, Notices: []string{}}
	type inst struct {
		id, tenant, domain int64
		name, ident, specs string
		status             int16
		billing            string
		expires            *time.Time
		retainFrom         *time.Time // 欠费终止的保留期起算（repo.OverdueRetainFromSQL）；欠费暂停的就是暂停时间
	}
	now := time.Now()
	var list []inst
	for rows.Next() {
		var x inst
		if rows.Scan(&x.id, &x.name, &x.ident, &x.tenant, &x.status, &x.domain, &x.specs, &x.billing, &x.expires, &x.retainFrom) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	for _, x := range list {
		specs := map[string]any{}
		_ = sonic.UnmarshalString(x.specs, &specs)
		var r *route_policy.Info
		match := ""
		if fixed != nil {
			r = fixed
			// 指定线路时，规格里的上游线路和它对不上的不归（V10 商品：开在别的上游线路上）
			for _, k := range route_policy.InjectedKeys(pc, fixed) {
				if v := strings.TrimSpace(fmt.Sprint(specs[k])); specs[k] != nil && v != fixed.UpstreamParams[k] {
					out.Skipped = append(out.Skipped, AssignSkip{InstanceID: x.id, Name: x.name,
						Reason: fmt.Sprintf("实例的 %s=%s，和线路的 %s 不一致", k, v, fixed.UpstreamParams[k])})
					r = nil
					break
				}
			}
			if r == nil {
				continue
			}
		} else {
			var hits []*route_policy.Info
			for _, cand := range routes {
				keys := route_policy.InjectedKeys(pc, cand)
				if len(keys) == 0 {
					continue
				}
				// 实例规格里有的键都要对上，至少对上一个；没有的键（比如老实例没存 data_center_id）不参与比较
				ok := true
				var m []string
				for _, k := range keys {
					if specs[k] == nil {
						continue
					}
					if strings.TrimSpace(fmt.Sprint(specs[k])) != cand.UpstreamParams[k] {
						ok = false
						break
					}
					m = append(m, k+"="+cand.UpstreamParams[k])
				}
				if ok && len(m) > 0 {
					hits = append(hits, cand)
					match = strings.Join(m, ",")
				}
			}
			switch len(hits) {
			case 0:
				out.Skipped = append(out.Skipped, AssignSkip{InstanceID: x.id, Name: x.name, Reason: "规格里的上游线路对应不到商品勾的任何线路"})
				continue
			case 1:
				r = hits[0]
			default:
				out.Skipped = append(out.Skipped, AssignSkip{InstanceID: x.id, Name: x.name, Reason: "对应到不止一条线路，请指定线路"})
				continue
			}
		}
		if x.domain > 0 && x.domain != r.ZoneID {
			out.Skipped = append(out.Skipped, AssignSkip{InstanceID: x.id, Name: x.name,
				Reason: fmt.Sprintf("实例已经记在别的可用区（#%d），和线路所在的「%s」不一致", x.domain, r.ZoneName)})
			continue
		}
		no := x.ident
		if no == "" {
			no = x.name
		}
		it := AssignItem{InstanceID: x.id, InstanceNo: no, Name: x.name, TenantID: x.tenant,
			Status: x.status, RouteID: r.ID, RouteName: r.Name, ZoneID: r.ZoneID, ZoneName: r.ZoneName,
			SetDomain: x.domain == 0, Match: match}
		// 归到线路以后，保留天数按线路的算（出账引擎 COALESCE(线路, 全站)）。已经过期 / 欠费暂停的实例，
		// 如果超过了目标线路的保留期，下一轮出账就会被终止——写入前必须让管理员看到。条件与出账引擎的两条终止 SQL 一致。
		it.RetainDays = globalDays
		if r.RetainDays != nil && route_policy.RetainDaysEnabled() {
			it.RetainDays = int(*r.RetainDays)
		}
		cutoff := now.Add(-time.Duration(it.RetainDays) * 24 * time.Hour)
		switch {
		case x.status == 3 && x.expires != nil && x.expires.Before(cutoff):
			it.WillTerminate = true
			it.TerminateReason = fmt.Sprintf("已过期 %d 天，超过线路「%s」的保留天数 %d 天", int(now.Sub(*x.expires).Hours()/24), r.Name, it.RetainDays)
		case x.status == 2 && (x.billing == "overdue" || x.billing == "grace_period") && x.retainFrom != nil && x.retainFrom.Before(cutoff):
			it.WillTerminate = true
			it.TerminateReason = fmt.Sprintf("欠费暂停 %d 天，超过线路「%s」的保留天数 %d 天", int(now.Sub(*x.retainFrom).Hours()/24), r.Name, it.RetainDays)
		}
		if it.WillTerminate {
			out.WillTerminateCount++
		}
		out.Items = append(out.Items, it)
	}
	if out.WillTerminateCount > 0 {
		out.Notices = append(out.Notices, fmt.Sprintf(
			"有 %d 台已过期或欠费暂停的实例，归到线路后超过了线路的保留天数：写入后下一轮出账会把它们终止并删除上游机器，不可恢复。请先处理这些实例（续费、或调大线路的保留天数）再写入。",
			out.WillTerminateCount))
	}
	// token 里带上 will_terminate：预览之后有实例跨过了保留期，写入时要求重新预览（管理员得先看到）
	pairs := make([]string, 0, len(out.Items))
	for _, it := range out.Items {
		pairs = append(pairs, fmt.Sprintf("%d:%d:%t:%t", it.InstanceID, it.RouteID, it.SetDomain, it.WillTerminate))
	}
	sort.Strings(pairs)
	out.Token = digest([]any{in.ProductID, in.RouteID, pairs})
	return out, nil
}

// AssignResult 写入结果。
type AssignResult struct {
	Assigned     int   `json:"assigned"`
	DomainFilled int64 `json:"domain_filled"`
	// WillTerminate 写入的实例里，下一轮出账会被终止的台数（预览里标过的那些）
	WillTerminate int `json:"will_terminate"`
}

// ApplyAssign 把已有实例归到线路（写入）：只改标签，不碰远端。token 必须和预览一致。
func ApplyAssign(ctx context.Context, in AssignInput) (*AssignResult, *Fail) {
	pv, f := PreviewAssign(ctx, in)
	if f != nil {
		return nil, f
	}
	if strings.TrimSpace(in.Token) == "" || in.Token != pv.Token {
		return nil, fail(code.RouteToolStale)
	}
	if len(pv.Items) == 0 {
		return nil, fail(code.RouteToolNothingToDo)
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, fail(code.RouteSaveFailed)
	}
	defer tx.Rollback(ctx)
	res := &AssignResult{}
	for _, it := range pv.Items {
		tag, err := tx.Exec(ctx, `INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id, source)
			VALUES ($1, $2, $3, $4) ON CONFLICT (service_instance_id) DO NOTHING`,
			it.InstanceID, it.RouteID, it.ZoneID, entity.InstanceRouteFromAssign)
		if err != nil {
			hlog.CtxErrorf(ctx, "route tools: 归线路失败 si=%d: %v", it.InstanceID, err)
			return nil, fail(code.RouteSaveFailed)
		}
		if tag.RowsAffected() == 0 {
			return nil, fail(code.RouteToolStale)
		}
		res.Assigned++
		if it.WillTerminate {
			res.WillTerminate++
		}
		if it.SetDomain {
			t, err := tx.Exec(ctx, `UPDATE service_instances SET domain_id = $2, updated_at = NOW()
				WHERE id = $1 AND domain_id IS NULL`, it.InstanceID, it.ZoneID)
			if err != nil {
				return nil, fail(code.RouteSaveFailed)
			}
			res.DomainFilled += t.RowsAffected()
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fail(code.RouteSaveFailed)
	}
	hlog.CtxInfof(ctx, "route tools: 商品 %d 归线路 %d 台（补可用区 %d 台），指定线路=%d",
		in.ProductID, res.Assigned, res.DomainFilled, in.RouteID)
	return res, nil
}
