package product_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// CreateProductCategory 创建商品分类（管理端）
func (s *ProductService) CreateProductCategory(ctx context.Context, c *app.RequestContext, req *product.CreateProductCategoryReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	// 编码：留空则自动生成；否则校验唯一
	codeVal := req.GetCode()
	if codeVal == "" {
		codeVal = genCode("cat")
	} else if exists := s.productRepo.GetCategoryByCode(ctx, codeVal); exists != nil {
		return &resp, code.ProductCategoryAlreadyExists
	}

	// 父分类校验：最多两级，上级只能是一级分类
	parentID := req.GetParentId()
	if parentID < 0 {
		return &resp, code.ProductCategoryInvalidParent
	}
	if parentID > 0 {
		parent := s.productRepo.GetCategoryByID(ctx, parentID)
		if parent == nil {
			return &resp, code.ProductCategoryInvalidParent
		}
		if parent.ParentId != 0 {
			return &resp, code.CategoryParentNotTopLevel
		}
	}

	status := int16(1)
	if req.Status != nil && *req.Status > 0 {
		status = int16(*req.Status)
	}

	ent := &entity.ProductCategory{
		ParentId:    zeronull.Int8(parentID),
		Name:        req.GetName(),
		Code:        codeVal,
		Icon:        zeronull.Text(req.GetIcon()),
		Description: zeronull.Text(req.GetDescription()),
		SortOrder:   int(req.GetSortOrder()),
		Status:      status,
		Badge:       zeronull.Text(strings.TrimSpace(req.GetBadge())),
	}

	if !s.productRepo.CreateProductCategory(ctx, ent) {
		hlog.CtxErrorf(ctx, "create ProductCategory failed, code=%v", req.GetCode())
		return &resp, code.ProductCategoryCreateFailed
	}
	utils.SetCreatedID(c, ent.Id)

	return &resp, code.ProductSuccess
}
