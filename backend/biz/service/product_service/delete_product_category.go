package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeleteProductCategory 删除商品分类（管理端）
func (s *ProductService) DeleteProductCategory(ctx context.Context, c *app.RequestContext, req *product.DeleteProductCategoryReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	existing := s.productRepo.GetCategoryByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "ProductCategory not found, id=%v", req.GetId())
		return &resp, code.ProductCategoryNotFound
	}

	// 子分类阻止删除
	if children := s.productRepo.CountCategoryChildren(ctx, req.GetId()); children > 0 {
		hlog.CtxWarnf(ctx, "ProductCategory has %d children, refuse delete, id=%v", children, req.GetId())
		return &resp, code.CategoryHasChildren
	}

	// 关联商品阻止删除
	if products := s.productRepo.CountProductsInCategory(ctx, req.GetId()); products > 0 {
		hlog.CtxWarnf(ctx, "ProductCategory has %d products, refuse delete, id=%v", products, req.GetId())
		return &resp, code.CategoryHasProducts
	}

	if !s.productRepo.DeleteProductCategory(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete ProductCategory failed, id=%v", req.GetId())
		return &resp, code.ProductCategoryDeleteFailed
	}

	return &resp, code.ProductSuccess
}
