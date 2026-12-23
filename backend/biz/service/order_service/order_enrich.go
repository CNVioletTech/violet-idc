package order_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/speckeys"

	"google.golang.org/protobuf/types/known/structpb"
)

// enrichOrderInfo 从订单项补齐商品与规格：orders 表本身不存 product/specs，
// 它们在 order_items 的快照列里，不补则详情/列表的商品与规格恒为空。
// 单商品订单取第一条订单项即可。
//
// 只给详情接口用（GetOrder / AdminGetOrder / 管理端按单号精确查询），
// 这些路径本来就只有一条订单。列表接口必须走 enrichOrderInfos，
// 一页 N 行在这里循环就是 N+1。
//
// row 是拷贝的源实体，用于回填名字对不上、被泛型拷贝丢掉的列（见 fillOrderInfo）。
func enrichOrderInfo(ctx context.Context, orderRepo repo.OrderRepo, info *order.OrderInfo, row *entity.Order) {
	fillOrderInfo(info, row)
	if info == nil || info.Id <= 0 {
		return
	}
	applyOrderItem(info, orderRepo.FindItemsByOrderId(ctx, info.Id))
	applyExtSummaries(ctx, []*order.OrderInfo{info}) // 纯非商品订单（域名等）的展示名
	applyOrderPlacements(ctx, []*order.OrderInfo{info})
	applyVoucherHold(ctx, []*order.OrderInfo{info})
}

// enrichOrderInfos 批量补齐一整页订单的商品与规格，语义与 enrichOrderInfo 逐行调用完全一致。
//
// 之前列表接口是逐行 FindItemsByOrderId，实测 limit=50 打出 50 条
// `SELECT * FROM order_items WHERE order_id = $1`（limit 上限 200 → 200 条）。
// 这里先收集整页 order_id，一次 = ANY(?) 取回全部明细再按 order_id 分组回填，
// SQL 条数固定为 1，与行数无关。
//
// 分组后组内顺序由仓储层的 `ORDER BY order_id ASC, id ASC` 保证：
// 取 items[0] 的语义依赖这个顺序，见 FindItemsByOrderIds 的注释。
//
// infos 与 rows 必须同序等长（utils.ArrCopyPtr 的输出满足），长度对不上直接返回：
// 错位回填会把 A 订单的商品名挂到 B 订单上，比不补更糟。
func enrichOrderInfos(ctx context.Context, orderRepo repo.OrderRepo, infos []*order.OrderInfo, rows []entity.Order) {
	if len(infos) != len(rows) {
		return
	}
	ids := make([]int64, 0, len(infos))
	for i := range infos {
		fillOrderInfo(infos[i], &rows[i])
		if infos[i] != nil && infos[i].Id > 0 {
			ids = append(ids, infos[i].Id)
		}
	}
	itemsByOrder := orderRepo.FindItemsByOrderIds(ctx, ids)
	for _, info := range infos {
		if info == nil || info.Id <= 0 {
			continue
		}
		applyOrderItem(info, itemsByOrder[info.Id])
	}
	applyExtSummaries(ctx, infos) // 纯非商品订单（域名等）的展示名
	applyOrderPlacements(ctx, infos)
	applyVoucherHold(ctx, infos)
}

