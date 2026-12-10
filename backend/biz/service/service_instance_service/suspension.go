package service_instance_service

import (
	"context"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// UpdateSuspendCustomerReason 改已暂停实例的「给客户看的说明」（PUT /api/v1/admin/service-instances/:id/suspend-reason，#100 第 6 项）。
//
// 只改 extra.suspension.text：不碰上游、不改状态、不动管理员内部备注、原因分类和暂停时间照旧。text 去首尾空白，最多
// suspendreason.MaxTextLen 个字（超了回 InvalidRequest）；空串 = 去掉说明，客户看到按原因分类的默认文案。
// 本功能上线前就暂停、没记 extra.suspension 的实例，这次补一份（原因分类按 suspendreason.InferCode 推断）。
// 实例不存在回 ServiceInstanceNotFound，没在暂停中回 ServiceInstanceNotSuspended。
func UpdateSuspendCustomerReason(ctx context.Context, si *entity.ServiceInstance, customerReason string) int {
	if si == nil {
		return code.ServiceInstanceNotFound
	}
	text := strings.TrimSpace(customerReason)
	if utf8.RuneCountInString(text) > suspendreason.MaxTextLen {
		return code.InvalidRequest
	}
	if si.Status != repo.ServiceInstanceStatusSuspended {
		return code.ServiceInstanceNotSuspended
	}
	// 没有 extra.suspension 时补的那一份（text 下面再按入参设）
	base := suspendreason.JSON(suspendreason.InferCode(si.BillingStatus, si.Extra), "")
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		   SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text],
		               CASE WHEN $3::text = '' THEN COALESCE(extra->$2::text, $4::jsonb) - 'text'
		                    ELSE COALESCE(extra->$2::text, $4::jsonb) || jsonb_build_object('text', $3::text) END),
		       updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL AND status = 2`, si.Id, suspendreason.ExtraKey, text, base)
	if err != nil {
		hlog.CtxErrorf(ctx, "service_instance: 改暂停说明失败 id=%d: %v", si.Id, err)
		return code.ServiceInstanceUpdateFailed
	}
	if tag.RowsAffected() == 0 {
		return code.ServiceInstanceNotSuspended // 刚好被解除暂停了
	}
	live.Notify(live.ModuleInstances, si.TenantId, si.Id)
	return code.Success
}

// setSuspensionAfterStatusEdit 管理端通用编辑改了状态以后，跟着记 / 清给客户看的暂停原因（extra.suspension）：
// 从别的状态改成已暂停，记一份管理员暂停（通用文案）；改成已暂停以外的状态，清掉。已经是暂停、又改成暂停的不动（保留原来的原因）。
func setSuspensionAfterStatusEdit(ctx context.Context, id int64, from, to int16) {
	var err error
	switch {
	case to == repo.ServiceInstanceStatusSuspended && from != repo.ServiceInstanceStatusSuspended:
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text], $3::jsonb), updated_at = NOW()
			 WHERE id = $1 AND deleted_at IS NULL AND status = 2`, id, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, ""))
	case to != repo.ServiceInstanceStatusSuspended:
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances SET extra = extra - $2::text, updated_at = NOW()
			 WHERE id = $1 AND deleted_at IS NULL AND status <> 2 AND extra ? $2::text`, id, suspendreason.ExtraKey)
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "service_instance: 编辑改状态后记 / 清暂停原因失败 id=%d: %v", id, err)
	}
}
