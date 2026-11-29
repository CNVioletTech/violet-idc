package service_instance_service

import (
	"context"

	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// SetAutoRenewReq 用户自助开关自动续费入参。
type SetAutoRenewReq struct {
	// AutoRenew 1=开启 0=关闭。用 *int32 是为了把"没传"和"传了 0"分开——
	// 传 0 必须真的关掉，而不是被当成零值忽略。
	AutoRenew *int32 `json:"auto_renew"`
}

// SetAutoRenew 用户自助开关实例的自动续费（product-decisions.md §7）。
//
// 此前 auto_renew 只能由管理端 PUT /api/v1/admin/service-instances/:id 改，
// 用户自己开不了；63 台实例只有 2 台开着，低开启率就是这么来的。
//
// 归属：tenant_id 既在 service 层比对，又作为 repo 层 UPDATE 的 WHERE 条件，
// 两道都在 —— 本项目已经出过 5 处越权，这条路径不再只靠"记得校验"。
func (s *ServiceInstanceService) SetAutoRenew(ctx context.Context, c *app.RequestContext, id int64, req *SetAutoRenewReq) (map[string]any, int) {
	tid := tenantIDFromCtx(c)
	if tid <= 0 {
		return nil, code.ServiceInstanceForbidden
	}
	if id <= 0 || req == nil || req.AutoRenew == nil {
		return nil, code.ServiceInstanceUpdateFailed
	}
	on := *req.AutoRenew == 1

	existing := s.service_instanceRepo.FindByID(ctx, id)
	// 不是自己的实例一律按"不存在"回，不泄露他人实例是否存在
	if existing == nil || existing.TenantId != tid {
		return nil, code.ServiceInstanceNotFound
	}
	// 已终止的实例开自动续费没有意义，且会让用户误以为还会自动扣费
	if existing.Status == 4 {
		return nil, code.ServiceInstanceTerminated
	}

	if !s.service_instanceRepo.SetAutoRenew(ctx, id, tid, on) {
		hlog.CtxErrorf(ctx, "SetAutoRenew failed: si=%d tenant=%d on=%v", id, tid, on)
		return nil, code.ServiceInstanceUpdateFailed
	}
	hlog.CtxInfof(ctx, "SetAutoRenew: si=%d tenant=%d auto_renew=%v", id, tid, on)
	return map[string]any{"id": id, "auto_renew": *req.AutoRenew}, code.ServiceInstanceSuccess
}
