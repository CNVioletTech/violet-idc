package order_service

import (
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/configrows"
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	pricingpb "Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/addon_policy"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"google.golang.org/protobuf/types/known/structpb"
)

// 订单类型 (HTTP API 取值: 1新购 2续费 3升级 4降级 5退订)
const (
	orderTypeNewPurchase = 1
	orderTypeRenewal     = 2
	orderTypeUpgrade     = 3
	orderTypeDowngrade   = 4
	orderTypeAddon       = 5
)

// defaultOrderExpire 订单过期时长的兜底值（配置未加载时用）。
const defaultOrderExpire = 2 * time.Hour

// OrderExpireDuration 订单未支付的有效期，取 APP_BILLING_ORDER_EXPIRE。
//
// 导出是给 cart_service 用的：购物车结算走的是自己那条建单路径，
// 此前写死 30 分钟，与这里的可配值各行其是 —— 同一个用户从商品页下单
// 有 2 小时付款，从购物车结算只有 30 分钟，而 order_timeout 用同一套
// expires_at 判超时。两条路径必须取同一个值。
//
// 原来写死 30 分钟。对公转账、跨行汇款、以及"下单后去问一下老板"这些真实
// 场景根本走不完 30 分钟，用户回来时订单已经被 order_timeout 取消了；
// 而一旦调长又会让未支付订单挂过价格调整/优惠券过期。做成可配，默认 2h。
func OrderExpireDuration() time.Duration {
	// 后台「系统配置」里填的分钟数优先（运营能自己调，不用改环境变量重启）
	if globals.DB != nil && globals.DB.Pool != nil {
		if v := strings.TrimSpace(configrows.Get(context.Background(), globals.DB.Pool, "billing.order_expire_minutes")); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return time.Duration(n) * time.Minute
			}
		}
	}
	if globals.Cfg != nil && globals.Cfg.Billing.OrderExpire > 0 {
		return globals.Cfg.Billing.OrderExpire
	}
	return defaultOrderExpire
}

// PaymentExpireDuration 不挂订单的在线支付单（充值）多久没付就关闭；
// 没单独配就跟订单超时一样。
func PaymentExpireDuration() time.Duration {
	if globals.DB != nil && globals.DB.Pool != nil {
		if v := strings.TrimSpace(configrows.Get(context.Background(), globals.DB.Pool, "billing.payment_expire_minutes")); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return time.Duration(n) * time.Minute
			}
		}
	}
	return OrderExpireDuration()
}

// orderTypeName 把 API 的 int32 订单类型映射到 entity 的 type 字符串
func orderTypeName(t int32) (string, bool) {
	switch t {
	case orderTypeNewPurchase, 0: // 0 (未指定) 视为新购
		return "new", true
	case orderTypeRenewal:
		return "renew", true
	case orderTypeUpgrade:
		return "upgrade", true
	case orderTypeDowngrade:
		return "downgrade", true
	case orderTypeAddon:
		return "addon", true
	}
	return "", false
}

// CreateOrder 创建订单 (新购/续费/升降配/退订)
//
// 流程概要 (参见 architecture.md §5.1):
//  1. 校验用户身份与租户（本函数）、风控黑名单（本函数）
//  2. 其余全部在 createOrderCore：商品上架状态 → 计价方案 → specs 白名单 →
//     计价折本位币 → 增值服务 → 优惠券 → 开放 API 额度 → 订单号 → 事务落库 → 事件
//
// 身份解析与内核分离，是为了让管理端代客下单（AdminCreateOrder）复用同一条建单
// 链路：租户由管理员指定而不是从 JWT 推，风控与开放 API 额度不适用，其它规则
// （方案/规格/券/addon/币种）一字不差。
func (s *OrderService) CreateOrder(ctx context.Context, c *app.RequestContext, req *order.CreateOrderReq) (*order.CreateOrderResp, int) {
	var resp order.CreateOrderResp

	// ---- 1. 用户 / 租户 ----
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "CreateOrder: missing user identity")
		return &resp, code.OrderUserIdentityMissing
	}
	tenant := s.tenantRepo.FindByUserId(ctx, userID)
	if tenant == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			tenant = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if tenant == nil {
		hlog.CtxWarnf(ctx, "CreateOrder: tenant not found for user_id=%v", userID)
		return &resp, code.OrderUserIdentityMissing
	}

	// 风控前置：来源 IP / 租户联系方式命中黑名单则拒单
	if ret := riskCheckOrder(ctx, tenant.Id, c.ClientIP()); ret != code.Success {
		return &resp, ret
	}

	ord, ret := s.createOrderCore(ctx, tenant, createOrderInput{
		ProductID:      req.GetProductId(),
		DomainID:       req.GetDomainId(),
		Specs:          req.GetSpecs(),
		BillingType:    req.GetBillingType(),
		BillingCycle:   req.GetBillingCycle(),
		Quantity:       req.GetQuantity(),
		CouponCode:     req.GetCouponCode(),
		AddonIDs:       req.GetAddonIds(),
		SettleCurrency: requestedCurrency(c),
	}, createOrderOptions{reqCtx: c, pricingCtx: c})
	if ret != code.OrderSuccess {
		return &resp, ret
	}

	// 订单标识必须回给调用方：网页端可以下完单再拉一次列表找回来，
	// 开放供货 API 的下游系统没有这个退路。
	resp.OrderId = ord.Id
	resp.OrderNo = ord.OrderNo
	resp.PayableAmount = ord.PayableAmount
	resp.Currency = ord.Currency
	resp.ExchangeRate = ord.ExchangeRate
	resp.ForeignAmount = ord.ForeignAmount
	resp.ExpiresAt = time.Time(ord.ExpiresAt).Format(time.RFC3339)
	return &resp, code.OrderSuccess
}

