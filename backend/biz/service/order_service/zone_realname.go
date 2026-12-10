package order_service

// 下单时检查实名（交付模块 B2 + 2.6.0.0 商品「实名要求」，规则见 biz/service/zone_policy.RealNameBlockFor）。
//
// 生效顺序：商品设了（必须 / 不需要）听商品 → 商品跟随时看可用区 → 可用区也跟随（或没选可用区）看全站开关。
// 客户自助下单（CreateOrder，含开放 API 下单）和购物车结算（cart_service.Checkout）拦；
// 管理员代客下单不拦，只在响应里带一条提示（AdminCreateOrderNotice）。
// 被商品拦回 72934「该商品要求实名」，选了可用区被拦回 72920「所选可用区要求实名」，
// 没选可用区被全站开关拦回 72933「本站要求实名」。
// 社区版不生效（没有实名功能，客户无从完成实名），由 zone_policy.RealNameGateEnabled 统一判断。

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// realNameBlockCode 拦下原因 → 回给客户的错误码。
func realNameBlockCode(b zone_policy.RealNameBlock) int {
	switch b {
	case zone_policy.RealNameBlockProduct:
		return code.ProductRealNameRequired
	case zone_policy.RealNameBlockZone:
		return code.ZoneRealNameRequired
	case zone_policy.RealNameBlockSite:
		return code.SiteRealNameRequired
	}
	return code.Success
}

// zoneRealNameGate 商品 / 可用区（没选可用区时看全站开关）要求实名而客户还没通过时拦下。
func zoneRealNameGate(ctx context.Context, tenant *entity.Tenant, productID, zoneID int64) int {
	if tenant == nil {
		return code.Success
	}
	b := zone_policy.RealNameBlockFor(ctx, productID, zoneID, tenant.RealNameStatus)
	if b == zone_policy.RealNameNotBlocked {
		return code.Success
	}
	hlog.CtxInfof(ctx, "CreateOrder: 商品 %d / 可用区 %d（0 = 没选）要求实名（原因 %d），租户 %d 未实名（status=%d），拦下",
		productID, zoneID, b, tenant.Id, tenant.RealNameStatus)
	return realNameBlockCode(b)
}

// productHasRoutes 商品勾了可售线路（可用区由线路推出，实名检查挪到线路判定之后）。
func productHasRoutes(ctx context.Context, productID int64) bool {
	return route_policy.HasRoutes(ctx, productID)
}

// AdminOrderNotice 代客下单的非阻断提示。
type AdminOrderNotice struct {
	// Code 提示码，与客户自助下单被拦时的错误码相同（72934 / 72920 / 72933）
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// adminRealNameNotice 代客下单：客户未实名而商品 / 可用区（没选时看全站开关）要求实名时给管理员一条提示（不拦）。
func adminRealNameNotice(ctx context.Context, tenant *entity.Tenant, productID, zoneID int64) *AdminOrderNotice {
	if tenant == nil {
		return nil
	}
	switch zone_policy.RealNameBlockFor(ctx, productID, zoneID, tenant.RealNameStatus) {
	case zone_policy.RealNameBlockProduct:
		return &AdminOrderNotice{
			Code:    code.ProductRealNameRequired,
			Message: "该客户还没有完成实名认证，而这个商品要求实名。代客下单不受限制，订单已创建；客户自己下单会被拦下。",
		}
	case zone_policy.RealNameBlockSite:
		return &AdminOrderNotice{
			Code:    code.SiteRealNameRequired,
			Message: "该客户还没有完成实名认证，而本站要求实名才能下单。代客下单不受限制，订单已创建；客户自己下单会被拦下。",
		}
	case zone_policy.RealNameBlockZone:
		return &AdminOrderNotice{
			Code:    code.ZoneRealNameRequired,
			Message: "该客户还没有完成实名认证，而所选可用区要求实名。代客下单不受限制，订单已创建；客户自己在这个可用区下单会被拦下。",
		}
	}
	return nil
}
