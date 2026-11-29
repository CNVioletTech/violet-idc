package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// validInstanceStatuses 资源实例允许的 status 值集合（available/allocated/reserved/recycling/error）。
// 1=空闲(available) 2=已分配(allocated) 3=维护(reserved) 4=故障(error) 5=回收中(recycling)
var validInstanceStatuses = map[int16]struct{}{
	1: {}, 2: {}, 3: {}, 4: {}, 5: {},
}

func (s *ResourceService) CreateResourceInstance(ctx context.Context, c *app.RequestContext, req *resource.CreateResourceInstanceReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.PoolId <= 0 || req.Name == "" {
		return resp, code.ResourceInvalidRequest
	}

	pool := s.resourceRepo.FindResourcePoolByID(ctx, req.PoolId)
	if pool == nil {
		return resp, code.ResourceInstancePoolNotFound
	}

	// 容量检查（达到上限禁止再添加）
	used := s.resourceRepo.CountResourceInstanceByPool(ctx, req.PoolId)
	if pool.CapacityTotal > 0 && used >= int64(pool.CapacityTotal) {
		return resp, code.ResourceCapacityExceeded
	}

	identifier := req.Name
	if req.InstanceId != nil && *req.InstanceId != "" {
		identifier = *req.InstanceId
	}

	e := &entity.ResourceInstance{
		PoolId:     req.PoolId,
		Identifier: identifier,
		Status:     1, // 默认 available
	}
	if req.Status != nil {
		st := int16(*req.Status)
		if _, ok := validInstanceStatuses[st]; !ok {
			return resp, code.ResourceInstanceInvalidStatus
		}
		e.Status = st
	}

	ok := s.resourceRepo.CreateResourceInstance(ctx, e)
	if !ok {
		hlog.CtxErrorf(ctx, "create ResourceInstance failed, pool_id=%v identifier=%s", req.PoolId, identifier)
		return resp, code.ResourceInstanceCreateFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
