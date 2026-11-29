package admin_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminService) GetAdmin(ctx context.Context, c *app.RequestContext, req *admin.GetAdminReq) (*admin.AdminInfo, int) {
	// Find entity by ID
	result := s.adminRepo.FindByID(ctx, req.Id)
	if result == nil {
		return nil, code.RecordNotFound
	}

	info := utils.Copy[admin.AdminInfo](result)
	fillAdminInfo(info, result)
	s.enrichAdminOrgNames(ctx, []*admin.AdminInfo{info}, []entity.Admin{*result})
	return info, code.Success
}
