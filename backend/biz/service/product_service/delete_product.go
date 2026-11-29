package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeleteProduct 删除商品（管理端，软删除）
func (s *ProductService) DeleteProduct(ctx context.Context, c *app.RequestContext, req *product.DeleteProductReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	existing := s.productRepo.FindByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "Product not found, id=%v", req.GetId())
		return &resp, code.ProductNotFound
	}

	if !s.productRepo.Delete(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete Product failed, id=%v", req.GetId())
		return &resp, code.ProductDeleteFailed
	}

	return &resp, code.ProductSuccess
}
