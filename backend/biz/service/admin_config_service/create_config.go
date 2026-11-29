package admin_config_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminConfigService) CreateConfig(ctx context.Context, c *app.RequestContext, req *admin_config.CreateConfigReq) (*admin_config.CommonResp, int) {
	var resp admin_config.CommonResp

	entityData := utils.Copy[entity.Config](req)

	ok := s.configRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create Config failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
