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

func (s *ResourceService) ListResourceInstance(ctx context.Context, c *app.RequestContext, req *resource.ListResourceInstanceReq) (*resource.ListResourceInstanceResp, int) {
	resp := &resource.ListResourceInstanceResp{
		List:  []*resource.ResourceInstanceInfo{},
		Count: 0,
	}

	repoReq := &repo.ListResourceInstanceReq{
		Page:  1,
		Limit: 20,
	}
	if req != nil {
		repoReq.PoolId = req.PoolId
		if req.Page > 0 {
			repoReq.Page = req.Page
		}
		if req.Limit > 0 {
			repoReq.Limit = req.Limit
		}
		repoReq.Status = req.Status
		repoReq.Name = req.Name
	}

	result := s.resourceRepo.ListResourceInstance(ctx, repoReq)
	if result == nil {
		return resp, code.ResourceSuccess
	}

	list := make([]*resource.ResourceInstanceInfo, 0, len(result.List))
	for i := range result.List {
		list = append(list, instanceEntityToInfo(&result.List[i]))
	}
	resp.List = list
	resp.Count = result.Count
	return resp, code.ResourceSuccess
}

func instanceEntityToInfo(e *entity.ResourceInstance) *resource.ResourceInstanceInfo {
	if e == nil {
		return nil
	}
	return &resource.ResourceInstanceInfo{
		Id:                e.Id,
		PoolId:            e.PoolId,
		InstanceId:        e.Identifier,
		Name:              e.Identifier,
		Status:            int32(e.Status),
		ServiceInstanceId: int64(e.AllocatedTo),
		CreatedAt:         time.Time(e.CreatedAt).Format("2006-01-02 15:04:05"),
		UpdatedAt:         time.Time(e.UpdatedAt).Format("2006-01-02 15:04:05"),
	}
}
