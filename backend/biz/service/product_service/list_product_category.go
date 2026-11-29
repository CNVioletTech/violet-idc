package product_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListProductCategory 商品分类列表（树形）
func (s *ProductService) ListProductCategory(ctx context.Context, c *app.RequestContext, req *product.ListProductCategoryReq) (*product.ListProductCategoryResp, int) {
	var resp product.ListProductCategoryResp

	repoReq := &repo.ListProductCategoryReq{
		Status: req.Status,
	}

	result := s.productRepo.ListProductCategory(ctx, repoReq)
	if result == nil {
		resp.List = []*product.ProductCategoryInfo{}
		resp.Count = 0
		return &resp, code.ProductSuccess
	}

	resp.List = buildCategoryTree(result.List)
	resp.Count = result.Count
	return &resp, code.ProductSuccess
}

// buildCategoryTree 将扁平的分类列表组装成树形结构（同级保持查询顺序：sort_order ASC）
func buildCategoryTree(flat []entity.ProductCategory) []*product.ProductCategoryInfo {
	idIdx := make(map[int64]*product.ProductCategoryInfo, len(flat))
	for i := range flat {
		c := &flat[i]
		idIdx[c.Id] = toCategoryInfo(c)
	}

	roots := make([]*product.ProductCategoryInfo, 0)
	for i := range flat {
		c := &flat[i]
		node := idIdx[c.Id]
		parentID := int64(c.ParentId)
		if parentID == 0 {
			roots = append(roots, node)
			continue
		}
		if parent, ok := idIdx[parentID]; ok {
			parent.Children = append(parent.Children, node)
		} else {
			// 父节点不在结果集中（被过滤），按根节点处理
			roots = append(roots, node)
		}
	}
	return roots
}

func toCategoryInfo(c *entity.ProductCategory) *product.ProductCategoryInfo {
	if c == nil {
		return nil
	}
	return &product.ProductCategoryInfo{
		Id:          c.Id,
		ParentId:    int64(c.ParentId),
		Name:        c.Name,
		Code:        c.Code,
		Description: string(c.Description),
		Icon:        string(c.Icon),
		Badge:       string(c.Badge),
		SortOrder:   int32(c.SortOrder),
		Status:      int32(c.Status),
		Children:    []*product.ProductCategoryInfo{},
		CreatedAt:   c.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
		UpdatedAt:   c.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
	}
}
