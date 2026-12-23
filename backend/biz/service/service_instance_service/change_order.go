package service_instance_service

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"google.golang.org/protobuf/types/known/structpb"
)

// changeOrderParams 变配订单参数 (renew/upgrade)
type changeOrderParams struct {
	orderType    string // renew / upgrade
	quantity     int32  // renew=期数, upgrade=1
	unitPrice    string // renew=单周期价, upgrade=新规格单周期价
	amount       string // 订单金额（renew=折后总价, upgrade=补差价）
	billingCycle string // monthly / quarterly / ...
	specs        *structpb.Struct
	dropped      []string // upgrade=升配以后不再生效、要从机器上去掉的规格
	couponCode   string
	// memberDiscount 本单已享受的会员/代理/活动折扣金额，供券的 stackable 判定；
	// 续费按实例现价算、不过定价引擎，恒为空（等同 0）。
	memberDiscount string
	discount       string // renew=这次多期打几折（1 = 没打），升配补差价时按它算；upgrade 为空
	priceFrom      string // renew=单价是哪来的（renewal_policy.From*），约了降配的升配补差价时按它分；upgrade 为空
}

// createChangeOrder 创建变配待支付订单 (architecture §5.2/§5.3 两步式)。
// 订单支付成功后由 provisioning 按 order_items.type 应用变更并写快照。
//
// 注意：本包被 order_service 引用（provisioning），不能反向 import，
// 因此订单构造/优惠券逻辑经由 repo 直接实现（与 order_service.CreateOrder 保持一致语义）。
func createChangeOrder(ctx context.Context, si *entity.ServiceInstance, p *changeOrderParams) (*entity.Order, int) {
	subtotal := money.Normalize(p.amount)
	discountAmount := "0.00"
	var couponID int64
	if p.couponCode != "" {
		res, bizCode := coupon_policy.Evaluate(ctx, coupon_policy.EvalReq{
			Code:          p.couponCode,
			TenantID:      si.TenantId,
			ProductID:     si.ProductId,
			Subtotal:      subtotal,
			OtherDiscount: p.memberDiscount,
		})
		if bizCode != code.CouponSuccess {
			return nil, bizCode
		}
		discountAmount, couponID = res.Discount, res.CouponID
	}
	payable := money.SubFloor0(subtotal, discountAmount)

	ord := &entity.Order{
		TenantId:       si.TenantId,
		OrderNo:        generateChangeOrderNo(si.TenantId),
		Type:           p.orderType,
		Status:         0, // 待支付
		TotalAmount:    subtotal,
		DiscountAmount: discountAmount,
		PayableAmount:  payable,
		PaidAmount:     "0.00",
		// 续费/变配一律按本位币结算：金额来自 service_instances.current_price，
		// 那个字段存的就是开通时折算好的 CNY，不带币种信息。
		// 让外币客户续费也看到原币，需要先把币种记到实例上，属于后续工作。
		Currency:      currency.Base(),
		ExchangeRate:  "1",
		ForeignAmount: money.Normalize(payable),
		ExpiresAt:     types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute)),
		CouponId:      zeronull.Int8(couponID),
	}
	specsSnap := map[string]any{}
	if p.specs != nil {
		specsSnap = p.specs.AsMap()
	}
	// base：开单时机器的样子，付款时据它核对机器变没变（change_guard.go）
	snap := map[string]any{"per_cycle": p.unitPrice, "change_type": p.orderType, "base": instanceBase(si)}
	if p.discount != "" {
		snap["discount"] = p.discount
	}
	if p.priceFrom != "" {
		snap["price_from"] = p.priceFrom
	}
	if len(p.dropped) > 0 {
		snap["dropped"] = p.dropped
	}
	item := &entity.OrderItem{
		ServiceInstanceId: zeronull.Int8(si.Id),
		ProductId:         si.ProductId,
		ProductName:       si.Name,
		SpecsSnapshot:     specsSnap,
		PricingSnapshot:   snap,
		Quantity:          int(p.quantity),
		UnitPrice:         money.Normalize(p.unitPrice),
		Amount:            payable,
		Type:              p.orderType,
		BillingType:       si.BillingType,
		BillingCycle:      zeronull.Text(p.billingCycle),
	}
	if !repo.NewOrderRepo().CreateOrderWithItems(ctx, ord, []*entity.OrderItem{item}) {
		return nil, code.OrderCreateFailed
	}
	return ord, code.Success
}

// generateChangeOrderNo 生成变配订单号（与 order_service.generateOrderNo 同构）
//
// 随机位走 crypto/rand：math/rand 默认种子在多副本部署下相同，
// 几个实例会生成同一串"随机"数（既撞号也可被外部预测）。
func generateChangeOrderNo(tenantID int64) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixNano()))
	}
	return fmt.Sprintf("%s%04d%04d", time.Now().Format("20060102150405"), tenantID%10000,
		binary.BigEndian.Uint64(b[:])%10000)
}

// billingCycleIntToStr 协议整型周期 → 字符串：1月 2季 3半年 4年
func billingCycleIntToStr(c int32) string {
	switch c {
	case 2:
		return "quarterly"
	case 3:
		return "semi_annually"
	case 4:
		return "annually"
	default:
		return "monthly"
	}
}

// tenantIDFromCtx 从请求上下文取 TenantResolver 注入的租户 ID
func tenantIDFromCtx(c interface{ Get(string) (any, bool) }) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if id, ok := v.(int64); ok {
			return id
		}
	}
	return 0
}

// requireTenant 取当前请求租户。用户端计费接口挂的是 JWTAuthOptional，会放行
// 匿名请求（tid=0），所以所有权校验必须 fail-closed：租户缺失一律视为未授权。
// 历史写法 `tid > 0 && tid != existing.TenantId` 在 tid=0 时会整体短路放行，
// 导致匿名可操作任意实例（退订/变配越权）。
func requireTenant(c interface{ Get(string) (any, bool) }) (int64, bool) {
	tid := tenantIDFromCtx(c)
	if tid <= 0 {
		return 0, false
	}
	return tid, true
}