// createOrderInput 建单内核的业务入参：与用户端 CreateOrderReq 逐字段对应，
// 管理端代客下单把 AdminCreateOrderReq 映射成同一份。
type createOrderInput struct {
	ProductID    int64
	DomainID     int64
	Specs        *structpb.Struct
	BillingType  int32
	BillingCycle int32
	Quantity     int32
	CouponCode   string
	AddonIDs     []int64
	// SettleCurrency 结算币种；空 = 按计价方案的标价币种
	SettleCurrency string
}

// createOrderOptions 建单内核里"谁在下单"相关的差异项。
type createOrderOptions struct {
	// reqCtx 用户端的请求上下文：开放 API 额度与 api_key 来源只在它非 nil 时生效。
	// 管理端代客下单传 nil —— 那不是下游系统在进货。
	reqCtx *app.RequestContext
	// pricingCtx 计价引擎判身份折扣（会员/代理）用的上下文，读 c.Get("tenant_id")。
	// 用户端就是请求本身；管理端代客下单要合成一个挂着目标租户的上下文，
	// 折扣才会按客户自己的等级算而不是按管理员的。
	pricingCtx *app.RequestContext
	// overrideAmount 管理员成交价（本位币）。非空时直接覆盖应付金额，
	// total/discount 仍按计价原样落库，差额记进 adjustment_amount。
	overrideAmount string
	// adminID / adminNotes / extra 代客下单的留痕
	adminID    int64
	adminNotes string
	extra      map[string]any
}

