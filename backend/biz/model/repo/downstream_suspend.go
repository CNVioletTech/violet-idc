package repo

// 下游对接系统自己停的机器（extra.suspension.code = downstream）和平台这边的暂停怎么叠在一起。
//
// 一台机器可能同时有两个停的理由：下游自己要停、平台也要停（管理员封停、欠费、流量超额）。下游只能解自己那一个：
//   - 下游恢复（DownstreamUnsuspendServiceInstance）只在标记是 downstream、账单正常时才改得到；
//   - 平台要停的时候机器已经被下游停着的，把标记换成平台的。管理员封停直接换掉（要不要恢复由管理员说了算）；
//     欠费、流量超额换的时候把下游那一份记在 covered 里，付清 / 续上 / 月初以后回到下游自己的暂停，不替下游开机
//     （和以前「下游停着的机器付清账单照旧停着」一样）。
// 旧版本不认识 covered：回滚期间付清的按普通欠费暂停直接恢复运行，不影响别的。

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// suspensionCoveredKey extra.suspension 里的键：被平台的暂停盖住的、下游自己那一份标记（整份原样）。
const suspensionCoveredKey = "covered"

// DownstreamHeldSQL 这台现在是下游自己停着的（a 是 service_instances 的别名）。
func DownstreamHeldSQL(a string) string {
	return `(` + a + `.status = 2 AND COALESCE(` + a + `.extra->'` + suspendreason.ExtraKey + `'->>'code', '') = '` + suspendreason.CodeDownstream + `')`
}

// CoverSuspensionSQL 平台要停的那一句 UPDATE 里 extra 的新值：写上平台的标记（marker 是 jsonb 表达式），
// 正被下游自己停着的把下游那一份记进 covered。SET 里读到的是改之前的 status、extra。
func CoverSuspensionSQL(a, marker string) string {
	return `jsonb_set(COALESCE(` + a + `.extra, '{}'::jsonb), '{` + suspendreason.ExtraKey + `}', ` + marker + ` ||
	        CASE WHEN ` + DownstreamHeldSQL(a) + ` THEN jsonb_build_object('` + suspensionCoveredKey + `', ` + a + `.extra->'` + suspendreason.ExtraKey + `')
	             ELSE '{}'::jsonb END)`
}

// CoveredSuspensionSQL 被盖住的下游标记（jsonb；没有是 NULL）。
func CoveredSuspensionSQL(a string) string {
	return `(` + a + `.extra->'` + suspendreason.ExtraKey + `'->'` + suspensionCoveredKey + `')`
}

// UncoverSuspensionSQL 平台的原因消掉以后：把 extra 表达式 base 里的标记换回被盖住的下游那一份。
func UncoverSuspensionSQL(base string) string {
	return `jsonb_set(` + base + `, '{` + suspendreason.ExtraKey + `}', extra->'` + suspendreason.ExtraKey + `'->'` + suspensionCoveredKey + `')`
}

// SuspensionCovered 这份 extra 的暂停标记下面盖着下游自己的暂停。
func SuspensionCovered(extra map[string]any) bool {
	s, _ := extra[suspendreason.ExtraKey].(map[string]any)
	_, ok := s[suspensionCoveredKey].(map[string]any)
	return ok
}

// DownstreamSuspendServiceInstance 下游对接系统请求暂停：只对运行中的生效，条件写在更新里——
// 读到「运行中」以后、写库之前管理员刚封停（或刚欠费停机、刚过期）的，不能被下游的标记盖掉。
func (r *ServiceInstanceRepoImpl) DownstreamSuspendServiceInstance(ctx context.Context, id int64, note, suspension string) bool {
	return r.execOne(ctx, id, `
		UPDATE service_instances
		   SET status = 2, suspended_at = NOW(), admin_notes = CASE WHEN $2::text <> '' THEN $2::text ELSE admin_notes END,
		       extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{`+suspendreason.ExtraKey+`}', $3::jsonb), updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL AND status = 1`, id, note, suspension)
}

// DownstreamUnsuspendServiceInstance 下游对接系统请求恢复：只解它自己停的（标记是 downstream）、而且账单正常的。
// 管理员封停、欠费、流量超额、迁移来的、没记原因的老暂停都改不到。
func (r *ServiceInstanceRepoImpl) DownstreamUnsuspendServiceInstance(ctx context.Context, id int64) bool {
	return r.execOne(ctx, id, `
		UPDATE service_instances si
		   SET status = 1, suspended_at = NULL, extra = si.extra - '`+suspendreason.ExtraKey+`', updated_at = NOW()
		 WHERE si.id = $1 AND si.deleted_at IS NULL AND `+DownstreamHeldSQL("si")+`
		   AND COALESCE(si.billing_status, 'normal') = 'normal'`, id)
}

func (r *ServiceInstanceRepoImpl) execOne(ctx context.Context, id int64, sql string, args ...any) bool {
	tag, err := globals.DB.Pool.Exec(ctx, sql, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "service_instance: 下游暂停 / 恢复写库失败 id=%d: %v", id, err)
		return false
	}
	if tag.RowsAffected() == 0 {
		return false
	}
	live.Notify(live.ModuleInstances, 0, id)
	return true
}
