package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeleteCloudResourceType 删除云资源类型（管理端）
func (s *ProductService) DeleteCloudResourceType(ctx context.Context, c *app.RequestContext, req *product.DeleteCloudResourceTypeReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	existing := s.productRepo.GetCloudResourceTypeByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "CloudResourceType not found for delete, id=%v", req.GetId())
		return &resp, code.CloudResourceTypeNotFound
	}

	// 校验是否仍被商品引用
	if used := s.productRepo.CountProductsByResourceType(ctx, req.GetId()); used > 0 {
		hlog.CtxWarnf(ctx, "CloudResourceType in use, id=%v products=%v", req.GetId(), used)
		return &resp, code.CloudResourceTypeInUse
	}

	if !s.productRepo.DeleteCloudResourceType(ctx, req.GetId()) {
		hlog.CtxErrorf(ctx, "delete CloudResourceType failed, id=%v", req.GetId())
		return &resp, code.CloudResourceTypeDeleteFailed
	}

	return &resp, code.ProductSuccess
}
