package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// UpdateProduct 更新商品（管理端，部分字段更新）
func (s *ProductService) UpdateProduct(ctx context.Context, c *app.RequestContext, req *product.UpdateProductReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	existing := s.productRepo.FindByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "Product not found, id=%v", req.GetId())
		return &resp, code.ProductNotFound
	}

	if req.Code != nil && *req.Code != "" && *req.Code != existing.Code {
		if dup := s.productRepo.FindByCode(ctx, *req.Code); dup != nil && dup.Id != existing.Id {
			return &resp, code.ProductAlreadyExists
		}
		existing.Code = *req.Code
	}
	if req.Name != nil && *req.Name != "" {
		existing.Name = *req.Name
	}
	if req.CategoryId != nil && *req.CategoryId > 0 {
		if s.productRepo.GetCategoryByID(ctx, *req.CategoryId) == nil {
			return &resp, code.ProductInvalidCategory
		}
		existing.CategoryId = *req.CategoryId
	}
	if req.ResourceTypeId != nil && *req.ResourceTypeId > 0 {
		if s.productRepo.GetCloudResourceTypeByID(ctx, *req.ResourceTypeId) == nil {
			return &resp, code.ProductInvalidResource
		}
		existing.ResourceTypeId = *req.ResourceTypeId
	}
	if req.Description != nil {
		existing.Description = zeronull.Text(*req.Description)
	}
	if req.ShortDescription != nil {
		existing.Detail = zeronull.Text(*req.ShortDescription)
	}
	if req.CoverImage != nil {
		existing.CoverImage = zeronull.Text(*req.CoverImage)
	}
	if req.Status != nil && *req.Status > 0 {
		existing.Status = int16(*req.Status)
	}
	if req.SortOrder != nil {
		existing.SortOrder = int(*req.SortOrder)
	}
	if req.BillingType != nil && *req.BillingType > 0 {
		existing.BillingTypes = map[string]any{"billing_type": *req.BillingType}
	}
	if pp := req.GetProvisionParams(); pp != nil {
		existing.ProvisionParams = mapToAny(pp)
	}

	if !s.productRepo.Update(ctx, existing) {
		hlog.CtxErrorf(ctx, "update Product failed, id=%v", req.GetId())
		return &resp, code.ProductUpdateFailed
	}

	return &resp, code.ProductSuccess
}
