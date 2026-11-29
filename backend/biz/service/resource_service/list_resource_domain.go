package resource_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListResourceDomain 管理端列出资源域，按 sort_order/id 升序，构造为树形结构。
func (s *ResourceService) ListResourceDomain(ctx context.Context, c *app.RequestContext, req *resource.ListResourceDomainReq) (*resource.ListResourceDomainResp, int) {
	resp := &resource.ListResourceDomainResp{
		List:  []*resource.ResourceDomainInfo{},
		Count: 0,
	}

	repoReq := &repo.ListResourceDomainReq{}
	if req != nil && req.Status != nil {
		repoReq.Status = req.Status
	}

	result := s.resourceRepo.ListResourceDomain(ctx, repoReq)
	if result == nil {
		return resp, code.ResourceSuccess
	}

	flat := make([]*resource.ResourceDomainInfo, 0, len(result.List))
	for i := range result.List {
		flat = append(flat, domainEntityToInfo(&result.List[i]))
	}

	tree := buildResourceDomainTree(flat)
	resp.List = tree
	resp.Count = result.Count
	return resp, code.ResourceSuccess
}

// domainEntityToInfo 把 entity.ResourceDomain 转为 hertz 层的 ResourceDomainInfo。
func domainEntityToInfo(e *entity.ResourceDomain) *resource.ResourceDomainInfo {
	if e == nil {
		return nil
	}
	info := &resource.ResourceDomainInfo{
		Id:        e.Id,
		ParentId:  int64(e.ParentId),
		Name:      e.Name,
		Code:      e.Code,
		Region:    string(e.Country),
		Zone:      string(e.City),
		Status:    int32(e.Status),
		SortOrder: int32(e.SortOrder),
		CreatedAt: time.Time(e.CreatedAt).Format("2006-01-02 15:04:05"),
		UpdatedAt: time.Time(e.UpdatedAt).Format("2006-01-02 15:04:05"),
		Children:  []*resource.ResourceDomainInfo{},
	}
	return info
}

// buildResourceDomainTree 把扁平列表组装为父子树。
// parent_id == 0 视为根节点；找不到父节点的也作为根挂出。
func buildResourceDomainTree(flat []*resource.ResourceDomainInfo) []*resource.ResourceDomainInfo {
	idx := make(map[int64]*resource.ResourceDomainInfo, len(flat))
	for _, n := range flat {
		idx[n.Id] = n
	}
	roots := make([]*resource.ResourceDomainInfo, 0)
	for _, n := range flat {
		if n.ParentId == 0 {
			roots = append(roots, n)
			continue
		}
		if p, ok := idx[n.ParentId]; ok {
			p.Children = append(p.Children, n)
		} else {
			roots = append(roots, n)
		}
	}
	return roots
}
