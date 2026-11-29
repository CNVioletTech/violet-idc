package admin_organization_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/admin_organization"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *AdminOrganizationService) UpdateOrganization(ctx context.Context, c *app.RequestContext, req *admin_organization.UpdateOrganizationReq) (*admin_organization.CommonResp, int) {
	var resp admin_organization.CommonResp

	existing := s.organizationRepo.FindByID(ctx, req.OrganizationId)
	if existing == nil {
		return nil, code.RecordNotFound
	}

	utils.CopyInto(existing, req)
	// 同 CreateOrganization 的字段对齐问题：CopyInto 同样搬不动这三个字段。
	// 与 CopyInto 的「跳过零值」语义保持一致，空串视为不改
	if req.OrganizationName != nil && *req.OrganizationName != "" {
		existing.Name = *req.OrganizationName
	}
	if req.OrganizationCode != nil && *req.OrganizationCode != "" {
		existing.Code = *req.OrganizationCode
	}
	if req.OrganizationFullName != nil && *req.OrganizationFullName != "" {
		existing.FullName = zeronull.Text(*req.OrganizationFullName)
	}

	ok := s.organizationRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}

	return &resp, code.Success
}
