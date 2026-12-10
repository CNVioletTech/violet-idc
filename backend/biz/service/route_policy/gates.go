package route_policy

// 已买实例的续费、升级开关与保留天数。
//
// 线路关了「续费」：客户手动续费、续费试算、自动续费（到期按没开自动续费处理：置过期并停机）都拦，
// 到期提醒里写明；管理员后台续费（AdminRenewServiceInstance）不走这里，不拦。
// 线路关了「升级」：客户的升级下单与升级试算拦；降级不拦。
// 没归线路的实例（老实例）开关不管它、保留天数走全站，与改造前一致。

import (
	"context"

	"Printf/backend_template/pkg/edition"
)

// RenewBlocked 实例所在线路关了续费。返回线路（便于写日志 / 提醒），没拦时为 nil。
func RenewBlocked(ctx context.Context, instanceID int64) *Info {
	if !edition.RouteHas(edition.RouteSwitches) {
		return nil
	}
	if r := InstanceRoute(ctx, instanceID); r != nil && !r.AllowRenew {
		return r
	}
	return nil
}

// UpgradeBlocked 实例所在线路关了升级。
func UpgradeBlocked(ctx context.Context, instanceID int64) *Info {
	if !edition.RouteHas(edition.RouteSwitches) {
		return nil
	}
	if r := InstanceRoute(ctx, instanceID); r != nil && !r.AllowUpgrade {
		return r
	}
	return nil
}

// RenewBlockedSet 批量：哪些实例所在的线路关了续费（实例 → 线路名）。出账引擎、到期提醒用。
func RenewBlockedSet(ctx context.Context, instanceIDs []int64) map[int64]string {
	out := map[int64]string{}
	if !edition.RouteHas(edition.RouteSwitches) {
		return out
	}
	byInst := InstanceRouteIDs(ctx, instanceIDs)
	if len(byInst) == 0 {
		return out
	}
	ids := make([]int64, 0, len(byInst))
	for _, r := range byInst {
		ids = append(ids, r)
	}
	routes := LoadMany(ctx, ids)
	for si, rid := range byInst {
		if r := routes[rid]; r != nil && !r.Deleted && !r.AllowRenew {
			out[si] = r.Name
		}
	}
	return out
}

// RetainDaysEnabled 线路上的保留天数覆盖在本构建是否生效。
func RetainDaysEnabled() bool { return edition.RouteHas(edition.RouteRetainDays) }
