package zone_policy

// 商品「实名要求」（2.6.0.0，需求表 #12 第 2 条，只商业版生效）。
//
// 商品上三选一（product_compliance.realname_policy）：inherit 跟随（不按商品设置）/ on 必须实名 / off 不需要。
// 生效顺序：**商品设了（on / off）听商品 → 商品跟随时看可用区（单独设成 on / off 的）→ 可用区也跟随就看全站开关**。
// 没选可用区的订单（购物车里没带可用区的车行）商品跟随时直接看全站开关。
//
// 只做下单拦截（客户自助下单、开放 API 下单、购物车结算），代客下单只提示；续费、升降配、已经买了的实例不追溯。
// 社区版不生效：整道检查本来就由 RealNameGateEnabled 关掉；读商品设置的那一步也只在商业版实现
// （product_pro.go），社区版恒为 inherit（product_community.go）。

import (
	"context"

	"Printf/backend_template/biz/model/entity"
)

// RealNameBlock 下单被实名拦下的原因。
type RealNameBlock int

const (
	RealNameNotBlocked   RealNameBlock = iota // 不拦
	RealNameBlockProduct                      // 商品设了「必须实名」
	RealNameBlockZone                         // 所选可用区要求（单独设成开，或跟随全站而全站开着）
	RealNameBlockSite                         // 没选可用区，全站开关开着
)

// ValidProductRealNamePolicy 取值是不是 inherit / on / off 之一。
func ValidProductRealNamePolicy(p string) bool {
	switch p {
	case entity.ZonePolicyInherit, entity.ZonePolicyOn, entity.ZonePolicyOff:
		return true
	}
	return false
}

// ProductRealNamePolicy 商品的实名要求；没设置 / 本构建没有这项功能 / 读不到一律 inherit。
func ProductRealNamePolicy(ctx context.Context, productID int64) string {
	if productID <= 0 || !RealNameGateEnabled() {
		return entity.ZonePolicyInherit
	}
	return productRealNamePolicy(ctx, productID)
}

// ApplyProductRealName 在可用区（或全站）算出的实名要求上叠加商品的设置：商品设了 on / off 以商品为准。
func ApplyProductRealName(productPolicy string, base Item) Item {
	switch productPolicy {
	case entity.ZonePolicyOn:
		return Item{Required: true, Policy: productPolicy, Source: "product"}
	case entity.ZonePolicyOff:
		return Item{Required: false, Policy: productPolicy, Source: "product"}
	}
	return base
}

// RealNameBlockFor 客户自助下单买 productID（可用区 zoneID，0 = 没选）时是否要被实名拦下、因为谁。
// 检查在本构建不生效、客户已实名时一律不拦。
func RealNameBlockFor(ctx context.Context, productID, zoneID int64, realNameStatus int16) RealNameBlock {
	if !RealNameGateEnabled() || realNameStatus == realNameVerified {
		return RealNameNotBlocked
	}
	switch ProductRealNamePolicy(ctx, productID) {
	case entity.ZonePolicyOn:
		return RealNameBlockProduct
	case entity.ZonePolicyOff:
		return RealNameNotBlocked
	}
	if zoneID <= 0 {
		if ReadGlobals(ctx).RealName {
			return RealNameBlockSite
		}
		return RealNameNotBlocked
	}
	if ForZone(ctx, zoneID, nil).RealName.Required {
		return RealNameBlockZone
	}
	return RealNameNotBlocked
}
