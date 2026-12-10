package service_instance_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// AdminUpdateServiceInstance 管理端更新服务实例（部分字段）
func (s *ServiceInstanceService) AdminUpdateServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminUpdateServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for update, id=%v", req.Id)
		return &resp, code.ServiceInstanceNotFound
	}

	patch := &entity.ServiceInstance{Id: req.Id}
	if req.Status != nil {
		patch.Status = int16(*req.Status)
	}
	if req.Remark != nil {
		patch.AdminNotes = zeronull.Text(*req.Remark)
	}
	if req.Extra != nil {
		patch.Extra = req.Extra.AsMap()
	}

	ok := s.service_instanceRepo.AdminUpdateServiceInstance(ctx, patch)
	if !ok {
		hlog.CtxErrorf(ctx, "update ServiceInstance failed, id=%v", req.Id)
		return &resp, code.ServiceInstanceUpdateFailed
	}
	// 通用编辑也能直接改状态（后台界面不用，接口能调）：改成已暂停算管理员暂停，客户看到通用文案；改成别的状态清掉暂停原因
	// （#100，见 pkg/suspendreason）。0 = 没改状态（patch 里 0 不落库）。
	if req.Status != nil && *req.Status != 0 {
		setSuspensionAfterStatusEdit(ctx, req.Id, existing.Status, int16(*req.Status))
	}

	// auto_renew 单独走 SetAutoRenew：entity 里它是普通 bool，塞进 patch 后
	// false 与「没传」不可区分，AdminUpdateServiceInstance 因此只能开、关不掉。
	// 「用户是否要改这个字段」只有这里的 req.AutoRenew != nil 知道。
	if req.AutoRenew != nil {
		if !s.service_instanceRepo.SetAutoRenew(ctx, req.Id, existing.TenantId, *req.AutoRenew == 1) {
			hlog.CtxErrorf(ctx, "set auto_renew failed, id=%v", req.Id)
			return &resp, code.ServiceInstanceUpdateFailed
		}
	}

	return &resp, code.Success
}
