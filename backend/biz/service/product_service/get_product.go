package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetProduct 商品详情（管理端，含规格模板）
func (s *ProductService) GetProduct(ctx context.Context, c *app.RequestContext, req *product.GetProductReq) (*product.ProductDetailInfo, int) {
	p := s.productRepo.FindByID(ctx, req.GetId())
	if p == nil {
		hlog.CtxWarnf(ctx, "Product not found, id=%v", req.GetId())
		return nil, code.ProductNotFound
	}

	detail := &product.ProductDetailInfo{
		Product:       toProductInfo(p),
		SpecTemplates: []*product.SpecTemplateInfo{},
		PricingPlans:  []*product.PricingPlanBrief{},
	}

	// 规格模板
	templates := s.productRepo.ListSpecTemplatesByProduct(ctx, p.Id)
	ids := make([]int64, 0, len(templates))
	for i := range templates {
		ids = append(ids, templates[i].Id)
	}
	optionsByTemplate := s.productRepo.ListSpecOptionsByTemplates(ctx, ids)

	for i := range templates {
		t := &templates[i]
		required := int32(0)
		if t.Required {
			required = 1
		}
		detail.SpecTemplates = append(detail.SpecTemplates, &product.SpecTemplateInfo{
			Id:        t.Id,
			Name:      t.Name,
			Code:      t.Code,
			InputType: t.InputType,
			Unit:      string(t.Unit),
			Required:  required,
			SortOrder: int32(t.SortOrder),
			// 管理端出全量（含禁用项），否则禁用过的选项在后台就再也改不回来了
			Options: fillSpecOptions(optionsByTemplate, t.Id, false),
			// 数值型规格的取值范围：管理端编辑页同样要显示，
			// 缺了它编辑一次就会把 min/max/step/default 清空
			MinValue:     derefStr(t.MinValue),
			MaxValue:     derefStr(t.MaxValue),
			Step:         derefStr(t.Step),
			DefaultValue: string(t.DefaultValue),
			When:         specWhen(t.DependsOn),
		})
	}

	detail.PricingPlans = fillPricingPlans(s.productRepo.ListPricingPlansByProduct(ctx, p.Id), false)

	return detail, code.ProductSuccess
}
