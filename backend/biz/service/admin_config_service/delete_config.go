package admin_config_service

import (
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminConfigService) DeleteConfig(ctx context.Context, c *app.RequestContext, req *admin_config.DeleteConfigReq) (*admin_config.CommonResp, int) {
	var resp admin_config.CommonResp

	if rejectManagedKey(ctx, req.Key) {
		return &resp, code.ConfigManagedElsewhere
	}
	ok := s.configRepo.Delete(ctx, req.Key)
	if !ok {
		hlog.CtxErrorf(ctx, "delete Config failed, key=%v", req.Key)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
