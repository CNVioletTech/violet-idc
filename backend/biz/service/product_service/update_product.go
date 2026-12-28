package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/internal/globals"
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

	oldResourceType := existing.ResourceTypeId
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
		to := s.productRepo.GetCloudResourceTypeByID(ctx, *req.ResourceTypeId)
		if to == nil {
			return &resp, code.ProductInvalidResource
		}
		if *req.ResourceTypeId != existing.ResourceTypeId {
			// 已有实例的商品换到对接模块不同的资源类型，开通、续费、变配就会走错插件
			// （魔方云的实例被当成老财务的去续费）。同模块之间换（拆渠道、合并接入点）放行。
			from := s.productRepo.GetCloudResourceTypeByID(ctx, existing.ResourceTypeId)
			if from != nil && from.ProvisionerType != to.ProvisionerType && productHasInstances(ctx, existing.Id) {
				return &resp, code.ProductResourceLocked
			}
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
		known := s.provisionParamKeys(ctx, oldResourceType, existing.ResourceTypeId)
		existing.ProvisionParams = mergeProvisionParams(any(existing.ProvisionParams), pp, known)
	}

	if !s.productRepo.Update(ctx, existing) {
		hlog.CtxErrorf(ctx, "update Product failed, id=%v", req.GetId())
		return &resp, code.ProductUpdateFailed
	}

	return &resp, code.ProductSuccess
}

// productHasInstances 商品下有没有未删除的实例（含已退订：退订的实例也可能还在等释放、对账）。
func productHasInstances(ctx context.Context, productID int64) bool {
	var has bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM service_instances WHERE product_id = $1 AND deleted_at IS NULL)`, productID).Scan(&has); err != nil {
		hlog.CtxWarnf(ctx, "product %d: check instances: %v", productID, err)
		return true // 查不了就按有实例拦，宁可让管理员重试
	}
	return has
}
