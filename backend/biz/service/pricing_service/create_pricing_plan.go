package pricing_service

import (
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/currency"
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// normalizeRenewalPrice 把契约上的续费价规整为可直接写库的 *string。
//
//	nil / 空串        → nil（列写 NULL = 续费沿用现价）
//	正数              → 规整后的金额字符串
//	其它（0/负数/乱填）→ nil，且 ok=false，由调用方报错而不是静默清空
//	                    （静默清空 = 运营填错一个字符，续费价悄悄失效，又是一次静默失效）
func normalizeRenewalPrice(v *string) *string {
	p, _ := parseRenewalPrice(v)
	return p
}

func parseRenewalPrice(v *string) (*string, bool) {
	if v == nil || *v == "" {
		return nil, true
	}
	normalized := money.Normalize(*v)
	if !money.IsPositive(normalized) {
		return nil, false
	}
	return &normalized, true
}

// CreatePricingPlan 创建计价方案
func (s *PricingService) CreatePricingPlan(ctx context.Context, c *app.RequestContext, req *pricing.CreatePricingPlanReq) (*pricing.CommonResp, int) {
	resp := &pricing.CommonResp{}

	if _, ok := parseRenewalPrice(req.RenewalPrice); !ok {
		hlog.CtxWarnf(ctx, "create pricing_plan: 非法续费价 %q", req.GetRenewalPrice())
		return resp, code.PricingPlanCreateFailed
	}

	plan := &entity.PricingPlan{
		ProductId:   req.GetProductId(),
		Name:        req.GetName(),
		BillingType: billingTypeIntToStr(req.GetBillingType()),
		BasePrice:   req.GetBasePrice(),
		Currency:    req.GetCurrency(),
		Priority:    int(req.GetPriority()),
		Status:      int16(req.GetStatus()),
	}
	if plan.Currency == "" {
		plan.Currency = currency.Base()
	}
	if plan.Status == 0 {
		plan.Status = 1
	}
	if cycleStr := billingCycleIntToStr(req.GetBillingCycle()); cycleStr != "" {
		plan.BillingCycle = zeronull.Text(cycleStr)
	}
	// 续费价：不传 / 传空串都落 NULL（= 续费沿用现价）。
	// 不能落 "0"：renewal_policy 把 <= 0 当"没配"，但 0.00 存进去会让
	// 运营在列表里看到"续费 0 元"，两边理解不一致。
	if rp := normalizeRenewalPrice(req.RenewalPrice); rp != nil {
		plan.RenewalPrice = rp
	}

	if !s.pricingRepo.CreatePricingPlan(ctx, plan) {
		hlog.CtxErrorf(ctx, "create pricing_plan failed")
		return resp, code.PricingPlanCreateFailed
	}
	utils.SetCreatedID(c, plan.Id)
	return resp, code.PricingSuccess
}
