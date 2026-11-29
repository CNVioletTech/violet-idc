package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// UpdateCloudResourceType 更新云资源类型（管理端）
func (s *ProductService) UpdateCloudResourceType(ctx context.Context, c *app.RequestContext, req *product.UpdateCloudResourceTypeReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	existing := s.productRepo.GetCloudResourceTypeByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "CloudResourceType not found for update, id=%v", req.GetId())
		return &resp, code.CloudResourceTypeNotFound
	}

	// 编码变化时，需要校验唯一性
	if req.Code != nil && *req.Code != "" && *req.Code != existing.Code {
		if dup := s.productRepo.GetCloudResourceTypeByCode(ctx, *req.Code); dup != nil && dup.Id != existing.Id {
			return &resp, code.CloudResourceTypeAlreadyExists
		}
		existing.Code = *req.Code
	}
	if req.Name != nil && *req.Name != "" {
		existing.Name = *req.Name
	}
	if req.Description != nil {
		existing.Description = zeronull.Text(*req.Description)
	}
	if req.Icon != nil {
		existing.Icon = zeronull.Text(*req.Icon)
	}
	if req.SortOrder != nil {
		existing.SortOrder = int(*req.SortOrder)
	}
	if req.Status != nil && *req.Status > 0 {
		existing.Status = int16(*req.Status)
	}
	if req.ProvisionerType != nil {
		existing.ProvisionerType = *req.ProvisionerType
	}

	if !s.productRepo.UpdateCloudResourceType(ctx, existing) {
		hlog.CtxErrorf(ctx, "update CloudResourceType failed, id=%v", req.GetId())
		return &resp, code.CloudResourceTypeUpdateFailed
	}

	return &resp, code.ProductSuccess
}
