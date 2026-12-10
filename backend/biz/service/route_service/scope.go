package route_service

// 商品的可售范围：在商品上勾选它能卖哪些线路。没勾任何线路 = 老模式，选购、下单、开通和改造前完全一样。
// 一期的勾选限制见 route_policy/scope.go。

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ScopeProduct 可售范围页签顶部的商品信息。
type ScopeProduct struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	BusinessLine  string `json:"business_line"`
	Provisioner   string `json:"provisioner"`
	EndpointID    int64  `json:"endpoint_id"`
	EndpointTitle string `json:"endpoint_title"`
	// Mode 这个商品按哪条规则勾线路：manual 手工交付不限可用区 / v10_line 魔方 V10 按上游线路对应 / same_zone 同一可用区且接入点一致
	Mode string `json:"mode"`
	// ModeHelp 给管理员看的一句话说明
	ModeHelp string `json:"mode_help"`
}

// ScopeRoute 已勾的一条线路 + 它现在是否仍满足限制。
type ScopeRoute struct {
	RouteView
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
	Rule   string `json:"rule"`
}

// ScopeCandidate 可以勾的一条线路（适用这个商品业务线的、没删的线路）。
type ScopeCandidate struct {
	RouteView
	Selected bool `json:"selected"`
	// Eligible 在现有勾选的基础上再勾它，是否满足限制；不满足时 Reason 说明原因
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason"`
}

// Scope 可售范围查询结果。
type Scope struct {
	Product    ScopeProduct     `json:"product"`
	Selected   []ScopeRoute     `json:"selected"`
	Candidates []ScopeCandidate `json:"candidates"`
	// ScopeOK 已勾的线路现在是否全部满足限制（false 时客户买不到不满足的那几条，下单会被拒）
	ScopeOK bool `json:"scope_ok"`
}

func modeHelp(mode string) string {
	switch mode {
	case route_policy.ModeManual:
		return "手工交付的商品：可以勾任意可用区的线路，开通时按订单上的线路人工开机。"
	case route_policy.ModeV10Line:
		return "魔方 V10 转售商品：线路的上游线路（line_id）要在商品「线路」规格的选项里，下单时会替客户选好并转给上游，可以跨可用区。"
	}
	return "这一期开通位置还不跟随线路：只能勾同一个可用区的线路，而且这个可用区绑的接入点要和商品开通参数里选的接入点一致（两边都没选也算一致）。"
}

// GetProductScope 商品的可售范围：已勾的线路（逐条标出现在是否仍满足限制）+ 可以勾的线路。
func GetProductScope(ctx context.Context, productID int64) (*Scope, *Fail) {
	pc, err := route_policy.LoadProductChannel(ctx, productID)
	if err != nil {
		hlog.CtxErrorf(ctx, "route: 读商品 %d 失败: %v", productID, err)
		return nil, fail(code.SystemError)
	}
	if pc == nil {
		return nil, fail(code.RouteProductNotFound)
	}
	selected, err := route_policy.ProductRoutes(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	res := route_policy.CheckScope(pc, selected)
	out := &Scope{
		Product: ScopeProduct{ID: pc.ProductID, Name: pc.Name, BusinessLine: pc.LineKey, Provisioner: pc.Provisioner,
			EndpointID: pc.EndpointID, EndpointTitle: pc.EndpointTitle, Mode: res.Mode, ModeHelp: modeHelp(res.Mode)},
		Selected: []ScopeRoute{}, Candidates: []ScopeCandidate{}, ScopeOK: res.OK,
	}
	ids := make([]int64, 0, len(selected))
	picked := map[int64]bool{}
	for i, r := range selected {
		v := viewOf(r)
		c := res.Checks[i]
		out.Selected = append(out.Selected, ScopeRoute{RouteView: v, OK: c.OK, Reason: c.Reason, Rule: c.Rule})
		ids = append(ids, r.ID)
		picked[r.ID] = true
	}
	// 候选：适用这个商品业务线的、没删的线路
	rows, err := globals.DB.Pool.Query(ctx, `SELECT r.id FROM routes r
		LEFT JOIN resource_domains z ON z.id = r.zone_id
		WHERE r.deleted_at IS NULL ORDER BY COALESCE(z.parent_id, 0), r.zone_id, r.sort_order, r.id`)
	if err != nil {
		if route_policy.IsUndefinedTable(err) {
			return out, nil
		}
		return nil, fail(code.SystemError)
	}
	var all []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			all = append(all, id)
		}
	}
	rows.Close()
	infos := route_policy.LoadMany(ctx, all)
	for _, id := range all {
		r := infos[id]
		if r == nil || !route_policy.LineApplies(r, pc.LineKey) {
			continue
		}
		cand := ScopeCandidate{RouteView: viewOf(r), Selected: picked[id], Eligible: true}
		if !picked[id] {
			trial := append(append([]*route_policy.Info{}, selected...), r)
			chk := route_policy.CheckScope(pc, trial)
			last := chk.Checks[len(chk.Checks)-1]
			cand.Eligible, cand.Reason = last.OK, last.Reason
		} else {
			for _, s := range out.Selected {
				if s.ID == id {
					cand.Eligible, cand.Reason = s.OK, s.Reason
				}
			}
		}
		out.Candidates = append(out.Candidates, cand)
	}
	counts := usageCounts(ctx, append(ids, all...))
	for i := range out.Selected {
		c := counts[out.Selected[i].ID]
		out.Selected[i].ProductCount, out.Selected[i].ActiveInstances = c[0], c[1]
	}
	for i := range out.Candidates {
		c := counts[out.Candidates[i].ID]
		out.Candidates[i].ProductCount, out.Candidates[i].ActiveInstances = c[0], c[1]
	}
	return out, nil
}