// createOrderCore 建单内核：从商品校验到落库发事件的整条链路，不碰任何身份解析。
//
// 返回落库后的订单实体（Id / OrderNo / ExpiresAt 已填）。
func (s *OrderService) createOrderCore(ctx context.Context, tenant *entity.Tenant, in createOrderInput, opts createOrderOptions) (*entity.Order, int) {
	if tenant == nil {
		return nil, code.OrderUserIdentityMissing
	}

	// ---- 2. 商品 ----
	if in.ProductID <= 0 {
		return nil, code.InvalidProductId
	}
	product := s.productRepo.FindByID(ctx, in.ProductID)
	if product == nil {
		return nil, code.InvalidProductId
	}
	// 商品状态: 1上架 2下架 3维护
	if product.Status != 1 {
		return nil, code.ProductNotAvailable
	}

	// ---- 3. 计价方案 ----
	// 周期必须是商品真的在卖的那几档；billing_type 用请求值**筛选**方案、
	// 落库的值一律从选中的方案取（不接受请求方指定）。
	// 详见 pricing_service.ResolvePlan：此前是"匹配不上就放宽条件重查"，
	// 结果拿月付方案的价格配年付折扣，一年的服务只收 0.85 个月的钱；
	// 而不带 billing_type 筛选时，按量付费（postpaid）+ 不选周期会落到
	// priority 更高的 prepaid 月付方案上 —— 用户按小时价下单、系统按包月记账。
	resolved, planCode := pricing_service.Get().ResolvePlan(ctx, product.Id, in.BillingCycle, in.BillingType)
	if planCode != code.PricingSuccess {
		hlog.CtxWarnf(ctx, "CreateOrder: resolve pricing plan failed product_id=%v cycle=%v billing_type=%v code=%d",
			product.Id, in.BillingCycle, in.BillingType, planCode)
		return nil, planCode
	}
	plan := resolved.Plan

	// ---- 3b. specs 白名单 ----
	// 用户提交的规格必须落在商品自己定义的 pricing_items ∪ spec_templates 里，
	// `*_limit` 配额键与 `_` 开头的服务端内部键不接受用户传入（后者就地剔除）。
	// 与升降配走同一套规则（service_instance_service.ValidatePurchaseSpecs），
	// 此前只有变配接口有这道闸，新购这条正门是敞开的：
	// specs 原样进 order_items.specs_snapshot，开通时又原样进 service_instances.specs。
	// 在计价之前校验，非法规格不必先算一遍价。
	specsSnap := structToMap(in.Specs)
	// 白名单取自**已经定死的那张方案**（resolved.Plan），不是"商品 priority 最高的方案"：
	// pricing_items 挂在方案上，两者不是同一张时会出现"按别的方案校验规格"。
	if vc := service_instance_service.ValidatePurchaseSpecs(ctx, product.Id, plan, specsSnap); vc != code.Success {
		return nil, vc
	}

	// ---- 4. 订单类型 ----
	// CreateOrderReq 中无 order_type 字段, 默认新购
	typeStr, ok := orderTypeName(orderTypeNewPurchase)
	if !ok {
		return nil, code.InvalidOrderType
	}

	// ---- 5 / 5a. 单价（定价引擎 → 折本位币）----
	quantity := in.Quantity
	if quantity <= 0 {
		quantity = 1
	}
	quote, qc := quoteLine(ctx, opts.pricingCtx, product, resolved, in.Specs, in.BillingType)
	if qc != code.OrderSuccess {
		return nil, qc
	}
	unitPrice := quote.UnitPrice
	orderCurrency, exchangeRate := quote.PlanCurrency, quote.ExchangeRate

	goodsAmount := money.MulInt(unitPrice, int64(quantity))

	// ---- 5b. 增值服务 ----
	// 走 addon_policy 这个唯一入口，和购物车结算同一套规则（必选项强制计入、
	// one_time 只收一次、其余按数量放大）。此前这条路径**完全不收 addon 的钱**，
	// 而前端 market/buy 页把 addon 算进了「应付」展示价，等于用户看着含 addon 的价
	// 下单、平台只收不含 addon 的钱。
	// Strict=true：勾了不属于本商品或已停用的 addon 直接报错，不静默忽略——
	// 静默忽略同样会让付的钱和看到的价对不上。
	addonRes, addonCode := addon_policy.Resolve(ctx, addon_policy.ResolveReq{
		ProductID: product.Id,
		AddonIDs:  in.AddonIDs,
		Quantity:  quantity,
		Strict:    true,
	})
	if addonCode != code.CartSuccess {
		return nil, addonCode
	}
	subtotal := money.Add(goodsAmount, addonRes.Total)

	// ---- 6. 优惠券 (可选) ----
	var (
		discountAmount = "0.00"
		couponID       int64
	)
	cc := in.CouponCode
	if cc != "" {
		// 优惠券码框里填的可能是渠道码：绑定渠道 + 发券，换成发的那张券当单抵扣；
		// 没券可抵时 cc 变成空串，这一单不抵扣。绑不上（老客户 / 已有推荐来源…）直接拒单说清原因。
		var ret int
		if cc, ret = resolveCheckoutCode(ctx, tenant.Id, cc); ret != code.Success {
			return nil, ret
		}
	}
	if cc != "" {
		// 抵扣基数用 goodsAmount 而不是 subtotal：券只抵商品金额，不抵增值服务。
		// 这也是补 addon 之前的既有口径（那时 subtotal 本就不含 addon），
		// 换成 subtotal 等于在没人拍板的情况下静默放大了每一张券的折扣。
		res, errCode := coupon_policy.Evaluate(ctx, coupon_policy.EvalReq{
			Code:          cc,
			TenantID:      tenant.Id,
			ProductID:     product.Id,
			Subtotal:      goodsAmount,
			OtherDiscount: money.MulInt(quote.MemberDiscount, int64(quantity)),
		})
		if errCode != code.CouponSuccess {
			return nil, errCode
		}
		discountAmount = res.Discount
		couponID = res.CouponID
	}

	payable := money.SubFloor0(subtotal, discountAmount)

	// ---- 6a. 管理员成交价 ----
	// 恒等式 payable = total - discount + adjustment：成交价覆盖应付，差额落 adjustment_amount，
	// 计价原貌（total/discount）不动，事后能看出"引擎算出多少、管理员改成了多少"。
	adjustment := "0.00"
	if opts.overrideAmount != "" {
		ov, err := money.ParseStrict(opts.overrideAmount)
		if err != nil || ov.IsNegative() {
			return nil, code.InvalidAmount
		}
		overrideStr := money.Format(ov)
		adjustment = money.Sub(overrideStr, payable)
		payable = overrideStr
	}

	// 结算币种：客户在购买页选了就按客户的（本位币应付额按该币汇率折算），
	// 没选按计价方案的标价币种。orderCurrency/exchangeRate 从这里起表示"用什么币收"。
	settleCode, settleRate, foreignAmount, err := settleIn(ctx, globals.DB.Pool,
		in.SettleCurrency, orderCurrency, exchangeRate, payable)
	if err != nil {
		hlog.CtxErrorf(ctx, "CreateOrder: 结算币种 %s 无可用汇率: %v", in.SettleCurrency, err)
		return nil, code.ExchangeRateMissing
	}
	orderCurrency, exchangeRate = settleCode, settleRate

	// ---- 6b. 开放供货 API 风控 ----
	// 只对携带 API Key 的请求生效；网页端下单、管理端代客下单（reqCtx=nil）不走这里。
	// 放在金额算完之后：单笔/单日额度判的就是这个 payable。
	// releaseQuota 必须在订单落库之后才放锁（见 checkOpenAPIQuota 注释）：
	// defer 兜住所有提前 return 的分支，落库后再显式放一次（幂等）。
	quotaCode, releaseQuota := checkOpenAPIQuota(ctx, opts.reqCtx, product.Id, payable)
	defer releaseQuota()
	if quotaCode != code.OrderSuccess {
		return nil, quotaCode
	}

	// ---- 7. 订单号 + 过期时间 ----
	orderNo := generateOrderNo(tenant.Id)
	expiresAt := time.Now().Add(OrderExpireDuration())

	// ---- 8. 构造 entity.Order ----
	orderEntity := &entity.Order{
		TenantId:         tenant.Id,
		OrderNo:          orderNo,
		Type:             typeStr,
		Status:           0, // 0 待支付
		TotalAmount:      subtotal,
		DiscountAmount:   discountAmount,
		AdjustmentAmount: adjustment,
		PayableAmount:    payable,
		PaidAmount:       "0.00",
		Currency:         orderCurrency,
		ExchangeRate:     exchangeRate,
		ForeignAmount:    foreignAmount,
		ExpiresAt:        types.ZeroNullJsonTime(expiresAt),
		CouponId:         zeronull.Int8(couponID),
		AdminNotes:       zeronull.Text(opts.adminNotes),
	}
	extra := map[string]any{}
	for k, v := range opts.extra {
		extra[k] = v
	}
	// 开放 API 下的单记下密钥来源：单日额度按密钥归集，
	// 事后也能查清某一单是哪个下游系统下的。
	if opts.reqCtx != nil {
		if v, ok := opts.reqCtx.Get(middleware.CtxKeyApiKeyID); ok {
			if akID, _ := v.(int64); akID > 0 {
				extra["api_key_id"] = akID
			}
		}
	}
	if len(extra) > 0 {
		orderEntity.Extra = extra
	}

	// ---- 9. 构造 OrderItem ----
	// 与购物车结算同一约定：不为 addon 另建订单项，而是把明细记进 specs 快照的
	// _addons，金额并进本行 Amount（此时 subtotal 已含 addon）。
	// 快照是事后对账和退款时唯一能还原「当时买了哪些增值服务、单价多少」的地方。
	// specsSnap 已在 3b 校验并清洗过（内部键剔除），这里只往上叠服务端自己写的键。
	if len(addonRes.Addons) > 0 {
		if specsSnap == nil {
			specsSnap = map[string]any{}
		}
		specsSnap["_addons"] = addonRes.Addons
	}
	// 部署区域：契约一直收着 domain_id，服务层却从来不读，开通出来的实例
	// domain_id 恒为空（实测 63 台实例全空），前端资源域于是恒显示「默认」。
	//
	// 记进 specs 快照而不是 orders 表：orders 没有 domain_id 列，而开通是
	// 按 order_item 逐条进行的（购物车可以一单多件），区域本就该按项走。
	// provisionNew 从这里取出来写进 service_instances.domain_id。
	if did := in.DomainID; did > 0 {
		if s.domainRepo.FindByID(ctx, did) == nil {
			return nil, code.InvalidDomainId
		}
		if specsSnap == nil {
			specsSnap = map[string]any{}
		}
		specsSnap["_domain_id"] = did
	}
	pricingSnap := pricingPlanSnapshot(plan)
	itemEntity := &entity.OrderItem{
		ProductId:       product.Id,
		ProductName:     product.Name,
		SpecsSnapshot:   specsSnap,
		PricingSnapshot: pricingSnap,
		Quantity:        int(quantity),
		UnitPrice:       unitPrice,
		Amount:          subtotal,
		Type:            typeStr,
		BillingType:     resolved.BillingType,
		BillingCycle:    zeronull.Text(resolved.BillingCycle),
	}

	// ---- 10. 事务写入 ----
	if !s.orderRepo.CreateOrderWithItems(ctx, orderEntity, []*entity.OrderItem{itemEntity}) {
		hlog.CtxErrorf(ctx, "CreateOrder: failed to insert order_no=%s", orderNo)
		return nil, code.OrderCreateFailed
	}
	// 订单已落库，单日额度的锁可以放了——不必等到函数返回，
	// 后面的事件发布/日志没有必要还占着 api_keys 的行锁。
	releaseQuota()

	// ---- 11. 发布 order.created 事件 ----
	publishOrderEvent(ctx, mq.SubjectOrderCreated, orderEntity, "")
	notify_service.NotifyOrderCreated(ctx, orderEntity)

	hlog.CtxInfof(ctx, "CreateOrder: order_no=%s tenant_id=%d total=%s payable=%s adjustment=%s admin_id=%d",
		orderNo, tenant.Id, subtotal, payable, adjustment, opts.adminID)
	return orderEntity, code.OrderSuccess
}

