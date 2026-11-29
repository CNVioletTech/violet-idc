package resource_service

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *ResourceService) UpdateResourcePool(ctx context.Context, c *app.RequestContext, req *resource.UpdateResourcePoolReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Id <= 0 {
		return resp, code.ResourceInvalidRequest
	}

	existing := s.resourceRepo.FindResourcePoolByID(ctx, req.Id)
	if existing == nil {
		return resp, code.ResourcePoolNotFound
	}

	if req.DomainId != nil {
		if *req.DomainId <= 0 {
			return resp, code.ResourceInvalidRequest
		}
		if domain := s.resourceRepo.FindResourceDomainByID(ctx, *req.DomainId); domain == nil {
			return resp, code.ResourcePoolDomainNotFound
		}
		existing.DomainId = *req.DomainId
	}
	if req.Name != nil && *req.Name != "" {
		existing.Name = *req.Name
	}
	if req.TotalCapacity != nil && *req.TotalCapacity != "" {
		v, err := strconv.Atoi(*req.TotalCapacity)
		if err != nil || v < 0 || v < existing.CapacityUsed {
			return resp, code.ResourcePoolInvalidCapacity
		}
		existing.CapacityTotal = v
	}
	if req.Status != nil {
		existing.Status = int16(*req.Status)
	}

	ok := s.resourceRepo.UpdateResourcePool(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update ResourcePool failed, id=%v", req.Id)
		return resp, code.ResourcePoolUpdateFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
