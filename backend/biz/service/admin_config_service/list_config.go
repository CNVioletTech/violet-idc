package admin_config_service

import (
	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminConfigService) ListConfig(ctx context.Context, c *app.RequestContext, req *admin_config.ListConfigReq) (*admin_config.ListConfigResp, int) {
	var resp admin_config.ListConfigResp

	repoReq := utils.Copy[repo.ConfigFindListReq](req)

	result := s.configRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_config.ConfigInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[admin_config.ConfigInfo](result.List)
	if license.DemoMode() {
		for _, item := range resp.List {
			if item != nil && item.Key == "admin.entry_code" {
				item.Value = "******"
			}
		}
	}
	resp.Count = result.Count
	return &resp, code.Success
}