// lineQuote 一件商品在某张计价方案下的本位币单价（quantity=1）及配套信息。
type lineQuote struct {
	UnitPrice      string // 本位币单价
	MemberDiscount string // 身份折扣额（已含在 UnitPrice 里，只供券的 stackable 判定）
	PlanCurrency   string // 方案标价币种（规范化后）
	ExchangeRate   string // 1 PlanCurrency = N 本位币；本位币标价时为 "1"
}

// quoteLine 按定死的方案给单件商品计价，并折成记账本位币。
//
// 建单（createOrderCore）与管理端换周期重算（AdminAdjustOrder）共用：
// 同一件商品、同一份 specs，换一张方案就该得到同一套算法下的新单价。
func quoteLine(ctx context.Context, pricingCtx *app.RequestContext, product *entity.Product,
	resolved *pricing_service.PlanResolution, specs *structpb.Struct, billingType int32) (*lineQuote, int) {
	plan := resolved.Plan
	// 单价走定价引擎（含规格计价 + 周期折扣），与用户下单前看到的 /pricing/calculate 试算保持一致；
	// 引擎按 quantity 线性放大，故取 quantity=1 的结果作单价再乘数量。
	unitPrice := plan.BasePrice
	if unitPrice == "" {
		unitPrice = "0.00"
	}
	// 会员/代理/活动折扣（已含在 unitPrice 里），券的 stackable 判定要用
	memberDiscount := "0.00"
	if resolved.BillingCycle == "hourly" {
		// 小时计费：单价就是方案小时价（base_price），首小时随订单收，
		// 后续由 billing_engine/hourly_billing 按小时扣。规格计价引擎是
		// 为包周期总价设计的，这里不能用它覆盖小时价。
	} else {
		one := int32(1)
		cycleCode := resolved.CycleCode
		if pricingCtx == nil {
			pricingCtx = app.NewContext(0)
		}
		// 用 CalculateWithPlan 而不是 CalculatePrice：方案已经定过一次，
		// 让计价再自己挑一遍就可能挑到另一张（CalculatePrice 内部同样走
		// ResolvePlan，但多一次查询，且入参稍有出入就会分叉）。
		calcResp, calcCode := pricing_service.Get().CalculateWithPlan(ctx, pricingCtx, &pricingpb.CalculatePriceReq{
			ProductId:    product.Id,
			Specs:        specs,
			BillingType:  billingType,
			BillingCycle: &cycleCode,
			Quantity:     &one,
		}, resolved)
		// 计价失败必须中止下单：原来是"回落方案基础价"，而基础价为空时
		// 就是 "0.00" —— 计价引擎一出问题，订单按 0 元成交。
		// 价格算不出来就没有可成交的价格，报错让用户重试远好过白送。
		if calcCode != code.PricingSuccess || calcResp == nil || calcResp.FinalPrice == "" {
			hlog.CtxErrorf(ctx, "CreateOrder: pricing failed (code=%d) product_id=%v，拒绝下单", calcCode, product.Id)
			if calcCode != code.PricingSuccess {
				return nil, calcCode
			}
			return nil, code.PricingCalcFailed
		}
		unitPrice = calcResp.FinalPrice
		memberDiscount = calcResp.GetMemberDiscount()
	}
	// ---- 折算为记账本位币 ----
	//
	// 计价方案可以用外币标价（pricing_plans.currency），但优惠券、增值服务、
	// 资产账户、出账引擎全是人民币口径——所以在任何折扣掺进来之前就把单价折成
	// CNY，下游一律不再关心币种。反过来做（先按外币算完再折）会让一张「减 50」
	// 的券在 USD 方案上变成减 50 美元。
	//
	// 汇率必须随订单落库：事后要能解释这单当初为什么折成了这个数，
	// 用「现在的汇率」重算是对不上账的。
	q := &lineQuote{
		UnitPrice:      unitPrice,
		MemberDiscount: memberDiscount,
		PlanCurrency:   currency.Normalize(plan.Currency),
		ExchangeRate:   "1",
	}
	if !currency.IsBase(q.PlanCurrency) {
		cnyUnit, rate, err := currency.ToBase(ctx, globals.DB.Pool, unitPrice, q.PlanCurrency)
		if err != nil {
			hlog.CtxErrorf(ctx, "CreateOrder: 币种 %s 无可用汇率, product_id=%v: %v",
				q.PlanCurrency, product.Id, err)
			return nil, code.ExchangeRateMissing
		}
		q.UnitPrice = cnyUnit
		q.ExchangeRate = rate
	}
	return q, code.OrderSuccess
}

