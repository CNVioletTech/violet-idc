package route_service

// 接入点影响面里的线路（第三步把线路也算进去）：
//   - 绑定这个接入点的可用区里有哪些线路（停了接入点，这些线路上的新单开不出来）；
//   - 哪些商品的可售范围和这个接入点有关（商品选了它，或者勾的线路所在可用区绑了它），
//     逐个标出它们现在是否仍满足一期的开通位置限制、不满足的原因——管理员在后台就能看到，
//     不用等客户下单失败才发现。

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ImpactRoute 影响面里的一条线路。
type ImpactRoute struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	ZoneID   int64  `json:"zone_id"`
	ZoneName string `json:"zone_name"`
	Status   int16  `json:"status"`
	AllowNew bool   `json:"allow_new"`
	// ProductCount 勾了它的商品数；ActiveInstances 归在它上面、没终止的实例数
	ProductCount    int64 `json:"product_count"`
	ActiveInstances int64 `json:"active_instances"`
}

// ImpactScopeProduct 可售范围和这个接入点有关的商品。
type ImpactScopeProduct struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status int16  `json:"status"`
	// ScopeOK 勾的线路现在是否全部满足限制；Problems 不满足的线路与原因
	ScopeOK  bool     `json:"scope_ok"`
	Problems []string `json:"problems"`
}

// EndpointImpact 接入点影响面里线路的部分。读失败返回空并记日志（影响面不因此整页报错）。
func EndpointImpact(ctx context.Context, endpointID int64) ([]ImpactRoute, []ImpactScopeProduct) {
	routes, products := []ImpactRoute{}, []ImpactScopeProduct{}
	if endpointID <= 0 || !dbReady() {
		return routes, products
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT r.id FROM routes r JOIN zone_settings zs ON zs.zone_id = r.zone_id
		 WHERE r.deleted_at IS NULL AND zs.endpoint_id = $1 ORDER BY r.zone_id, r.sort_order, r.id`, endpointID)
	if err != nil {
		if !route_policy.IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "route: 影响面查线路失败: %v", err)
		}
		return routes, products
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	infos := route_policy.LoadMany(ctx, ids)
	counts := usageCounts(ctx, ids)
	for _, id := range ids {
		if in := infos[id]; in != nil {
			routes = append(routes, ImpactRoute{ID: id, Name: in.Name, ZoneID: in.ZoneID, ZoneName: in.ZoneName,
				Status: in.Status, AllowNew: in.AllowNew, ProductCount: counts[id][0], ActiveInstances: counts[id][1]})
		}
	}
	// 和这个接入点有关的、勾了线路的商品
	prows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT p.id FROM products p JOIN product_routes pr ON pr.product_id = p.id
		  LEFT JOIN routes r ON r.id = pr.route_id AND r.deleted_at IS NULL
		  LEFT JOIN zone_settings zs ON zs.zone_id = r.zone_id
		 WHERE p.deleted_at IS NULL
		   AND (p.provision_params->>'endpoint_id' = $1::text OR zs.endpoint_id = $2)
		 ORDER BY p.id`, strconv.FormatInt(endpointID, 10), endpointID)
	if err != nil {
		hlog.CtxWarnf(ctx, "route: 影响面查商品失败: %v", err)
		return routes, products
	}
	var pids []int64
	for prows.Next() {
		var id int64
		if prows.Scan(&id) == nil {
			pids = append(pids, id)
		}
	}
	prows.Close()
	for _, pid := range pids {
		pc, rs, res, err := route_policy.ScopeNow(ctx, pid)
		if err != nil || pc == nil || res == nil {
			continue
		}
		ip := ImpactScopeProduct{ID: pid, Name: pc.Name, Status: pc.Status, ScopeOK: res.OK, Problems: []string{}}
		for i, c := range res.Checks {
			if !c.OK {
				ip.Problems = append(ip.Problems, "「"+rs[i].Name+"」"+c.Reason)
			}
		}
		products = append(products, ip)
	}
	return routes, products
}
