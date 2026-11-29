package admin_organization_service

import (
	"Printf/backend_template/biz/model/hertz/admin_organization"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminOrganizationService) GetOrganization(ctx context.Context, c *app.RequestContext, req *admin_organization.GetOrganizationReq) (*admin_organization.OrganizationInfo, int) {
	result := s.organizationRepo.FindByID(ctx, req.OrganizationId)
	if result == nil {
		return nil, code.RecordNotFound
	}

	// 同 ListOrganization：字段名对不上，utils.Copy 会把整条记录拷成零值
	return toOrganizationInfo(result), code.Success
}
