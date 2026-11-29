package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *ResourceService) UpdateResourceDomain(ctx context.Context, c *app.RequestContext, req *resource.UpdateResourceDomainReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Id <= 0 {
		return resp, code.ResourceInvalidRequest
	}

	existing := s.resourceRepo.FindResourceDomainByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ResourceDomain not found, id=%v", req.Id)
		return resp, code.ResourceDomainNotFound
	}

	if req.Code != nil && *req.Code != "" && *req.Code != existing.Code {
		if dup := s.resourceRepo.FindResourceDomainByCode(ctx, *req.Code); dup != nil && dup.Id != existing.Id {
			return resp, code.ResourceDomainCodeExists
		}
		existing.Code = *req.Code
	}
	if req.Name != nil && *req.Name != "" {
		existing.Name = *req.Name
	}
	if req.ParentId != nil {
		existing.ParentId = zeronull.Int8(*req.ParentId)
	}
	if req.Region != nil {
		existing.Country = zeronull.Text(*req.Region)
	}
	if req.Zone != nil {
		existing.City = zeronull.Text(*req.Zone)
	}
	if req.Status != nil {
		existing.Status = int16(*req.Status)
	}
	if req.SortOrder != nil {
		existing.SortOrder = int(*req.SortOrder)
	}

	ok := s.resourceRepo.UpdateResourceDomain(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update ResourceDomain failed, id=%v", req.Id)
		return resp, code.ResourceDomainUpdateFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
