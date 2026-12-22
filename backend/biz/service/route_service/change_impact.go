package route_service

// 修改线路（PUT /admin/routes/:id）、拨开关（PUT …/switches）后的影响面（复查建议修第 2、4 条）：保存成功后随响应返回，**只是提示，不拦、不改任何判定**。
// 前端拿到 notices 非空时弹出来给管理员看。

import (
	"context"
	"fmt"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ChangeImpact 一次线路修改的影响面。
type ChangeImpact struct {
	// ActiveInstances 归在这条线路上、还没终止的实例数
	ActiveInstances int64 `json:"active_instances"`
	// UpstreamParamsChanged 这次改了上游参数；UpstreamAffectedInstances 受影响的实例数（= 线路上未终止的实例）：
	// 它们仍按原来的上游参数运行，规格里记的还是旧值，不会跟着改
	UpstreamParamsChanged     bool  `json:"upstream_params_changed"`
	UpstreamAffectedInstances int64 `json:"upstream_affected_instances"`
	// RetainDaysChanged 这次改了保留天数；RetainDaysEffective 现在这条线路实际用的天数（线路没设 = 全站的）；
	// WillTerminate 按现在的天数，下一轮出账（到期处理）会被终止的实例数：
	// 已过期超过保留期的，和欠费暂停超过保留期的。终止会删上游机器，不可恢复
	RetainDaysChanged   bool  `json:"retain_days_changed"`
	RetainDaysEffective int   `json:"retain_days_effective"`
	WillTerminate       int64 `json:"will_terminate"`
	// RenewClosed 这次把「续费」关了；WillExpire 开着自动续费、已经到期的实例数：下一轮出账不再扣费续上，
	// 而是转成过期并停机（之后按保留天数终止）；AutoRenewInstances 线路上开着自动续费的未终止实例数（以后到期时同样处理）
	RenewClosed        bool  `json:"renew_closed"`
	WillExpire         int64 `json:"will_expire"`
	AutoRenewInstances int64 `json:"auto_renew_instances"`
	// Notices 给管理员看的提示（中文整句）；没有要提示的为空数组
	Notices []string `json:"notices"`
}

// activeInstances 归在线路上、还没终止的实例数（与列表的 active_instances 同口径）。
func activeInstances(ctx context.Context, routeID int64) int64 {
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM service_instance_routes sir JOIN service_instances si ON si.id = sir.service_instance_id
		 WHERE sir.route_id = $1 AND si.deleted_at IS NULL AND si.status <> 4`, routeID).Scan(&n); err != nil {
		if !route_policy.IsUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "route: 统计线路 %d 的实例失败: %v", routeID, err)
		}
		return 0
	}
	return n
}

func sameParams(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// willTerminate 按 days 天的保留期，线路上下一轮出账会被终止的实例数。条件与出账引擎的两条终止 SQL 一致
// （billing_engine 的 queryReapExpired：已过期 status=3 按到期时间和标过期时间里晚的那个；queryOverdueTerminate：欠费的已暂停 status=2
// 按 repo.OverdueRetainFromSQL，从欠费开始算，2.6.3.1 R3-4）。
func willTerminate(ctx context.Context, routeID int64, days int) int64 {
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM service_instance_routes sir JOIN service_instances si ON si.id = sir.service_instance_id
		 WHERE sir.route_id = $1 AND si.deleted_at IS NULL AND (
		       (si.status = 3 AND si.expires_at IS NOT NULL
		        AND GREATEST(si.expires_at, (si.extra->>'expired_since')::timestamptz) < NOW() - make_interval(hours => $2::int * 24))
		    OR (si.status = 2 AND si.billing_status IN ('overdue', 'grace_period')
		        AND si.suspended_at IS NOT NULL AND `+repo.OverdueRetainFromSQL("si", "$3::int")+` < NOW() - make_interval(hours => $2::int * 24)))`,
		routeID, days, GlobalGraceDays(ctx)).Scan(&n); err != nil {
		hlog.CtxWarnf(ctx, "route: 统计线路 %d 会被终止的实例失败: %v", routeID, err)
		return 0
	}
	return n
}

