package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListCloudResourceType 云资源类型列表（管理端）
func (s *ProductService) ListCloudResourceType(ctx context.Context, c *app.RequestContext, req *product.ListCloudResourceTypeReq) (*product.ListCloudResourceTypeResp, int) {
	var resp product.ListCloudResourceTypeResp

	repoReq := &repo.ListCloudResourceTypeReq{
		Page:   req.GetPage(),
		Limit:  req.GetLimit(),
		Name:   req.Name,
		Status: req.Status,
	}

	result := s.productRepo.ListCloudResourceType(ctx, repoReq)
	if result == nil {
		resp.List = []*product.CloudResourceTypeInfo{}
		resp.Count = 0
		return &resp, code.ProductSuccess
	}

	resp.List = utils.ArrCopyPtr[product.CloudResourceTypeInfo](result.List)
	resp.Count = result.Count
	return &resp, code.ProductSuccess
}
