package route_service

// 选购页「地域 → 可用区 → 线路」：只返回这个客户看得到、这个商品可售的线路。
//
// 只按本地表过滤（product_routes + 线路的启用 / 前台显示 / 可见范围 + 可用区与地域的状态、前台状态），
// 不查上游：上游慢了或断了，选购页照样能打开。
//   - 线路停用、关了「前台显示」、可见范围不包括这个客户（访客只看得到「不限」）→ 不列出；
//   - 可用区 / 地域不是「可用」、可用区「隐藏」→ 整个可用区不列出；
//   - 关了「新购」、可用区「售罄」→ 列出但 purchasable=false（选购页显示「停售」/「售罄」，置灰不让选）。
// 商品没勾任何线路时 enabled=false、regions 为空：前端照旧走原来的「地域」选择。

import (
	"context"
	"sort"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// PlacementRoute 选购页上的一条线路。
type PlacementRoute struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Subtitle string `json:"subtitle"`
	// Purchasable 能不能选；false 时 Reason：new_disabled 停止新购 / sold_out 可用区售罄 /
	// unavailable 暂不可售（可用区或商品换了接入点，和开通位置对不上了，等管理员处理）
	Purchasable bool   `json:"purchasable"`
	Reason      string `json:"reason"`
	// SpecValues 由这条线路决定的规格的值（规格 code → 值，如魔方 V10 的 {"line_id":"59"}）：下单时后端会把它们注入规格。
	// 前端算规格的显示条件（when）、组合规则时按它算（V10 按线路拆带宽档）。只有本来就会注入规格的键，
	// 线路上别的上游参数不带出来；没有时为 {}。
	SpecValues map[string]string `json:"spec_values"`
}

// PlacementZone 选购页上的一个可用区。
type PlacementZone struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	StorefrontStatus string `json:"storefront_status"`
	SoldOut          bool   `json:"sold_out"`
	MaxPurchaseYears int    `json:"max_purchase_years"`
	Requirements     struct {
		RealName    bool `json:"realname"`
		ICP         bool `json:"icp"`
		IPWhitelist bool `json:"ip_whitelist"`
	} `json:"requirements"`
	// RealNameSatisfied 当前登录客户已实名；访客为 null
	RealNameSatisfied *bool            `json:"realname_satisfied"`
	Routes            []PlacementRoute `json:"routes"`
}

// PlacementRegion 选购页上的一个地域。
type PlacementRegion struct {
	ID    int64           `json:"id"`
	Name  string          `json:"name"`
	Zones []PlacementZone `json:"zones"`
}

// Placements 选购页接口的结果。
type Placements struct {
	ProductID int64 `json:"product_id"`
	// Enabled 商品勾了可售线路：选购页按「地域 → 可用区 → 线路」选，下单必须带 route_id
	Enabled bool              `json:"enabled"`
	Regions []PlacementRegion `json:"regions"`
	// HiddenSpecs 由线路决定、选购页不要再让客户选的规格 code（如魔方 V10 的 line_id、data_center_id）
	HiddenSpecs []string `json:"hidden_specs"`
	// Purchasable 新购能不能下：商品所在分类被删 / 停用（含上级停用）时为 false，选购页据此提前提示、
	// 禁用下单；下单、加购、结算接口也会拒（60723，和商品下架同一个码）。
	// 升降配弹窗也调这个接口，已有实例不受影响，不用看这两个字段。
	Purchasable bool `json:"purchasable"`
	// PurchaseBlock 不能新购的原因代码，能下时为空串。目前只有 category_hidden
	PurchaseBlock string `json:"purchase_block"`
}

// PurchaseBlockCategoryHidden 商品所在分类买家看不见（被删 / 停用 / 上级停用）。
const PurchaseBlockCategoryHidden = "category_hidden"

