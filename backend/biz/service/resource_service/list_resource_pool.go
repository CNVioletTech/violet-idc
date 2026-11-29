package resource_service

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *ResourceService) ListResourcePool(ctx context.Context, c *app.RequestContext, req *resource.ListResourcePoolReq) (*resource.ListResourcePoolResp, int) {
	resp := &resource.ListResourcePoolResp{
		List:  []*resource.ResourcePoolInfo{},
		Count: 0,
	}

	repoReq := &repo.ListResourcePoolReq{
		Page:  1,
		Limit: 20,
	}
	if req != nil {
		if req.Page > 0 {
			repoReq.Page = req.Page
		}
		if req.Limit > 0 {
			repoReq.Limit = req.Limit
		}
		repoReq.DomainId = req.DomainId
		repoReq.ResourceType = req.ResourceType
		repoReq.Status = req.Status
		repoReq.Name = req.Name
	}

	result := s.resourceRepo.ListResourcePool(ctx, repoReq)
	if result == nil {
		return resp, code.ResourceSuccess
	}

	list := make([]*resource.ResourcePoolInfo, 0, len(result.List))
	for i := range result.List {
		row := &result.List[i]
		info := &resource.ResourcePoolInfo{
			Id:               row.Id,
			DomainId:         row.DomainId,
			DomainName:       row.DomainName,
			Name:             row.Name,
			TotalCapacity:    strconv.Itoa(row.CapacityTotal),
			UsedCapacity:     strconv.Itoa(row.CapacityUsed),
			ReservedCapacity: strconv.Itoa(row.CapacityReserved),
			Status:           int32(row.Status),
			CreatedAt:        time.Time(row.CreatedAt).Format("2006-01-02 15:04:05"),
			UpdatedAt:        time.Time(row.UpdatedAt).Format("2006-01-02 15:04:05"),
		}
		list = append(list, info)
	}
	resp.List = list
	resp.Count = result.Count
	return resp, code.ResourceSuccess
}
