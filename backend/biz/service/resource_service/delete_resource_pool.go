package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *ResourceService) DeleteResourcePool(ctx context.Context, c *app.RequestContext, req *resource.DeleteResourcePoolReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Id <= 0 {
		return resp, code.ResourceInvalidRequest
	}

	existing := s.resourceRepo.FindResourcePoolByID(ctx, req.Id)
	if existing == nil {
		return resp, code.ResourcePoolNotFound
	}

	if instances := s.resourceRepo.CountResourceInstanceByPool(ctx, req.Id); instances > 0 {
		return resp, code.ResourcePoolHasInstances
	}

	ok := s.resourceRepo.DeleteResourcePool(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete ResourcePool failed, id=%v", req.Id)
		return resp, code.ResourcePoolDeleteFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
