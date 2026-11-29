package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListPublicProduct 用户端商品列表（仅上架）
func (s *ProductService) ListPublicProduct(ctx context.Context, c *app.RequestContext, req *product.ListPublicProductReq) (*product.ListProductResp, int) {
	var resp product.ListProductResp

	repoReq := &repo.ListPublicProductReq{
		Page:           req.GetPage(),
		Limit:          req.GetLimit(),
		Name:           req.Name,
		CategoryId:     req.CategoryId,
		ResourceTypeId: req.ResourceTypeId,
	}

	result := s.productRepo.ListPublicProduct(ctx, repoReq)
	if result == nil {
		resp.List = []*product.ProductInfo{}
		resp.Count = 0
		return &resp, code.ProductSuccess
	}

	resp.List = make([]*product.ProductInfo, 0, len(result.List))
	for i := range result.List {
		// 公开投影：不带 ProvisionParams（渠道落地细节，见 toPublicProductInfo）
		resp.List = append(resp.List, toPublicProductInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return &resp, code.ProductSuccess
}
