package resource_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *ResourceService) UpdateResourceInstance(ctx context.Context, c *app.RequestContext, req *resource.UpdateResourceInstanceReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Id <= 0 {
		return resp, code.ResourceInvalidRequest
	}

	existing := s.resourceRepo.FindResourceInstanceByID(ctx, req.Id)
	if existing == nil {
		return resp, code.ResourceInstanceNotFound
	}

	if req.InstanceId != nil && *req.InstanceId != "" {
		existing.Identifier = *req.InstanceId
	} else if req.Name != nil && *req.Name != "" {
		existing.Identifier = *req.Name
	}

	if req.Status != nil {
		st := int16(*req.Status)
		if _, ok := validInstanceStatuses[st]; !ok {
			return resp, code.ResourceInstanceInvalidStatus
		}
		existing.Status = st
	}

	if req.ServiceInstanceId != nil {
		if *req.ServiceInstanceId > 0 {
			existing.AllocatedTo = zeronull.Int8(*req.ServiceInstanceId)
			now := types.ZeroNullJsonTime(time.Now())
			existing.AllocatedAt = now
			existing.Status = 2 // allocated
		} else {
			// 释放
			existing.AllocatedTo = 0
			now := types.ZeroNullJsonTime(time.Now())
			existing.ReleasedAt = now
			existing.Status = 1 // available
		}
	}

	ok := s.resourceRepo.UpdateResourceInstance(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update ResourceInstance failed, id=%v", req.Id)
		return resp, code.ResourceInstanceUpdateFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
