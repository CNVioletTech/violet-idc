package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// UpdateProductCategory 更新商品分类（管理端）
func (s *ProductService) UpdateProductCategory(ctx context.Context, c *app.RequestContext, req *product.UpdateProductCategoryReq) (*product.CommonResp, int) {
	var resp product.CommonResp

	existing := s.productRepo.GetCategoryByID(ctx, req.GetId())
	if existing == nil {
		hlog.CtxWarnf(ctx, "ProductCategory not found, id=%v", req.GetId())
		return &resp, code.ProductCategoryNotFound
	}

	// 唯一编码校验
	if req.Code != nil && *req.Code != "" && *req.Code != existing.Code {
		if dup := s.productRepo.GetCategoryByCode(ctx, *req.Code); dup != nil && dup.Id != existing.Id {
			return &resp, code.ProductCategoryAlreadyExists
		}
		existing.Code = *req.Code
	}

	// 父分类变更：循环引用检测 + 最多两级。
	// 只在上级真的变了时校验：前端编辑表单总会把原 parent_id 带回来，
	// 历史上超过两级的老数据改个名字不该被层级校验拦住。
	if req.ParentId != nil && *req.ParentId != int64(existing.ParentId) {
		newParent := *req.ParentId
		if newParent < 0 {
			return &resp, code.ProductCategoryInvalidParent
		}
		if newParent == existing.Id {
			return &resp, code.CategoryCycleDetected
		}
		if newParent > 0 {
			// 新父分类必须存在
			parent := s.productRepo.GetCategoryByID(ctx, newParent)
			if parent == nil {
				return &resp, code.ProductCategoryInvalidParent
			}
			// 确保新父级不是当前节点的子孙
			if isDescendantOf(ctx, s, newParent, existing.Id) {
				return &resp, code.CategoryCycleDetected
			}
			// 上级只能是一级分类
			if parent.ParentId != 0 {
				return &resp, code.CategoryParentNotTopLevel
			}
			// 自己已经带着子分类的，挂过去就成了三级
			if s.productRepo.CountCategoryChildren(ctx, existing.Id) > 0 {
				return &resp, code.CategoryHasChildrenNoNest
			}
		}
		existing.ParentId = zeronull.Int8(newParent)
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
	if req.Badge != nil {
		existing.Badge = zeronull.Text(strings.TrimSpace(*req.Badge))
	}
	if req.SortOrder != nil {
		existing.SortOrder = int(*req.SortOrder)
	}
	if req.Status != nil && *req.Status > 0 {
		existing.Status = int16(*req.Status)
	}

	if !s.productRepo.UpdateProductCategory(ctx, existing) {
		hlog.CtxErrorf(ctx, "update ProductCategory failed, id=%v", req.GetId())
		return &resp, code.ProductCategoryUpdateFailed
	}

	return &resp, code.ProductSuccess
}

// isDescendantOf 判断 candidateID 是否在 ancestorID 子树中（含自身）。
// 用于阻止把分类移到自己的子孙下产生循环引用。
func isDescendantOf(ctx context.Context, s *ProductService, candidateID, ancestorID int64) bool {
	if candidateID == 0 || ancestorID == 0 {
		return false
	}
	visited := map[int64]bool{}
	cur := candidateID
	for cur != 0 {
		if visited[cur] {
			// 已存在循环，保守返回 true 阻止操作
			return true
		}
		visited[cur] = true
		if cur == ancestorID {
			return true
		}
		c := s.productRepo.GetCategoryByID(ctx, cur)
		if c == nil {
			return false
		}
		cur = int64(c.ParentId)
	}
	return false
}
