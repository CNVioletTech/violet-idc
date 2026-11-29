package resource_service

import (
	"Printf/backend_template/biz/model/repo"
	"context"
	"strconv"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *ResourceService) CreateResourcePool(ctx context.Context, c *app.RequestContext, req *resource.CreateResourcePoolReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.DomainId <= 0 || req.Name == "" || req.Code == "" || req.ResourceType == "" {
		return resp, code.ResourceInvalidRequest
	}

	// 资源域必须存在
	domain := s.resourceRepo.FindResourceDomainByID(ctx, req.DomainId)
	if domain == nil {
		return resp, code.ResourcePoolDomainNotFound
	}

	// resource_type 字符串 → cloud_resource_types.id（外键要求）
	crt := repo.NewCloudResourceTypeRepo().FindByCode(ctx, req.ResourceType)
	if crt == nil {
		return resp, code.ResourceInvalidRequest
	}

	e := &entity.ResourcePool{
		DomainId:         req.DomainId,
		ResourceTypeId:   crt.Id,
		Name:             req.Name,
		CapacityTotal:    0,
		CapacityUsed:     0,
		CapacityReserved: 0,
		ThresholdAlert:   80,
		Status:           1,
	}
	if req.TotalCapacity != nil && *req.TotalCapacity != "" {
		v, err := strconv.Atoi(*req.TotalCapacity)
		if err != nil || v < 0 {
			return resp, code.ResourcePoolInvalidCapacity
		}
		e.CapacityTotal = v
	}
	if req.Status != nil {
		e.Status = int16(*req.Status)
	}

	ok := s.resourceRepo.CreateResourcePool(ctx, e)
	if !ok {
		hlog.CtxErrorf(ctx, "create ResourcePool failed, name=%s", req.Name)
		return resp, code.ResourcePoolCreateFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
