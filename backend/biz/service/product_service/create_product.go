package product_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// CreateProduct 创建商品（管理端）
func (s *ProductService) CreateProduct(ctx context.Context, c *app.RequestContext, req *product.CreateProductReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	// 编码：留空则自动生成；否则校验唯一
	codeVal := req.GetCode()
	if codeVal == "" {
		codeVal = genCode("prod")
	} else if exists := s.productRepo.FindByCode(ctx, codeVal); exists != nil {
		return &resp, code.ProductAlreadyExists
	}

	// 分类校验
	if req.GetCategoryId() <= 0 || s.productRepo.GetCategoryByID(ctx, req.GetCategoryId()) == nil {
		return &resp, code.ProductInvalidCategory
	}

	// 资源类型校验
	if req.GetResourceTypeId() <= 0 || s.productRepo.GetCloudResourceTypeByID(ctx, req.GetResourceTypeId()) == nil {
		return &resp, code.ProductInvalidResource
	}

	// status 默认草稿(3)
	status := int16(3)
	if req.Status != nil && *req.Status > 0 {
		status = int16(*req.Status)
	}

	// billing_types 是 jsonb NOT NULL，构造一个最小默认值
	billingTypes := map[string]any{"billing_type": req.GetBillingType()}

	ent := &entity.Product{
		CategoryId:          req.GetCategoryId(),
		ResourceTypeId:      req.GetResourceTypeId(),
		Name:                req.GetName(),
		Code:                codeVal,
		Description:         zeronull.Text(req.GetDescription()),
		Detail:              zeronull.Text(req.GetShortDescription()),
		CoverImage:          zeronull.Text(req.GetCoverImage()),
		BillingTypes:        billingTypes,
		BillingCycles:       nil,
		SetupFee:            "0",
		MinPurchaseQuantity: 1,
		MaxPurchaseQuantity: 999,
		AutoProvision:       true,
		SortOrder:           int(req.GetSortOrder()),
		Status:              status,
	}
	if pp := req.GetProvisionParams(); len(pp) > 0 {
		ent.ProvisionParams = mapToAny(pp)
	}

	if !s.productRepo.Create(ctx, ent) {
		hlog.CtxErrorf(ctx, "create Product failed, code=%v", req.GetCode())
		return &resp, code.ProductCreateFailed
	}
	utils.SetCreatedID(c, ent.Id)

	return &resp, code.ProductSuccess
}