// applyOrderPlacements 订单上显示地域 / 可用区 / 线路（第三步一期）：首条明细快照里的 _domain_id / _route_id
// 已由 applyOrderItem 放进 DomainId / RouteId；续费、变配单的快照里没有线路，取所属实例的线路。整页固定三四次查询。
func applyOrderPlacements(ctx context.Context, infos []*order.OrderInfo) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	var siIDs, zoneIDs, routeIDs []int64
	for _, info := range infos {
		if info == nil {
			continue
		}
		if info.RouteId == 0 && info.ServiceInstanceId > 0 {
			siIDs = append(siIDs, info.ServiceInstanceId)
		}
	}
	instRoutes := route_policy.InstanceRouteIDs(ctx, siIDs)
	for _, info := range infos {
		if info == nil {
			continue
		}
		if info.RouteId == 0 && info.ServiceInstanceId > 0 {
			info.RouteId = instRoutes[info.ServiceInstanceId]
		}
		if info.RouteId > 0 {
			routeIDs = append(routeIDs, info.RouteId)
		}
		if info.DomainId > 0 {
			zoneIDs = append(zoneIDs, info.DomainId)
		}
	}
	routes := route_policy.LoadMany(ctx, routeIDs)
	type zinfo struct {
		name, region string
		regionID     int64
	}
	zones := map[int64]zinfo{}
	if len(zoneIDs) > 0 {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT z.id, z.name, COALESCE(g.id, 0), COALESCE(g.name, '')
			  FROM resource_domains z LEFT JOIN resource_domains g ON g.id = z.parent_id
			 WHERE z.id = ANY($1)`, zoneIDs)
		if err == nil {
			for rows.Next() {
				var id, gid int64
				var n, gn string
				if rows.Scan(&id, &n, &gid, &gn) == nil {
					zones[id] = zinfo{name: n, region: gn, regionID: gid}
				}
			}
			rows.Close()
		}
	}
	for _, info := range infos {
		if info == nil {
			continue
		}
		if r := routes[info.RouteId]; r != nil {
			info.RouteName = r.Name
			if info.DomainId == 0 {
				info.DomainId = r.ZoneID
				info.DomainName, info.RegionId, info.RegionName = r.ZoneName, r.RegionID, r.RegionName
			}
		}
		if z, ok := zones[info.DomainId]; ok {
			info.DomainName = z.name
			if z.regionID > 0 {
				info.RegionId, info.RegionName = z.regionID, z.region
			} else {
				info.RegionId, info.RegionName = info.DomainId, z.name
			}
		}
	}
}

// applyOrderItem 把订单首条明细上的字段回填到 OrderInfo。
// 单条与批量两条路径共用，避免哪天只改了一边导致列表与详情返回不一致。
func applyOrderItem(info *order.OrderInfo, items []entity.OrderItem) {
	if info == nil || len(items) == 0 {
		return
	}
	it := items[0]
	info.ProductId = it.ProductId
	info.ProductName = it.ProductName
	info.Quantity = int32(it.Quantity)
	// service_instance_id / billing_type / billing_cycle 也只存在于订单项上，
	// 跟 product 一样是「orders 表没有、order_items 有」，之前漏补：
	// 实测库里 order_items(order_id=57) 首条是 service_instance_id=147、
	// billing_type='prepaid'、billing_cycle='monthly'，而订单详情返回
	// service_instance_id=0、billing_type=0、billing_cycle=0
	info.ServiceInstanceId = int64(it.ServiceInstanceId)
	info.BillingType = orderBillingTypeCode(it.BillingType)
	info.BillingCycle = orderBillingCycleCode(string(it.BillingCycle))
	if m, ok := any(it.SpecsSnapshot).(map[string]any); ok && len(m) > 0 {
		// 可用区、线路在快照的内部键里，取出来放进单独的字段（名字在 applyOrderPlacements 里补）
		info.DomainId = route_policy.Int64Of(m[route_policy.SpecKeyDomain])
		info.RouteId = route_policy.Int64Of(m[route_policy.SpecKeyRoute])
		// 返回给外面的规格去掉 _route_id / _domain_id 等内部键，库里的快照不动；
		// _addons（增值服务明细）是已发布开发者文档里的字段、没有替代，保留
		if pub := speckeys.Response(m); len(pub) > 0 {
			if st, err := structpb.NewStruct(pub); err == nil {
				info.Specs = st
			}
		}
	}
}

// enrichOrderIdentities 补齐管理端订单列表的租户名与归属用户。
//
// orders 只存 tenant_id，不补则运营翻单看到的是 "#311" 而不是公司名，
// 想知道是谁的单必须另开租户页面查。orders 没有 user_id 列，
// 归属用户经 tenants.user_id 反查（uk_tenants_user_id 是唯一索引，一个用户至多一个租户，
// 反查是 1:1 不会放大行数）。
//
// 整页只多一次查询，行数再多也不变（见 repo.EnrichTenantIdentity）。
func enrichOrderIdentities(ctx context.Context, infos []*order.OrderInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *order.OrderInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *order.OrderInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
			i.UserId = id.UserId
			i.Username = id.Username
		})
}