// autoRenewCounts 线路上开着自动续费的实例：已经到期、下一轮出账会处理的（与 billing_cycle_check 挑到期实例的条件一致），
// 和全部未终止的。
func autoRenewCounts(ctx context.Context, routeID int64) (due, all int64) {
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE si.billing_type = 'prepaid' AND si.status IN (1, 2)
		                          AND si.expires_at IS NOT NULL AND si.expires_at <= NOW()),
		       COUNT(*)
		  FROM service_instance_routes sir JOIN service_instances si ON si.id = sir.service_instance_id
		 WHERE sir.route_id = $1 AND si.deleted_at IS NULL AND si.status <> 4 AND si.auto_renew`, routeID).Scan(&due, &all); err != nil {
		hlog.CtxWarnf(ctx, "route: 统计线路 %d 开着自动续费的实例失败: %v", routeID, err)
		return 0, 0
	}
	return
}

func sameDays(a, b *int32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// effectiveRetainDays 线路实际用的保留天数：线路设了、且本构建带保留天数覆盖时用线路的，否则全站的。
func effectiveRetainDays(ctx context.Context, routeDays *int32) int {
	if routeDays != nil && route_policy.RetainDaysEnabled() {
		return int(*routeDays)
	}
	return GlobalRetainDays(ctx)
}

// impactOf 线路保存后的影响面。before 是改之前的线路；params / retain / renew 是保存后的值。
func impactOf(ctx context.Context, id int64, before *route_policy.Info, params map[string]string, retain *int32, renew bool) *ChangeImpact {
	out := &ChangeImpact{Notices: []string{}}
	out.ActiveInstances = activeInstances(ctx, id)
	out.RetainDaysEffective = effectiveRetainDays(ctx, retain)
	if !sameParams(before.UpstreamParams, params) {
		out.UpstreamParamsChanged = true
		out.UpstreamAffectedInstances = out.ActiveInstances
		if out.ActiveInstances > 0 {
			out.Notices = append(out.Notices, fmt.Sprintf(
				"这条线路上还有 %d 台未终止的实例：它们仍按原来的上游参数运行，不会跟着改；以后新购的才用新的上游参数。这些实例变配时，由线路决定的规格只能保持实例现有的值。",
				out.ActiveInstances))
		}
	}
	if !sameDays(before.RetainDays, retain) && route_policy.RetainDaysEnabled() {
		out.RetainDaysChanged = true
		out.WillTerminate = willTerminate(ctx, id, out.RetainDaysEffective)
		if out.WillTerminate > 0 {
			out.Notices = append(out.Notices, fmt.Sprintf(
				"按现在的保留天数（%d 天），这条线路上有 %d 台已过期或欠费暂停的实例超过了保留期：下一轮出账会把它们终止并删除上游机器，不可恢复。不是本意的话，请马上把保留天数改回去。",
				out.RetainDaysEffective, out.WillTerminate))
		}
	}
	if before.AllowRenew && !renew && edition.RouteHas(edition.RouteSwitches) {
		out.RenewClosed = true
		out.WillExpire, out.AutoRenewInstances = autoRenewCounts(ctx, id)
		if out.WillExpire > 0 {
			out.Notices = append(out.Notices, fmt.Sprintf(
				"这条线路上有 %d 台开着自动续费、已经到期的实例：下一轮出账不再自动续费，会转成过期并停机，之后超过保留天数（%d 天）就终止。",
				out.WillExpire, out.RetainDaysEffective))
		}
		if rest := out.AutoRenewInstances - out.WillExpire; rest > 0 {
			out.Notices = append(out.Notices, fmt.Sprintf(
				"这条线路上还有 %d 台开着自动续费的实例：到期时不会自动续费，会转成过期并停机（到期提醒里会写明）。管理员仍可在后台手工续费。",
				rest))
		}
	}
	return out
}
