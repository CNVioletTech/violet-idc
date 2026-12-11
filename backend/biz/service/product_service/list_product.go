package product_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"
	"fmt"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListProduct 商品列表（管理端）
func (s *ProductService) ListProduct(ctx context.Context, c *app.RequestContext, req *product.ListProductReq) (*product.ListProductResp, int) {
	var resp product.ListProductResp

	repoReq := &repo.ProductFindListReq{
		Page:           req.GetPage(),
		Limit:          req.GetLimit(),
		Name:           req.Name,
		CategoryId:     req.CategoryId,
		ResourceTypeId: req.ResourceTypeId,
		Status:         req.Status,
	}

	// 按分类筛选时含子分类：左侧分类树点一级分类，列出的是整组商品
	var result *repo.ProductFindListResp
	if req.CategoryId != nil && *req.CategoryId > 0 {
		result = s.productRepo.ListProductUnderCategory(ctx, repoReq)
	} else {
		result = s.productRepo.FindList(ctx, repoReq)
	}
	if result == nil {
		resp.List = []*product.ProductInfo{}
		resp.Count = 0
		return &resp, code.ProductSuccess
	}

	// 一次性取分类 id→名称映射，回填 category_name（避免逐条查询）
	catNames := s.categoryNameMap(ctx)

	resp.List = make([]*product.ProductInfo, 0, len(result.List))
	for i := range result.List {
		info := toProductInfo(&result.List[i])
		info.CategoryName = catNames[info.CategoryId]
		resp.List = append(resp.List, info)
	}
	resp.Count = result.Count
	return &resp, code.ProductSuccess
}

// categoryNameMap 返回全部分类的 id→名称映射。
func (s *ProductService) categoryNameMap(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	res := s.productRepo.ListProductCategory(ctx, &repo.ListProductCategoryReq{})
	if res == nil {
		return out
	}
	for i := range res.List {
		c := &res.List[i]
		out[c.Id] = c.Name
	}
	return out
}

// toProductInfo 将 entity.Product 转为 hertz product.ProductInfo
func toProductInfo(p *entity.Product) *product.ProductInfo {
	if p == nil {
		return nil
	}
	return &product.ProductInfo{
		Id:               p.Id,
		Name:             p.Name,
		Code:             p.Code,
		CategoryId:       p.CategoryId,
		ResourceTypeId:   p.ResourceTypeId,
		Description:      string(p.Description),
		ShortDescription: "",
		CoverImage:       string(p.CoverImage),
		Status:           int32(p.Status),
		SortOrder:        int32(p.SortOrder),
		ProvisionParams:  anyToStringMap(p.ProvisionParams),
		Extra:            productExtraInfo(p),
		CreatedAt:        p.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
		UpdatedAt:        p.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
	}
}

// toPublicProductInfo 用户端（未鉴权/端用户）可见的商品投影。
//
// 与管理端投影的唯一区别：**不带 ProvisionParams**。开通参数里放的是渠道侧的
// 落地细节（PVE 的 node/storage/bridge、上游模板 ID、账号标识…），
// 有的还直接是凭据性质的值。这些只服务于后台开通流程，
// 泄露出去等于把对接渠道的内部拓扑白送。
//
// 也**不带 Extra**：里面是跟随上游商品的加价规则（方式 / 幅度 / 基准），
// 和同一响应里的售价一起，一步就能反推出进货价。买家侧前端用不到它，
// 以后真要给买家看 extra 里的东西，按白名单挑键。
func toPublicProductInfo(p *entity.Product) *product.ProductInfo {
	info := toProductInfo(p)
	if info == nil {
		return nil
	}
	info.ProvisionParams = nil
	info.Extra = nil
	return info
}

// mapToAny map<string,string> → jsonb 可写入的 types.ANY
func mapToAny(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// anyToStringMap jsonb(types.ANY) → map<string,string>（用于回读开通参数）
func anyToStringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		switch s := val.(type) {
		case string:
			out[k] = s
		default:
			out[k] = fmt.Sprintf("%v", val)
		}
	}
	return out
}
