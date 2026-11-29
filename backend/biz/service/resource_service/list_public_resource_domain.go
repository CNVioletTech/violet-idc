package resource_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPublicResourceDomain 用户端：仅返回 status=1 的资源域，输出树形结构。
func (s *ResourceService) ListPublicResourceDomain(ctx context.Context, c *app.RequestContext, req *resource.ListPublicResourceDomainReq) (*resource.ListResourceDomainResp, int) {
	resp := &resource.ListResourceDomainResp{
		List:  []*resource.ResourceDomainInfo{},
		Count: 0,
	}

	repoReq := &repo.ListPublicResourceDomainReq{}
	if req != nil && req.Region != nil {
		repoReq.Region = req.Region
	}

	result := s.resourceRepo.ListPublicResourceDomain(ctx, repoReq)
	if result == nil {
		return resp, code.ResourceSuccess
	}

	flat := make([]*resource.ResourceDomainInfo, 0, len(result.List))
	for i := range result.List {
		flat = append(flat, domainEntityToInfo(&result.List[i]))
	}

	resp.List = buildResourceDomainTree(flat)
	resp.Count = result.Count
	return resp, code.ResourceSuccess
}
