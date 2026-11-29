package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *ResourceService) DeleteResourceInstance(ctx context.Context, c *app.RequestContext, req *resource.DeleteResourceInstanceReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Id <= 0 {
		return resp, code.ResourceInvalidRequest
	}

	existing := s.resourceRepo.FindResourceInstanceByID(ctx, req.Id)
	if existing == nil {
		return resp, code.ResourceInstanceNotFound
	}

	// 已分配的实例禁止直接删除（应先回收）
	if int64(existing.AllocatedTo) > 0 {
		return resp, code.ResourceInstanceAlreadyAllocated
	}

	ok := s.resourceRepo.DeleteResourceInstance(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete ResourceInstance failed, id=%v", req.Id)
		return resp, code.ResourceInstanceDeleteFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
