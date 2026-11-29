package admin_organization_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_organization"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *AdminOrganizationService) CreateOrganization(ctx context.Context, c *app.RequestContext, req *admin_organization.CreateOrganizationReq) (*admin_organization.CommonResp, int) {
	var resp admin_organization.CommonResp

	entityData := utils.Copy[entity.Organization](req)

	// 字段对齐：HTTP 层是 organizationName/organizationCode/organizationFullName，
	// entity 是 Name/Code/FullName，utils.Copy 名字对不上会静默丢弃。
	// code 上有唯一索引 uk_organizations_code，丢弃后第一条写成空串、后续全部创建失败
	entityData.Name = req.OrganizationName
	entityData.Code = req.OrganizationCode
	entityData.FullName = zeronull.Text(req.GetOrganizationFullName())

	ok := s.organizationRepo.Create(ctx, entityData)
	if !ok {
		return nil, code.CreateFailed
	}

	return &resp, code.Success
}
