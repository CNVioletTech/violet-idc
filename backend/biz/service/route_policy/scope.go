package route_policy

// 一期的勾选限制（任务单「怎么做」与主人 2026-12-03 的答复 G-1～G-4）。
//
// 开通位置这一期不变（仍按商品开通参数），所以商品勾的线路必须和「机器实际会开在哪」对得上，
// 否则会出现「勾了广州的线路，机器还开在香港」。按商品的开通渠道分三种：
//
//  1. 没有开通渠道（资源类型的插件是 manual 或空，手工交付）：不限可用区。人按订单上的线路去开机，
//     没有自动开错地方的问题；物理机、托管一个商品卖多个机房正是常见用法。
//  2. 魔方 V10 转售（插件 zjmf，商品有 line_id 规格且 spec_map 映射了 line_id）：线路的 line_id
//     （有 data_center_id 的一并）要在商品对应规格的选项里，下单时注入规格、经 spec_map 转给上游——
//     这类线路可以跨可用区。线路所在可用区绑了接入点的，必须就是商品的接入点（不然后台显示会误导）。
//  3. 其余：所有线路在同一个可用区，且这个可用区的接入点和商品的接入点一致（两边都没选也算一致）。
//
// V10 商品里对应不到上游线路的线路按第 3 条算（它们不注入，机器开在商品固定配置的位置）。
// 另外每条线路的适用业务线要包含商品的业务线（空 = 全部）。
//
// 事后变化（可用区 / 商品换了接入点）不回头拦管理员的保存动作，而是：可售范围查询接口逐条标出
// 「现在还满不满足、为什么」，接入点影响面标出受影响的商品，下单时再查一遍、不满足就拒单并记日志。

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
)

// 商品开通渠道的种类（ScopeResult.Mode）。
const (
	ModeManual   = "manual"    // 没有开通渠道：不限可用区
	ModeV10Line  = "v10_line"  // 魔方 V10 转售：按 line_id 对应
	ModeSameZone = "same_zone" // 同一可用区 + 接入点一致
)

// V10 转售插件名与可注入的规格键。
const (
	pluginZJMF        = "zjmf"
	specKeyLine       = "line_id"
	specKeyDataCenter = "data_center_id"
)

// ProductChannel 判定勾选限制要用到的商品信息。
type ProductChannel struct {
	ProductID      int64
	Name           string
	Status         int16
	ResourceTypeID int64
	Provisioner    string // 资源类型的插件名（"" / manual = 没有开通渠道）
	EndpointID     int64  // 商品开通参数里选的接入点（0 = 用插件全局配置）
	EndpointTitle  string
	LineKey        string // 商品的业务线 key（资源类型归到的那条）
	// SpecOptions 商品规格 code → 启用的选项值集合（只收下拉类；数值类为空集合）
	SpecOptions map[string]map[string]bool
	// SpecMapKeys 开通参数 spec_map 里映射了的本地规格 code
	SpecMapKeys map[string]bool
}

// Manual 没有开通渠道（手工交付）。
func (pc *ProductChannel) Manual() bool {
	return pc.Provisioner == "" || pc.Provisioner == "manual"
}

// V10Capable 魔方 V10 转售、而且有能按线路注入的 line_id 规格。
func (pc *ProductChannel) V10Capable() bool {
	return pc.Provisioner == pluginZJMF && pc.SpecOptions[specKeyLine] != nil && pc.SpecMapKeys[specKeyLine]
}

// HasSpec 商品有没有这个规格。
func (pc *ProductChannel) HasSpec(code string) bool { return pc.SpecOptions[code] != nil }

// LoadProductChannel 读商品的开通渠道、接入点、业务线、规格选项。商品不存在（含已删除）返回 (nil, nil)。
func LoadProductChannel(ctx context.Context, productID int64) (*ProductChannel, error) {
	return loadProductChannel(ctx, productID, false)
}

// LoadInstanceProductChannel 同 LoadProductChannel，但**已删除的商品也读**：只给已有实例的路径用（变配闸门、
// 升降配弹窗要锁的规格）。商品删了实例照样在跑，线路决定的规格照样不能让客户改；读不到商品时
// 变配闸门会放过（已归线路的实例）或整个拒绝（没归线路的实例），两种都不对。
func LoadInstanceProductChannel(ctx context.Context, productID int64) (*ProductChannel, error) {
	return loadProductChannel(ctx, productID, true)
}

