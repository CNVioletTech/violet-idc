package service_instance_service

// 实例上显示地域 / 可用区 / 线路（第三步一期）。实例的线路记在 service_instance_routes，可用区是
// service_instances.domain_id，地域是可用区的上级。后台和客户控制台都看得到；手工交付的商品
// （没有开通渠道，主人 2026-12-03 定：不限可用区）待手工开通时，管理员就照这里的线路去开机。

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// enrichInstancePlacements 批量补齐可用区名、地域、线路（整页三次查询，与行数无关）。
func enrichInstancePlacements(ctx context.Context, infos []*service_instance.ServiceInstanceInfo) {
	if len(infos) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	ids := make([]int64, 0, len(infos))
	for _, i := range infos {
		if i != nil {
			ids = append(ids, i.Id)
		}
	}
	routeOf := route_policy.InstanceRouteIDs(ctx, ids)
	rids := make([]int64, 0, len(routeOf))
	for _, r := range routeOf {
		rids = append(rids, r)
	}
	routes := route_policy.LoadMany(ctx, rids)
	// 可用区 → (名称, 地域 id, 地域名)
	zids := []int64{}
	for _, i := range infos {
		if i != nil && i.DomainId > 0 {
			zids = append(zids, i.DomainId)
		}
	}
	type zinfo struct {
		name, region string
		regionID     int64
	}
	zones := map[int64]zinfo{}
	if len(zids) > 0 {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT z.id, z.name, COALESCE(g.id, 0), COALESCE(g.name, '')
			  FROM resource_domains z LEFT JOIN resource_domains g ON g.id = z.parent_id
			 WHERE z.id = ANY($1)`, zids)
		if err != nil {
			hlog.CtxWarnf(ctx, "instances: 补可用区名失败: %v", err)
		} else {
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
	for _, i := range infos {
		if i == nil {
			continue
		}
		if z, ok := zones[i.DomainId]; ok {
			i.DomainName = z.name
			// 老数据里没有上级的资源域（地域本身被选作「地域」）：地域就是它自己
			if z.regionID > 0 {
				i.RegionId, i.RegionName = z.regionID, z.region
			} else {
				i.RegionId, i.RegionName = i.DomainId, z.name
			}
		}
		if rid := routeOf[i.Id]; rid > 0 {
			i.RouteId = rid
			if r := routes[rid]; r != nil {
				i.RouteName = r.Name
				if i.DomainId == 0 { // 实例没记可用区（归线路时可用区不一致被跳过的不会到这里），用线路的
					i.DomainId, i.DomainName = r.ZoneID, r.ZoneName
					i.RegionId, i.RegionName = r.RegionID, r.RegionName
				}
			}
		}
	}
}

func itoaArg(n int) string { return "$" + strconv.Itoa(n) }
