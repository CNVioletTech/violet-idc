package product_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/pkg/code"
	"context"
	"fmt"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// derefStr 解引用可空字符串列，NULL 返回空串
// specWhen 把 spec_templates.depends_on 转成接口里的 when（{规格code: 值}）。
func specWhen(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		out[k] = fmt.Sprint(val)
	}
	return out
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// GetPublicProduct 用户端商品详情（仅上架商品，含规格模板）
func (s *ProductService) GetPublicProduct(ctx context.Context, c *app.RequestContext, req *product.GetProductReq) (*product.ProductDetailInfo, int) {
	p := s.productRepo.FindByID(ctx, req.GetId())
	if p == nil {
		hlog.CtxWarnf(ctx, "Product not found, id=%v", req.GetId())
		return nil, code.ProductNotFound
	}
	// 仅返回上架商品
	if p.Status != 1 {
		return nil, code.ProductOffline
	}
	return s.publicDetailOf(ctx, p), code.ProductSuccess
}

// publicDetailOf 商品的用户端详情投影（公开投影 + 启用的规格模板与选项 + 启用的计价方案），不看上下架。
// 公开详情（只给上架商品）和按实例取商品（下架 / 已删除也给实例的主人）共用。
func (s *ProductService) publicDetailOf(ctx context.Context, p *entity.Product) *product.ProductDetailInfo {
	detail := &product.ProductDetailInfo{
		// 公开投影：不带 ProvisionParams（渠道落地细节，见 toPublicProductInfo）
		Product:       toPublicProductInfo(p),
		SpecTemplates: []*product.SpecTemplateInfo{},
		PricingPlans:  []*product.PricingPlanBrief{},
	}

	templates := s.productRepo.ListSpecTemplatesByProduct(ctx, p.Id)
	// 先把要用到的模板 id 收齐，再一次性查选项：详情页固定要展示全部选项，
	// 逐模板查就是 N+1。
	ids := make([]int64, 0, len(templates))
	for i := range templates {
		if templates[i].Status == 1 {
			ids = append(ids, templates[i].Id)
		}
	}
	optionsByTemplate := s.productRepo.ListSpecOptionsByTemplates(ctx, ids)

	for i := range templates {
		t := &templates[i]
		// 仅返回启用的模板（status==1）
		if t.Status != 1 {
			continue
		}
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
			// 选项以前恒为空数组：下拉/单选类规格因此在购买页选不出任何配置
			Options: fillSpecOptions(optionsByTemplate, t.Id, true),
			// 数值型规格的取值范围，供前端渲染购买/变配表单
			MinValue:     derefStr(t.MinValue),
			MaxValue:     derefStr(t.MaxValue),
			Step:         derefStr(t.Step),
			DefaultValue: string(t.DefaultValue),
			When:         specWhen(t.DependsOn),
		})
	}

	// 计价方案以前恒为空数组：购买页拿不到价格/周期，只能自己去猜
	detail.PricingPlans = fillPricingPlans(s.productRepo.ListPricingPlansByProduct(ctx, p.Id), true)

	return detail
}

// PublicProductDetail 用户端商品详情 + 规格组合规则。ProductDetailInfo 是 hz 生成的 proto 结构，
// 不便加字段；嵌进来再补 spec_rules，JSON 平铺后与原结构一致，老调用方不受影响。
type PublicProductDetail struct {
	*product.ProductDetailInfo
	// SpecRules 启用中的组合规则（「CPU 为 4核 时内存只能选 4GB、8GB」），购买页据此联动隐藏 / 自动切档
	SpecRules []specrules.PublicRule `json:"spec_rules"`
}

// WithSpecRules 给商品详情补上组合规则；detail 为 nil（商品不存在 / 下架）原样返回 nil。
func WithSpecRules(ctx context.Context, detail *product.ProductDetailInfo) any {
	if detail == nil || detail.Product == nil {
		return detail
	}
	return &PublicProductDetail{ProductDetailInfo: detail, SpecRules: specrules.PublicRules(ctx, detail.Product.Id)}
}

// billingTypeStrToInt 计费类型：实体存字符串，协议层是 int32。
// 取值与 service_instance_service.billingTypeStrToInt 保持一致。
func billingTypeStrToInt(s string) int32 {
	switch s {
	case "prepaid":
		return 1
	case "postpaid":
		return 2
	case "one_time":
		return 3
	}
	return 0
}

// fillSpecOptions 给规格模板补上可选项。
//
// publicOnly=true 时只出启用的选项（status==1）：用户端购买页列出一个禁用选项，
// 用户选了下单才被拒，等于把运营的下架动作变成一次用户侧的失败。
// 管理端要看全量——禁用的也得能看见才能改回来。
func fillSpecOptions(byTemplate map[int64][]entity.SpecOption,
	templateID int64, publicOnly bool) []*product.SpecOptionInfo {
	src := byTemplate[templateID]
	out := make([]*product.SpecOptionInfo, 0, len(src))
	for i := range src {
		o := &src[i]
		if publicOnly && o.Status != 1 {
			continue
		}
		out = append(out, &product.SpecOptionInfo{
			Id:        o.Id,
			Label:     o.Label,
			Value:     o.Value,
			SortOrder: int32(o.SortOrder),
			Status:    int32(o.Status),
		})
	}
	return out
}

// fillPricingPlans 商品的计价方案投影。
// publicOnly=true 时只出启用的方案：停用的方案不该出现在购买页的周期选择里。
func fillPricingPlans(plans []entity.PricingPlan, publicOnly bool) []*product.PricingPlanBrief {
	out := make([]*product.PricingPlanBrief, 0, len(plans))
	for i := range plans {
		p := &plans[i]
		if publicOnly && p.Status != 1 {
			continue
		}
		out = append(out, &product.PricingPlanBrief{
			Id:          p.Id,
			Name:        p.Name,
			BillingType: billingTypeStrToInt(p.BillingType),
			BasePrice:   p.BasePrice,
			Currency:    p.Currency,
			// 周期是购买页周期选择器的唯一数据来源：不带出来前端只能把四档全渲染，
			// 用户选到没配方案的档，下单才被 ResolvePlan 拒
			BillingCycle: string(p.BillingCycle),
		})
	}
	return out
}