func loadProductChannel(ctx context.Context, productID int64, includeDeleted bool) (*ProductChannel, error) {
	if productID <= 0 || !dbReady() {
		return nil, nil
	}
	pc := &ProductChannel{ProductID: productID, SpecOptions: map[string]map[string]bool{}, SpecMapKeys: map[string]bool{}}
	alive := " AND p.deleted_at IS NULL"
	if includeDeleted {
		alive = ""
	}
	var params string
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT p.name, p.status, COALESCE(p.resource_type_id, 0), COALESCE(p.provision_params::text, '{}'),
		       COALESCE(rt.provisioner_type, '')
		  FROM products p
		  LEFT JOIN cloud_resource_types rt ON rt.id = p.resource_type_id AND rt.deleted_at IS NULL
		 WHERE p.id = $1`+alive, productID).
		Scan(&pc.Name, &pc.Status, &pc.ResourceTypeID, &params, &pc.Provisioner)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	pc.Provisioner = strings.TrimSpace(pc.Provisioner)
	pm := map[string]any{}
	_ = sonic.UnmarshalString(params, &pm)
	pc.EndpointID = Int64Of(pm["endpoint_id"])
	for k := range jsonObject(pm["spec_map"]) {
		pc.SpecMapKeys[k] = true
	}
	if pc.EndpointID > 0 {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT title FROM provisioner_endpoints WHERE id = $1`, pc.EndpointID).Scan(&pc.EndpointTitle)
	}
	if pc.ResourceTypeID > 0 {
		pc.LineKey = productline_service.LineKeyOf(productline_service.ChannelLineKeys(ctx), pc.ResourceTypeID)
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT st.code, COALESCE(so.value, '')
		  FROM spec_templates st
		  LEFT JOIN spec_options so ON so.template_id = st.id AND COALESCE(so.status, 1) = 1
		 WHERE st.product_id = $1 AND st.deleted_at IS NULL`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c, v string
		if rows.Scan(&c, &v) != nil {
			continue
		}
		if pc.SpecOptions[c] == nil {
			pc.SpecOptions[c] = map[string]bool{}
		}
		if v != "" {
			pc.SpecOptions[c][v] = true
		}
	}
	return pc, rows.Err()
}

// jsonObject 开通参数里的 JSON 对象（可能存成字符串，也可能已经是对象）。
func jsonObject(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case string:
		out := map[string]any{}
		if s := strings.TrimSpace(t); s != "" {
			_ = sonic.UnmarshalString(s, &out)
		}
		return out
	}
	return map[string]any{}
}

// RouteCheck 一条线路的判定结果。
type RouteCheck struct {
	RouteID int64  `json:"route_id"`
	OK      bool   `json:"ok"`
	Reason  string `json:"reason"`
	// Rule 这条线路按哪条规则通过 / 没通过：manual / v10_line / same_zone / business_line
	Rule string `json:"rule"`
}

// ScopeResult 一组线路对一个商品的判定。
type ScopeResult struct {
	Mode   string       `json:"mode"`
	OK     bool         `json:"ok"`
	Checks []RouteCheck `json:"checks"`
}

// Reasons 不通过的线路的原因，拼成一句（报错用）。
func (s *ScopeResult) Reasons(names map[int64]string) string {
	var parts []string
	for _, c := range s.Checks {
		if !c.OK {
			n := names[c.RouteID]
			if n == "" {
				n = fmt.Sprintf("#%d", c.RouteID)
			}
			parts = append(parts, "「"+n+"」"+c.Reason)
		}
	}
	return strings.Join(parts, "；")
}

// LineApplies 线路适不适用于这条业务线（线路没限定业务线 = 全部适用）。
func LineApplies(r *Info, lineKey string) bool {
	if len(r.BusinessLines) == 0 {
		return true
	}
	for _, k := range r.BusinessLines {
		if k == lineKey {
			return true
		}
	}
	return false
}

// v10Mismatch V10 线路对不上商品规格的原因；空串 = 对得上。
func v10Mismatch(pc *ProductChannel, r *Info) string {
	line := strings.TrimSpace(r.UpstreamParams[specKeyLine])
	if line == "" {
		return "没有填上游线路（line_id）"
	}
	if !pc.SpecOptions[specKeyLine][line] {
		return fmt.Sprintf("上游线路 line_id=%s 不在商品「线路」规格的选项里", line)
	}
	if dc := strings.TrimSpace(r.UpstreamParams[specKeyDataCenter]); dc != "" {
		if !pc.HasSpec(specKeyDataCenter) || !pc.SpecMapKeys[specKeyDataCenter] {
			return "填了上游区域（data_center_id），但商品没有映射到上游的「区域」规格"
		}
		if !pc.SpecOptions[specKeyDataCenter][dc] {
			return fmt.Sprintf("上游区域 data_center_id=%s 不在商品「区域」规格的选项里", dc)
		}
	}
	if r.ZoneEndpointID > 0 && r.ZoneEndpointID != pc.EndpointID {
		return fmt.Sprintf("所在可用区绑的接入点「%s」不是商品用的接入点", endpointLabel(r.ZoneEndpointID, r.ZoneEndpointTitle))
	}
	return ""
}

func endpointLabel(id int64, title string) string {
	if title != "" {
		return title
	}
	return fmt.Sprintf("#%d", id)
}

// endpointMismatch 可用区接入点和商品接入点不一致的原因；空串 = 一致（两边都没选也算一致）。
func endpointMismatch(pc *ProductChannel, r *Info) string {
	switch {
	case r.ZoneEndpointID == pc.EndpointID:
		return ""
	case pc.EndpointID == 0:
		return fmt.Sprintf("所在可用区绑了接入点「%s」，商品没有选接入点（用的是插件全局配置）：先给商品选同一个接入点",
			endpointLabel(r.ZoneEndpointID, r.ZoneEndpointTitle))
	case r.ZoneEndpointID == 0:
		return fmt.Sprintf("所在可用区没有绑接入点，商品用的是接入点「%s」：先给可用区绑上同一个接入点",
			endpointLabel(pc.EndpointID, pc.EndpointTitle))
	}
	return fmt.Sprintf("所在可用区绑的接入点「%s」和商品用的接入点「%s」不一致",
		endpointLabel(r.ZoneEndpointID, r.ZoneEndpointTitle), endpointLabel(pc.EndpointID, pc.EndpointTitle))
}

// CheckScope 判定一组线路能不能一起勾给这个商品（顺序即勾选顺序，「同一可用区」以第一条接入点一致的线路为准）。
func CheckScope(pc *ProductChannel, routes []*Info) *ScopeResult {
	res := &ScopeResult{OK: true, Checks: make([]RouteCheck, 0, len(routes))}
	switch {
	case pc.Manual():
		res.Mode = ModeManual
	case pc.V10Capable():
		res.Mode = ModeV10Line
	default:
		res.Mode = ModeSameZone
	}
	anchorZone := int64(0)
	anchorName := ""
	// 先找「同一可用区」的锚：第一条（不走 V10 对应的）接入点一致的线路所在的可用区
	if res.Mode != ModeManual {
		for _, r := range routes {
			if res.Mode == ModeV10Line && v10Mismatch(pc, r) == "" {
				continue
			}
			if endpointMismatch(pc, r) == "" {
				anchorZone, anchorName = r.ZoneID, r.ZoneName
				break
			}
		}
	}
	for _, r := range routes {
		c := RouteCheck{RouteID: r.ID, OK: true, Rule: res.Mode}
		switch {
		case !LineApplies(r, pc.LineKey):
			c.OK, c.Rule = false, "business_line"
			c.Reason = "不适用于这个商品的业务线"
		case res.Mode == ModeManual:
			// 手工交付：不限可用区
		default:
			v10 := ""
			if res.Mode == ModeV10Line {
				if v10 = v10Mismatch(pc, r); v10 == "" {
					c.Rule = ModeV10Line
					break
				}
			}
			c.Rule = ModeSameZone
			if why := endpointMismatch(pc, r); why != "" {
				c.OK, c.Reason = false, why
			} else if anchorZone > 0 && r.ZoneID != anchorZone {
				c.OK = false
				c.Reason = fmt.Sprintf("和其它线路不在同一个可用区（一期开通位置还不跟随线路，只能勾「%s」里的线路）", anchorName)
			}
			if !c.OK && v10 != "" {
				c.Reason = "对应不到上游线路（" + v10 + "），按同一可用区的规则也不满足：" + c.Reason
			}
		}
		if !c.OK {
			res.OK = false
		}
		res.Checks = append(res.Checks, c)
	}
	return res
}

// LockedSpecs 商品上由线路决定、变配时要锁住的规格 code（升序）。与 route_service.ProductPlacements 的
// hidden_specs 同一算法，但不看商品上下架、已删除的商品也算：升降配弹窗给已有实例用。商品没勾线路返回空。
func LockedSpecs(ctx context.Context, productID int64) ([]string, error) {
	out := []string{}
	routes, err := ProductRoutes(ctx, productID)
	if err != nil || len(routes) == 0 {
		return out, err
	}
	pc, err := LoadInstanceProductChannel(ctx, productID)
	if err != nil || pc == nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, r := range routes {
		for _, k := range InjectedKeys(pc, r) {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// ScopeNow 商品当前勾的线路按现在的数据再判一次（下单时、可售范围查询、接入点影响面用）。
// 商品没勾线路返回 (nil, nil, nil)。
func ScopeNow(ctx context.Context, productID int64) (*ProductChannel, []*Info, *ScopeResult, error) {
	routes, err := ProductRoutes(ctx, productID)
	if err != nil || len(routes) == 0 {
		return nil, nil, nil, err
	}
	pc, err := LoadProductChannel(ctx, productID)
	if err != nil || pc == nil {
		return nil, routes, nil, err
	}
	return pc, routes, CheckScope(pc, routes), nil
}

// sortedKeys 规格 map 的键（日志稳定输出用）。
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
