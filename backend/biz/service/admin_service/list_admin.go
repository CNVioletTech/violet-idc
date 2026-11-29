package admin_service

import (
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminService) ListAdmin(ctx context.Context, c *app.RequestContext, req *admin.ListAdminReq) (*admin.ListAdminResp, int) {
	var resp admin.ListAdminResp

	repoReq := utils.Copy[repo.AdminFindListReq](req)

	result := s.adminRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin.AdminInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[admin.AdminInfo](result.List)
	fillAdminInfos(resp.List, result.List)
	s.enrichAdminOrgNames(ctx, resp.List, result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