// SaveScopeInput 保存可售范围：route_ids 的顺序就是选购页的显示顺序；空数组 = 全部取消（回到老模式）。
type SaveScopeInput struct {
	RouteIDs []int64 `json:"route_ids"`
}

// SaveProductScope 保存商品的可售范围。不满足一期限制就整单拒绝并说明是哪几条、为什么。
func SaveProductScope(ctx context.Context, productID int64, in SaveScopeInput) (*Scope, *Fail) {
	pc, err := route_policy.LoadProductChannel(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if pc == nil {
		return nil, fail(code.RouteProductNotFound)
	}
	// 必须是非 nil 的空切片：nil 切片会被 pgx 编码成 SQL NULL，下面 DELETE 里的
	// NOT (route_id = ANY(NULL)) 结果是 NULL，一行都删不掉——「空数组 = 全部取消」就不生效了（复查必须先修第 1 条）。
	ids := []int64{}
	seen := map[int64]bool{}
	for _, id := range in.RouteIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) > 200 {
		return nil, failDetail(code.RouteInvalidRequest, "一个商品最多勾 200 条线路")
	}
	infos := route_policy.LoadMany(ctx, ids)
	routes := make([]*route_policy.Info, 0, len(ids))
	names := map[int64]string{}
	for _, id := range ids {
		r := infos[id]
		if r == nil || r.Deleted {
			return nil, failDetail(code.RouteNotFound, "#"+itoa(id))
		}
		routes = append(routes, r)
		names[id] = r.Name
	}
	res := route_policy.CheckScope(pc, routes)
	if !res.OK {
		onlyLines := true
		for _, c := range res.Checks {
			if !c.OK && c.Rule != "business_line" {
				onlyLines = false
			}
		}
		if onlyLines {
			return nil, failDetail(code.RouteScopeBusinessLine, res.Reasons(names))
		}
		return nil, failDetail(code.RouteScopeInvalid, res.Reasons(names))
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, fail(code.RouteSaveFailed)
	}
	defer tx.Rollback(ctx)
	// 一条都不留时单独写一句不带 ANY 的删除，不依赖切片是不是 nil
	var err2 error
	if len(ids) == 0 {
		_, err2 = tx.Exec(ctx, `DELETE FROM product_routes WHERE product_id = $1`, productID)
	} else {
		_, err2 = tx.Exec(ctx, `DELETE FROM product_routes WHERE product_id = $1 AND NOT (route_id = ANY($2::bigint[]))`, productID, ids)
	}
	if err2 != nil {
		hlog.CtxErrorf(ctx, "route: 保存商品 %d 可售范围失败: %v", productID, err2)
		return nil, fail(code.RouteSaveFailed)
	}
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `
			INSERT INTO product_routes (product_id, route_id, sort_order) VALUES ($1, $2, $3)
			ON CONFLICT (product_id, route_id) DO UPDATE SET sort_order = EXCLUDED.sort_order, updated_at = NOW()
			 WHERE product_routes.sort_order IS DISTINCT FROM EXCLUDED.sort_order`, productID, id, i); err != nil {
			hlog.CtxErrorf(ctx, "route: 保存商品 %d 可售范围失败: %v", productID, err)
			return nil, fail(code.RouteSaveFailed)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fail(code.RouteSaveFailed)
	}
	hlog.CtxInfof(ctx, "route: 商品 %d 可售范围保存为 %v（%s）", productID, ids, strings.TrimSpace(res.Mode))
	return GetProductScope(ctx, productID)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