// generateOrderNo 生成全局唯一订单号 (yyyymmddHHMMSS + tenantID 末 4 位 + 4 位随机)
//
// 随机位取自 crypto/rand 而不是 math/rand（同 billing_engine.newInvoiceNo）：
// 多副本部署时 math/rand 的默认种子相同，几个实例会生成同一串"随机"数 ——
// 既撞订单号，也让订单号可被外部预测（拿单号能猜到别人的单）。
func generateOrderNo(tenantID int64) string {
	now := time.Now()
	timestamp := now.Format("20060102150405")
	tenantSuffix := tenantID % 10000
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 拿不到随机数就退化到纳秒，仍比固定种子强
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixNano()))
	}
	random := binary.BigEndian.Uint64(b[:]) % 10000
	return fmt.Sprintf("%s%04d%04d", timestamp, tenantSuffix, random)
}

// billing_type / billing_cycle 的整型 ↔ 字符串映射统一在
// pricing_service（billing_cycle.go）：这里曾经另有一份 mapBillingType /
// mapBillingCycle，和计价侧的折扣表对 5 的解释正好相反（这边 hourly、
// 那边 biennially），是 B-04 的根因。现在下单只认 ResolvePlan 的结论。

// pricingPlanSnapshot 把当前计价方案打包为 jsonb 快照
func pricingPlanSnapshot(p *entity.PricingPlan) map[string]any {
	if p == nil {
		return map[string]any{}
	}
	return map[string]any{
		"plan_id":       p.Id,
		"plan_name":     p.Name,
		"billing_type":  p.BillingType,
		"billing_cycle": string(p.BillingCycle),
		"base_price":    p.BasePrice,
		"currency":      p.Currency,
	}
}

// structToMap 将 *structpb.Struct 转为 map[string]any 以写入 jsonb
func structToMap(s any) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	type asMap interface {
		AsMap() map[string]any
	}
	if m, ok := s.(asMap); ok && m != nil {
		if v := m.AsMap(); v != nil {
			return v
		}
	}
	return map[string]any{}
}