// ProductPlacements 选购页的地域 → 可用区 → 线路树。
func ProductPlacements(ctx context.Context, productID int64, viewer route_policy.Viewer, realNameStatus int16) (*Placements, *Fail) {
	pc, err := route_policy.LoadProductChannel(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if pc == nil {
		return nil, fail(code.RouteProductNotFound)
	}
	// 与商品详情接口同一口径：只给上架的商品（下架 / 维护回 ProductOffline）
	if pc.Status != 1 {
		return nil, fail(code.ProductOffline)
	}
	out := &Placements{ProductID: productID, Regions: []PlacementRegion{}, HiddenSpecs: []string{}, Purchasable: true}
	catHidden, err := product_service.ProductCategoryHidden(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if catHidden {
		out.Purchasable, out.PurchaseBlock = false, PurchaseBlockCategoryHidden
	}
	routes, err := route_policy.ProductRoutes(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if len(routes) == 0 {
		return out, nil
	}
	out.Enabled = true
	hidden := map[string]bool{}
	for _, r := range routes {
		for _, k := range route_policy.InjectedKeys(pc, r) {
			hidden[k] = true
		}
	}
	for k := range hidden {
		out.HiddenSpecs = append(out.HiddenSpecs, k)
	}
	sort.Strings(out.HiddenSpecs)

	// 可用区 / 商品换了接入点以后已经不满足一期限制的线路：下单会被拒，这里先置灰
	broken := map[int64]bool{}
	for _, c := range route_policy.CheckScope(pc, routes).Checks {
		if !c.OK {
			broken[c.RouteID] = true
		}
	}
	g := zone_policy.ReadGlobals(ctx)
	gate := zone_policy.RealNameGateEnabled()
	// 商品「实名要求」（商业版）：设了必须 / 不需要的，各可用区的实名要求都以商品为准
	productRealName := zone_policy.ProductRealNamePolicy(ctx, productID)
	regionIdx := map[int64]int{}
	zoneIdx := map[int64][2]int{}
	for _, r := range routes {
		if r.Status != entity.RouteStatusEnabled || !r.ShowFront || !route_policy.Visible(ctx, r, viewer) {
			continue
		}
		if r.ZoneStatus != 1 || r.RegionStatus != 1 || r.ZoneStorefront == entity.ZoneStorefrontHidden {
			continue
		}
		ri, ok := regionIdx[r.RegionID]
		if !ok {
			out.Regions = append(out.Regions, PlacementRegion{ID: r.RegionID, Name: r.RegionName, Zones: []PlacementZone{}})
			ri = len(out.Regions) - 1
			regionIdx[r.RegionID] = ri
		}
		zi, ok := zoneIdx[r.ZoneID]
		if !ok {
			z := PlacementZone{ID: r.ZoneID, Name: r.ZoneName, StorefrontStatus: r.ZoneStorefront,
				SoldOut: r.ZoneStorefront == entity.ZoneStorefrontSoldOut, Routes: []PlacementRoute{}}
			_ = globals.DB.Pool.QueryRow(ctx, `SELECT max_purchase_years FROM zone_settings WHERE zone_id = $1`, r.ZoneID).
				Scan(&z.MaxPurchaseYears)
			req := zone_policy.ForZone(ctx, r.ZoneID, &g)
			z.Requirements.RealName = zone_policy.ApplyProductRealName(productRealName, req.RealName).Required && gate
			z.Requirements.ICP = req.ICP.Required
			z.Requirements.IPWhitelist = req.IPWhitelist.Required
			if viewer.LoggedIn {
				v := zone_policy.RealNameVerified(realNameStatus)
				z.RealNameSatisfied = &v
			}
			out.Regions[ri].Zones = append(out.Regions[ri].Zones, z)
			zi = [2]int{ri, len(out.Regions[ri].Zones) - 1}
			zoneIdx[r.ZoneID] = zi
		}
		pr := PlacementRoute{ID: r.ID, Name: r.Name, Subtitle: r.Subtitle, Purchasable: true, SpecValues: map[string]string{}}
		for _, k := range route_policy.InjectedKeys(pc, r) {
			pr.SpecValues[k] = r.UpstreamParams[k]
		}
		switch {
		case broken[r.ID]:
			pr.Purchasable, pr.Reason = false, "unavailable"
		case !r.AllowNew:
			pr.Purchasable, pr.Reason = false, "new_disabled"
		case r.ZoneStorefront == entity.ZoneStorefrontSoldOut:
			pr.Purchasable, pr.Reason = false, "sold_out"
		}
		z := &out.Regions[zi[0]].Zones[zi[1]]
		z.Routes = append(z.Routes, pr)
	}
	return out, nil
}

// AdminRouteOption 代客下单弹窗里的一条线路。
type AdminRouteOption struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Subtitle   string `json:"subtitle"`
	ZoneID     int64  `json:"zone_id"`
	ZoneName   string `json:"zone_name"`
	RegionID   int64  `json:"region_id"`
	RegionName string `json:"region_name"`
	Status     int16  `json:"status"`
	ShowFront  bool   `json:"show_front"`
	AllowNew   bool   `json:"allow_new"`
	Visibility int16  `json:"visibility"`
	// SpecValues 由线路决定的规格的值（同选购页）
	SpecValues map[string]string `json:"spec_values"`
	// AdminAllowed 代客下单能不能选它：只有可售范围已经和开通位置对不上（可用区 / 商品换了接入点）时为 false，下单会回 73137
	AdminAllowed bool   `json:"admin_allowed"`
	AdminReason  string `json:"admin_reason"`
	// CustomerBlocked 客户自己买会不会被拦，CustomerBlockCode 是第一条拦下的原因（可见范围不含这个客户 73134 / 停用 73132 /
	// 停止新购 73133 / 可用区暂不能买 73135）。73134 只是给管理员看的原因：客户自己下单时看不到的线路一律回 73131。
	// 代客下单不受这几条限制，订单照建，响应带 route_notice。没传 tenant_id 时可见范围按访客算
	CustomerBlocked     bool   `json:"customer_blocked"`
	CustomerBlockCode   int    `json:"customer_block_code"`
	CustomerBlockReason string `json:"customer_block_reason"`
}

// AdminRouteOptions 代客下单取线路的结果。
type AdminRouteOptions struct {
	ProductID int64 `json:"product_id"`
	// Enabled 商品勾了可售线路：代客下单要选线路（或按规格推断）
	Enabled     bool               `json:"enabled"`
	HiddenSpecs []string           `json:"hidden_specs"`
	List        []AdminRouteOption `json:"list"`
}

// OrderRouteOptions 代客下单取这个商品可售的线路（只读）。有代客下单权限就能取，不需要「可售范围-查看」：
// 权限上登记了替代点（internal/app/route_module.go）。tenantID > 0 时按这个客户算「客户自己买会不会被拦」。
func OrderRouteOptions(ctx context.Context, productID, tenantID int64) (*AdminRouteOptions, *Fail) {
	pc, err := route_policy.LoadProductChannel(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if pc == nil {
		return nil, fail(code.RouteProductNotFound)
	}
	out := &AdminRouteOptions{ProductID: productID, HiddenSpecs: []string{}, List: []AdminRouteOption{}}
	routes, err := route_policy.ProductRoutes(ctx, productID)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	if len(routes) == 0 {
		return out, nil
	}
	out.Enabled = true
	scope := route_policy.CheckScope(pc, routes)
	hidden := map[string]bool{}
	viewer := route_policy.Viewer{TenantID: tenantID, LoggedIn: tenantID > 0}
	for i, r := range routes {
		o := AdminRouteOption{ID: r.ID, Name: r.Name, Subtitle: r.Subtitle, ZoneID: r.ZoneID, ZoneName: r.ZoneName,
			RegionID: r.RegionID, RegionName: r.RegionName, Status: r.Status, ShowFront: r.ShowFront, AllowNew: r.AllowNew,
			Visibility: r.Visibility, SpecValues: map[string]string{}, AdminAllowed: true}
		for _, k := range route_policy.InjectedKeys(pc, r) {
			o.SpecValues[k] = r.UpstreamParams[k]
			hidden[k] = true
		}
		if c := scope.Checks[i]; !c.OK {
			o.AdminAllowed, o.AdminReason = false, c.Reason
		}
		block := func(c int, why string) {
			if !o.CustomerBlocked {
				o.CustomerBlocked, o.CustomerBlockCode, o.CustomerBlockReason = true, c, why
			}
		}
		// 和客户自己下单（route_policy.ResolvePurchase）同一个顺序：可见范围先判
		if !route_policy.Visible(ctx, r, viewer) {
			block(code.RouteNotVisible, "线路的可见范围不包括这个客户")
		}
		if r.Status != entity.RouteStatusEnabled {
			block(code.RouteUnavailable, "线路已停用")
		}
		if !r.AllowNew {
			block(code.RouteNewDisabled, "线路已停止新购")
		}
		if !route_policy.ZoneOnSale(r) {
			block(code.RouteZoneUnavailable, "线路所在的可用区暂不能购买（维护、下线或售罄）")
		}
		out.List = append(out.List, o)
	}
	for k := range hidden {
		out.HiddenSpecs = append(out.HiddenSpecs, k)
	}
	sort.Strings(out.HiddenSpecs)
	return out, nil
}
