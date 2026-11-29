package admin_config_service

import (
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminConfigService) GetConfig(ctx context.Context, c *app.RequestContext, req *admin_config.GetConfigReq) (*admin_config.ConfigInfo, int) {
	result := s.configRepo.FindByID(ctx, req.Key)
	if result == nil {
		hlog.CtxWarnf(ctx, "Config not found, key=%v", req.Key)
		return nil, code.NotFound
	}

	return utils.Copy[admin_config.ConfigInfo](result), code.Success
}
