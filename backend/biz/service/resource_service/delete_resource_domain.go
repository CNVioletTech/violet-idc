package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *ResourceService) DeleteResourceDomain(ctx context.Context, c *app.RequestContext, req *resource.DeleteResourceDomainReq) (*resource.CommonResp, int) {
	resp := &resource.CommonResp{}

	if req == nil || req.Id <= 0 {
		return resp, code.ResourceInvalidRequest
	}

	existing := s.resourceRepo.FindResourceDomainByID(ctx, req.Id)
	if existing == nil {
		return resp, code.ResourceDomainNotFound
	}

	// 包含子资源域则禁止删除
	if children := s.resourceRepo.CountResourceDomainByParent(ctx, req.Id); children > 0 {
		return resp, code.ResourceDomainHasChildren
	}
	// 包含资源池则禁止删除
	if pools := s.resourceRepo.CountResourcePoolByDomain(ctx, req.Id); pools > 0 {
		return resp, code.ResourceDomainHasPools
	}

	ok := s.resourceRepo.DeleteResourceDomain(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete ResourceDomain failed, id=%v", req.Id)
		return resp, code.ResourceDomainDeleteFailed
	}

	resp.Code = 0
	return resp, code.ResourceSuccess
}
