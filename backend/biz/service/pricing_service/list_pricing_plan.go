package pricing_service

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	pgtypes "Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
)

// formatJsonTime 将 db 时间格式化为 RFC3339（与其它 service 一致）。
func formatJsonTime(t pgtypes.JsonTime) string {
	gt := t.ToTime()
	if gt.IsZero() {
		return ""
	}
	return gt.Format(time.RFC3339)
}

// ListPricingPlan 列出某商品下的计价方案
func (s *PricingService) ListPricingPlan(ctx context.Context, c *app.RequestContext, req *pricing.ListPricingPlanReq) (*pricing.ListPricingPlanResp, int) {
	resp := &pricing.ListPricingPlanResp{List: []*pricing.PricingPlanInfo{}, Count: 0}

	repoReq := &repo.ListPricingPlanReq{ProductId: req.GetProductId()}
	if req.Status != nil {
		repoReq.Status = req.Status
	}

	result := s.pricingRepo.ListPricingPlan(ctx, repoReq)
	if result == nil {
		return resp, code.PricingSuccess
	}

	for i := range result.List {
		resp.List = append(resp.List, planEntityToInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return resp, code.PricingSuccess
}

// planEntityToInfo entity.PricingPlan → pricing.PricingPlanInfo
func planEntityToInfo(p *entity.PricingPlan) *pricing.PricingPlanInfo {
	if p == nil {
		return nil
	}
	billingCycleNum := billingCycleStrToInt(string(p.BillingCycle))
	billingTypeNum := billingTypeStrToInt(p.BillingType)
	// 续费价：库里可空（12 条方案 0 条有值），空就回空串，
	// 前端据此显示「续费沿用现价」而不是 0.00（0.00 会被误读成免费续费）。
	renewalPrice := ""
	if p.RenewalPrice != nil {
		renewalPrice = *p.RenewalPrice
	}
	return &pricing.PricingPlanInfo{
		Id:           p.Id,
		ProductId:    p.ProductId,
		Name:         p.Name,
		BillingType:  billingTypeNum,
		BasePrice:    p.BasePrice,
		RenewalPrice: renewalPrice,
		Currency:     p.Currency,
		BillingCycle: billingCycleNum,
		Status:       int32(p.Status),
		Priority:     int32(p.Priority),
		CreatedAt:    formatJsonTime(p.CreatedAt),
		UpdatedAt:    formatJsonTime(p.UpdatedAt),
	}
}

// billingTypeStrToInt 把 billing_type 字符串映射到 proto 的 int32
//
//	prepaid → 1, postpaid → 2, one_time → 3
func billingTypeStrToInt(s string) int32 {
	switch s {
	case "prepaid":
		return 1
	case "postpaid":
		return 2
	case "one_time":
		return 3
	}
	if v, err := strconv.Atoi(s); err == nil {
		return int32(v)
	}
	return 0
}

// billingTypeIntToStr 反向：proto int → 实体字符串。
func billingTypeIntToStr(v int32) string {
	switch v {
	case 1:
		return "prepaid"
	case 2:
		return "postpaid"
	case 3:
		return "one_time"
	}
	return ""
}

// billingCycleStrToInt 计费周期字符串 → proto int32。
//
// 直接委托到 billing_cycle.go 的规范表，本文件不再自带一份映射。
// 原来那份把 5/6 解释成 biennially/triennially，而下单侧的 5 是 hourly ——
// 同一个整型在两处含义相反（B-04 根因）：管理端把一张 hourly 方案的
// billing_cycle 读成 0（"未设置"），把 biennially 读成 5，再回传保存就变成 hourly。
// 现在整型口径全系统只有 cycleNames 一张表：1月 2季 3半年 4年 5小时；
// biennially/triennially 没有整型编号，回 0（前端显示为「其它」，保存时不覆盖）。
func billingCycleStrToInt(s string) int32 {
	return CycleCodeLoose(s)
}

// billingCycleIntToStr 反向：认不出返回空串（调用方据此不写该列）。
func billingCycleIntToStr(v int32) string {
	name, ok := CycleName(v)
	if !ok {
		return ""
	}
	return name
}
