package admin_organization_service

import (
	"Printf/backend_template/biz/model/hertz/admin_organization"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminOrganizationService) DeleteOrganization(ctx context.Context, c *app.RequestContext, req *admin_organization.DeleteOrganizationReq) (*admin_organization.CommonResp, int) {
	var resp admin_organization.CommonResp

	ok := s.organizationRepo.Delete(ctx, req.OrganizationId)
	if !ok {
		return nil, code.DeleteFailed
	}

	return &resp, code.Success
}
