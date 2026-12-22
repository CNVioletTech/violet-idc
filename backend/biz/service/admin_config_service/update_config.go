package admin_config_service

import (
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminConfigService) UpdateConfig(ctx context.Context, c *app.RequestContext, req *admin_config.UpdateConfigReq) (*admin_config.CommonResp, int) {
	var resp admin_config.CommonResp

	if rejectManagedKey(ctx, req.Key) {
		return &resp, code.ConfigManagedElsewhere
	}
	existing := s.configRepo.FindByID(ctx, req.Key)
	if existing == nil {
		hlog.CtxWarnf(ctx, "Config not found for update, key=%v", req.Key)
		return &resp, code.NotFound
	}

	utils.CopyInto(existing, req)

	ok := s.configRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update Config failed, key=%v", req.Key)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
