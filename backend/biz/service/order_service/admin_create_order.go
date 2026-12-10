package order_service

import (
	"context"
	"fmt"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// tenantStatusCancelled tenants.status 的「注销」值（1正常 2冻结 3欠费 4注销）。
const tenantStatusCancelled int16 = 4

// AdminCreateOrder 管理端代客下单。
//
// 与用户端 CreateOrder 共用 createOrderCore：商品/方案/规格/券/增值服务/币种一套规则。
// 差异只有三点：
//   - 租户由管理员指定（不存在 / 已注销拒绝），不从 JWT 推；
//   - 不过风控黑名单、不过开放 API 额度——那两道闸拦的是客户与下游系统，不是运营；
//   - override_amount 非空时应付金额直接按管理员成交价，差额落 adjustment_amount，
//     计价原貌（total/discount）保持不变，事后能看出"引擎算多少、改成了多少"。
//
// 身份折扣按目标租户算（合成一个挂着 tenant_id 的计价上下文），不是按管理员。
func (s *OrderService) AdminCreateOrder(ctx context.Context, c *app.RequestContext, req *order.AdminCreateOrderReq) (*order.OrderInfo, int) {
	info, _, ret := s.AdminCreateOrderWithNotice(ctx, c, req)
	return info, ret
}

// AdminCreateOrderWithNotice 同 AdminCreateOrder，另回一条给管理员看的非阻断提示
// （客户未实名而所选可用区要求实名，见 zone_realname.go）；没有提示时为 nil。
func (s *OrderService) AdminCreateOrderWithNotice(ctx context.Context, c *app.RequestContext, req *order.AdminCreateOrderReq) (*order.OrderInfo, *AdminOrderNotice, int) {
	info, notice, _, ret := s.AdminCreateOrderWithNotices(ctx, c, req)
	return info, notice, ret
}

// AdminCreateOrderWithNotices 同 AdminCreateOrderWithNotice，另回线路的提示（第三步一期）：
// 代客下单越过了线路的新购开关、停用、可见范围或可用区售罄时，订单照常创建，提示管理员客户自己下单会被拦下，
// 并在订单的管理员备注里留一行痕。没有提示时为 nil。
func (s *OrderService) AdminCreateOrderWithNotices(ctx context.Context, c *app.RequestContext, req *order.AdminCreateOrderReq) (*order.OrderInfo, *AdminOrderNotice, *AdminOrderNotice, int) {
	tenant := s.tenantRepo.FindByID(ctx, req.GetTenantId())
	if tenant == nil {
		hlog.CtxWarnf(ctx, "AdminCreateOrder: tenant not found id=%d", req.GetTenantId())
		return nil, nil, nil, code.OrderTenantNotFound
	}
	if tenant.Status == tenantStatusCancelled {
		return nil, nil, nil, code.OrderTenantUnavailable
	}

	adminID, label := adminActor(c)
	override := strings.TrimSpace(req.GetOverrideAmount())
	if override != "" {
		d, err := money.ParseStrict(override)
		if err != nil || d.IsNegative() {
			return nil, nil, nil, code.InvalidAmount
		}
		override = money.Format(d)
	}
	remark := strings.TrimSpace(req.GetRemark())
	notes := "管理员代客下单（" + label + "）"
	if remark != "" {
		notes += "：" + remark
	}
	extra := map[string]any{"admin_created": true, "admin_id": adminID}
	if override != "" {
		extra["override_amount"] = override
	}

	pricingCtx := app.NewContext(0)
	pricingCtx.Set("tenant_id", tenant.Id)

	var placement route_policy.PurchaseResult
	ord, ret := s.createOrderCore(ctx, tenant, createOrderInput{
		ProductID:      req.GetProductId(),
		RouteID:        req.GetRouteId(),
		DomainID:       req.GetDomainId(),
		Specs:          req.GetSpecs(),
		BillingType:    req.GetBillingType(),
		BillingCycle:   req.GetBillingCycle(),
		Quantity:       req.GetQuantity(),
		CouponCode:     strings.TrimSpace(req.GetCouponCode()),
		AddonIDs:       req.GetAddonIds(),
		SettleCurrency: strings.ToUpper(strings.TrimSpace(req.GetCurrency())),
	}, createOrderOptions{
		pricingCtx:     pricingCtx,
		overrideAmount: override,
		adminID:        adminID,
		adminNotes:     notes,
		extra:          extra,
		admin:          true,
		placement:      &placement,
	})
	if ret != code.OrderSuccess {
		return nil, nil, nil, ret
	}
	hlog.CtxInfof(ctx, "AdminCreateOrder: admin=%d tenant=%d order_no=%s payable=%s override=%q",
		adminID, tenant.Id, ord.OrderNo, ord.PayableAmount, override)
	// 可用区：勾了线路的商品由线路推出来，否则就是请求里的 domain_id
	zoneID := req.GetDomainId()
	if placement.Route != nil {
		zoneID = placement.ZoneID
	}
	var routeNotice *AdminOrderNotice
	if len(placement.Notices) > 0 {
		msg := strings.Join(placement.Notices, "；")
		appendAdminNotes(ctx, ord.Id, "代客下单越过线路限制："+msg)
		routeNotice = &AdminOrderNotice{Code: code.RouteNewDisabled,
			Message: msg + "。代客下单不受这些限制，订单已创建；客户自己下单会被拦下。"}
	}
	return s.adminOrderInfo(ctx, ord.Id), adminRealNameNotice(ctx, tenant, req.GetProductId(), zoneID), routeNotice, code.OrderSuccess
}

// adminOrderInfo 按管理端详情的口径重新读一遍订单并组装 OrderInfo
// （商品/规格来自 order_items 快照，租户/用户名批量补齐）。
func (s *OrderService) adminOrderInfo(ctx context.Context, orderID int64) *order.OrderInfo {
	row := s.orderRepo.FindByID(ctx, orderID)
	if row == nil {
		return nil
	}
	info := utils.Copy[order.OrderInfo](row)
	enrichOrderInfo(ctx, s.orderRepo, info, row)
	enrichOrderIdentities(ctx, []*order.OrderInfo{info})
	return info
}

// adminActor 当前操作的管理员：ID（finance-ledger §4 口径，utils.CurrentAdminID）
// 与一个给 admin_notes 用的可读标签（有用户名带用户名，没有就只带 ID）。
func adminActor(c *app.RequestContext) (int64, string) {
	id := utils.CurrentAdminID(c)
	if c != nil {
		if v, ok := c.Get("admin_id"); ok {
			if a, ok := v.(*middleware.AdminIdentity); ok && a != nil && a.Username != "" {
				return id, fmt.Sprintf("%s(#%d)", a.Username, id)
			}
		}
	}
	return id, fmt.Sprintf("#%d", id)
}

// appendAdminNotes 往 orders.admin_notes 追加一行留痕（已有内容时换行接在后面）。
func appendAdminNotes(ctx context.Context, orderID int64, line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE orders SET admin_notes = CONCAT_WS(E'\n', NULLIF(admin_notes, ''), $2::text), updated_at = NOW() WHERE id = $1`,
		orderID, line); err != nil {
		hlog.CtxWarnf(ctx, "appendAdminNotes: order_id=%d: %v", orderID, err)
	}
}

// orderExpired 订单是否已过待支付有效期。
func orderExpired(o *entity.Order) bool {
	if o == nil {
		return false
	}
	exp := o.ExpiresAt.ToTime()
	return !exp.IsZero() && exp.Before(nowFunc())
}
