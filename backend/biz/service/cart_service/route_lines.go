package cart_service

// 购物车带线路（第三步一期）。
//
// 车行上的线路 / 可用区不加列（旧版本对 cart_items 是 RETURNING * + 严格扫描，多一列回滚后就加不了购物车），
// 记在 specs 的内部键 _route_id / _domain_id 里：加购、修改时由服务端写（客户传的同名键先丢掉），
// 线路注入的规格值（魔方 V10 的 line_id）也在这时一并存进车行；
// 结算时读出来、走和直购同一个判定入口 route_policy.ResolvePurchase，再写进订单项快照。
// 旧版本结算时会把 _ 开头的键剔掉，换回旧版本后车里的东西照样能按老商品结算。

import (
	"context"
	"fmt"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func deref64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func copySpecs(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// placeCartItem 加购 / 修改时定下车行的线路与可用区：商品勾了线路的走 ResolvePurchase（新购开关、可见范围
// 当场就拦，客户不用等到结算才知道）；没勾线路的商品只有传了 domain_id 才记（与直购同口径），不传和改造前一样。
func (s *CartService) placeCartItem(ctx context.Context, tid int64, ent *entity.CartItem, routeID, domainID int64) int {
	m := copySpecs(anyToMap(ent.Specs))
	// 修改车行换线路：先去掉原来那条线路注入的值（见下面，它们是服务端存进来的，不是客户选的）
	if prev := route_policy.Int64Of(m[route_policy.SpecKeyRoute]); prev > 0 && prev != routeID {
		route_policy.StripInjected(ctx, ent.ProductId, prev, m)
	}
	delete(m, route_policy.SpecKeyRoute)
	delete(m, route_policy.SpecKeyDomain)
	res, f := route_policy.ResolvePurchase(ctx, route_policy.PurchaseInput{
		ProductID: ent.ProductId, RouteID: routeID, DomainID: domainID, Specs: copySpecs(m),
		Viewer: route_policy.Viewer{TenantID: tid, LoggedIn: true},
	})
	if f != nil {
		return f.Code
	}
	switch {
	case res.Route != nil:
		m[route_policy.SpecKeyRoute] = res.Route.ID
		m[route_policy.SpecKeyDomain] = res.ZoneID
		// 线路注入的规格值（魔方 V10 的 line_id / data_center_id）一并存进车行。选购页把这些规格藏起来了，客户没传；
		// 结算时会按线路当时的值重新注入（以结算时为准），存下来是为了回滚：换回旧版本后，旧版本结算会剔掉 _route_id、
		// 不认识线路，车行里没有 line_id 的话这一单就不带 line_id——必填的被拒，不必填的按上游默认线路开机。
		for k, v := range res.Injected {
			m[k] = v
		}
	case domainID > 0:
		var ok bool
		_ = globals.DB.Pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM resource_domains WHERE id = $1 AND deleted_at IS NULL)`, domainID).Scan(&ok)
		if !ok {
			return code.InvalidDomainId
		}
		m[route_policy.SpecKeyDomain] = domainID
	}
	if len(m) > 0 || ent.Specs != nil {
		ent.Specs = m
	}
	return code.CartSuccess
}

// resolveLineRoute 结算 / 列表时一条车行的线路判定（同直购）。线路推出的可用区、线路名写回 line。
func (s *CartService) resolveLineRoute(ctx context.Context, c *app.RequestContext, item *entity.CartItem, line *CartLine) error {
	if line.Specs == nil {
		line.Specs = map[string]any{}
	}
	routeID := route_policy.Int64Of(line.Specs[route_policy.SpecKeyRoute])
	domainID := route_policy.Int64Of(line.Specs[route_policy.SpecKeyDomain])
	in := route_policy.PurchaseInput{
		ProductID: item.ProductId, RouteID: routeID, Specs: line.Specs,
		Viewer: route_policy.Viewer{TenantID: tenantOf(c), LoggedIn: true},
	}
	// 车行记了线路时，存下来的 _domain_id 是加购时服务端按线路推出来的，不是客户这次传的可用区：
	// 不拿它去和线路现在的可用区比。否则管理员把线路挪到另一个可用区以后，车里原有的行永远 73136，只能删掉重加。
	// （加购 / 修改时客户传的 domain_id 和线路对不上，当场就在 placeCartItem 里拒了。）
	if routeID <= 0 {
		in.DomainID = domainID
	}
	res, f := route_policy.ResolvePurchase(ctx, in)
	// 加购之后商品回到了老模式（可售范围全部取消）：车行上的 _route_id 已经没有意义，忽略它，按没勾线路的商品走，
	// 可用区沿用车行记下的那个。商品还勾着线路、只是不含这一条的，照旧 73131（客户要重新选线路）。
	if f != nil && f.Code == code.RouteNotForProduct && routeID > 0 && !route_policy.HasRoutes(ctx, item.ProductId) {
		hlog.CtxInfof(ctx, "cart: 商品 %d 已没有可售线路，车行 %d 记的线路 %d 忽略，按老模式结算", item.ProductId, item.Id, routeID)
		routeID = 0
		in.RouteID, in.DomainID = 0, domainID
		res, f = route_policy.ResolvePurchase(ctx, in)
	}
	if f != nil {
		return &lineError{code: f.Code, msg: fmt.Sprintf("product %d: 线路判定不通过 route=%d (code=%d)", item.ProductId, routeID, f.Code)}
	}
	if res.Route != nil {
		line.RouteId, line.RouteName = res.Route.ID, res.Route.Name
		line.DomainId, line.DomainName = res.ZoneID, res.Route.ZoneName
		return nil
	}
	if domainID > 0 {
		// 没勾线路的商品：车行上的可用区要真的存在（没删），和直购（create_order 的 domainRepo.FindByID）、加购时同一口径。
		// 新版本加购时查过；但旧版本的加购会原样存客户传的 _ 键——回滚期间或升级前就在车里的行可以带一个伪造的
		// _domain_id，借「带了可用区」跳过全站实名开关，开通时还会把不存在的可用区写到实例上。
		var name string
		if err := globals.DB.Pool.QueryRow(ctx,
			`SELECT name FROM resource_domains WHERE id = $1 AND deleted_at IS NULL`, domainID).Scan(&name); err != nil {
			return &lineError{code: code.InvalidDomainId,
				msg: fmt.Sprintf("product %d: 车行 %d 记的可用区 %d 不存在: %v", item.ProductId, item.Id, domainID, err)}
		}
		line.DomainId, line.DomainName = domainID, name
	}
	return nil
}

// placedBySpecs 车行的规格里记着线路或可用区（加购时选过）。
func placedBySpecs(it *entity.CartItem) bool {
	m := anyToMap(it.Specs)
	return route_policy.Int64Of(m[route_policy.SpecKeyRoute]) > 0 || route_policy.Int64Of(m[route_policy.SpecKeyDomain]) > 0
}

// unplacedProducts 没带可用区也没带线路的商品车行的商品 id（全站实名开关只管它们；老购物车就是全部车行）。
func unplacedProducts(items []entity.CartItem) []int64 {
	var out []int64
	for i := range items {
		if !placedBySpecs(&items[i]) {
			out = append(out, items[i].ProductId)
		}
	}
	return out
}

// cartZoneRealNameGate 带了可用区的车行：按「商品 → 可用区」的实名要求拦（与直购同一条规则；社区版不生效）。
func cartZoneRealNameGate(ctx context.Context, tid, productID, zoneID int64) int {
	t := repo.NewTenantRepo().FindByID(ctx, tid)
	if t == nil {
		return code.CartSuccess
	}
	switch zone_policy.RealNameBlockFor(ctx, productID, zoneID, t.RealNameStatus) {
	case zone_policy.RealNameBlockProduct:
		hlog.CtxInfof(ctx, "cart checkout: 商品 %d 要求实名，租户 %d 未实名（status=%d），拦下", productID, tid, t.RealNameStatus)
		return code.ProductRealNameRequired
	case zone_policy.RealNameBlockZone, zone_policy.RealNameBlockSite:
		hlog.CtxInfof(ctx, "cart checkout: 可用区 %d 要求实名，租户 %d 未实名（status=%d），拦下", zoneID, tid, t.RealNameStatus)
		return code.ZoneRealNameRequired
	}
	return code.CartSuccess
}

// fillLinePlacementNames 车行上有线路 / 可用区编号、却没有名字的（不能结算的车行走 unpricedLine，没经过线路判定），
// 按编号补上线路名和可用区名。线路停用、关了前台显示、甚至被删了，也照样给名字：
// 客户当初是看得到并选了它的，购物车里要能说清「哪一行、哪条线路」不能买了。
//
// 但车行上的 _route_id 不一定是服务端写的：2.5.0.x 的加购会原样存客户传上来的 _ 键，升级前塞进车里的行
// 可以带任意线路编号。所以只给「没删、这个商品勾着、可见范围含这个客户」的线路补名字；
// 别的商品的线路、客户看不到的线路、已删的线路，线路名和可用区名都不补（编号是车行里本来就有的，照旧返回）。
// 整车最多三次查询。
func fillLinePlacementNames(ctx context.Context, tid int64, lines []CartLine) {
	var rids, zids []int64
	for _, l := range lines {
		if l.RouteId > 0 && l.RouteName == "" {
			rids = append(rids, l.RouteId)
		}
		if l.DomainId > 0 && l.DomainName == "" {
			zids = append(zids, l.DomainId)
		}
	}
	if len(rids) == 0 && len(zids) == 0 {
		return
	}
	routes := route_policy.LoadMany(ctx, rids)
	ticked := tickedRoutePairs(ctx, rids)
	viewer := route_policy.Viewer{TenantID: tid, LoggedIn: tid > 0}
	shown := map[int64]bool{} // 线路 id → 对这个客户可见（同一条线路只判一次）
	for id, r := range routes {
		shown[id] = route_policy.Visible(ctx, r, viewer)
	}
	zones := map[int64]string{}
	if len(zids) > 0 && globals.DB != nil && globals.DB.Pool != nil {
		if rows, err := globals.DB.Pool.Query(ctx, `SELECT id, name FROM resource_domains WHERE id = ANY($1)`, zids); err == nil {
			for rows.Next() {
				var id int64
				var n string
				if rows.Scan(&id, &n) == nil {
					zones[id] = n
				}
			}
			rows.Close()
		}
	}
	for i := range lines {
		l := &lines[i]
		if l.RouteId > 0 && l.RouteName == "" {
			r := routes[l.RouteId]
			if r == nil || r.Deleted || !shown[r.ID] || !ticked[[2]int64{l.ProductId, r.ID}] {
				// 不是这个商品的线路、客户看不到、或者已经删了：线路名不补，车行上的可用区也不补名字（多半就是那条线路的可用区）。
				// 已删的线路勾选关系跟着删了，分不清当初是不是这个商品勾着的，一律不补（2.6.3.1 sec-08 残留）：
				// 以前「删了就补」，塞一条对客户可见、已删的别家线路就能拿到它删除前的名字。车行只回编号和原因码。
				continue
			}
			l.RouteName = r.Name
			if l.DomainId == 0 {
				l.DomainId = r.ZoneID
			}
			if l.DomainId == r.ZoneID && l.DomainName == "" {
				l.DomainName = r.ZoneName
			}
		}
		if l.DomainName == "" {
			l.DomainName = zones[l.DomainId]
		}
	}
}

// tickedRoutePairs 这些线路被哪些商品勾着：返回 (商品 id, 线路 id) 的集合。读库失败按「都没勾」处理（只影响补不补名字）。
func tickedRoutePairs(ctx context.Context, routeIDs []int64) map[[2]int64]bool {
	out := map[[2]int64]bool{}
	if len(routeIDs) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT product_id, route_id FROM product_routes WHERE route_id = ANY($1)`, routeIDs)
	if err != nil {
		if !route_policy.IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "cart: 读线路勾选关系失败，车行不补线路名: %v", err)
		}
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pid, rid int64
		if rows.Scan(&pid, &rid) == nil {
			out[[2]int64{pid, rid}] = true
		}
	}
	return out
}
