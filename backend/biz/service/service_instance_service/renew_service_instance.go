package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// RenewServiceInstance 用户端续费（两步式，architecture §5.2）：
// 创建 type=renew 的待支付订单并返回订单号；用户支付成功后由
// provisioning 延长周期 + 写入 pricing_snapshot。
func (s *ServiceInstanceService) RenewServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.RenewServiceInstanceReq) (*service_instance.ChangeOrderResp, int) {
	resp := &service_instance.ChangeOrderResp{}

	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found for renew, id=%v", req.Id)
		return resp, code.ServiceInstanceNotFound
	}
	if existing.Status == 4 { // terminated
		return resp, code.ServiceInstanceTerminated
	}
	if tid, ok := requireTenant(c); !ok || tid != existing.TenantId {
		return resp, code.ServiceInstanceNotFound
	}
	// 实例所在线路关了「续费」（第三步一期）：客户手动续费拦下（V10 兼容层下游续费也走这里）；
	// 管理员后台续费走 AdminRenewServiceInstance，不经过这里，不拦。
	if r := route_policy.RenewBlocked(ctx, existing.Id); r != nil {
		hlog.CtxInfof(ctx, "renew rejected: si=%d 所在线路 %d「%s」已停止续费", existing.Id, r.ID, r.Name)
		errdetail.Set(ctx, "线路「"+r.Name+"」")
		return resp, code.RouteRenewDisabled
	}
	// 按量付费没有「续几个周期」这回事：postpaid 由 invoice_generation 事后出账、
	// hourly 由 billing_engine/hourly_billing 逐小时扣款，expires_at 不是"服务买到哪天"
	// 而是下一个出账点。放行的话用户会按包周期单价预付一笔钱，实例照旧被按量扣第二遍，
	// 而 expires_at 被平白推后 —— 双重收费 + 出账点错位。
	if existing.BillingType == "postpaid" || string(existing.BillingCycle) == "hourly" {
		hlog.CtxWarnf(ctx, "renew rejected: si=%d is pay-as-you-go (billing_type=%s cycle=%s)",
			existing.Id, existing.BillingType, string(existing.BillingCycle))
		return resp, code.RenewNotAllowed
	}

	periods := int32(1)
	if req.Periods != nil && *req.Periods > 0 {
		periods = *req.Periods
	}

	perCycle, from, rc := renewPerCycle(ctx, globals.DB.Pool, existing)
	if rc != code.Success {
		return resp, rc
	}
	discount := pricing_service.PeriodsDiscount(periods)
	total := money.Format(money.Parse(perCycle).Mul(decimal.NewFromInt32(periods)).Mul(discount))

	couponCode := ""
	if req.CouponCode != nil {
		couponCode = *req.CouponCode
	}
	// 续费一律沿用实例自身的计费周期：定价（上面 ResolvePerCycle）用的是
	// existing.BillingCycle，延长周期也必须用同一个，否则客户端可传 billing_cycle=4
	// 用「月付单价」买到「一年时长」。req.BillingCycle 不再参与，避免两端周期错配。
	ord, bizCode := createChangeOrder(ctx, existing, &changeOrderParams{
		orderType:    "renew",
		quantity:     periods,
		unitPrice:    perCycle,
		amount:       total,
		billingCycle: string(existing.BillingCycle),
		couponCode:   couponCode,
		discount:     discount.String(),
		priceFrom:    from,
	})
	if bizCode != code.Success {
		hlog.CtxErrorf(ctx, "renew ServiceInstance create order failed, id=%v code=%d", req.Id, bizCode)
		return resp, bizCode
	}

	resp.OrderId = ord.Id
	resp.OrderNo = ord.OrderNo
	resp.PayableAmount = ord.PayableAmount
	return resp, code.Success
}

// RenewPerCycle 按编号查这台机器续一个周期多少钱，和真续费收的是同一个数。算不出来返回空串。
func RenewPerCycle(ctx context.Context, instanceID int64) string {
	si := repo.NewServiceInstanceRepo().FindByID(ctx, instanceID)
	if si == nil {
		return ""
	}
	perCycle, _, rc := renewPerCycle(ctx, globals.DB.Pool, si)
	if rc != code.Success {
		return ""
	}
	return money.Normalize(perCycle)
}

// renewPerCycle 这台机器续一个周期多少钱：方案配了 renewal_price 就按续费价算（首年优惠价 + 续费恢复原价）；
// 没配的，约了下周期降配按降配后的价（续的是降配以后的周期），没约沿用实例现价；
// 现价也为 0 时才回退到计价方案推算。判定收敛在 renewal_policy 一处，与 RenewalPreview / 自动续费扣费同源，
// 避免"试算价"和"下单价"对不上。from 是这个价哪来的（renewal_policy.From*）。
func renewPerCycle(ctx context.Context, q postgres.Querier, si *entity.ServiceInstance) (perCycle, from string, rc int) {
	r := renewal_policy.ResolvePerCycleIn(ctx, q, renewal_policy.Input{
		ProductID:    si.ProductId,
		BillingType:  si.BillingType,
		BillingCycle: string(si.BillingCycle),
		CurrentPrice: si.CurrentPrice,
		PendingPrice: renewal_policy.PendingOf(any(si.Extra)).Price,
	})
	if !money.IsPositive(r.PerCycle) {
		perCycle, rc = computeCyclePrice(ctx, q, si.ProductId)
		return perCycle, renewal_policy.FromCurrent, rc
	}
	return r.PerCycle, r.Source, code.Success
}
