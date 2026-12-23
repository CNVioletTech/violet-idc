// Package cart_service 购物车：多商品暂存与合并结算。
//
// 结算复用现有能力：逐条走计价引擎（各自享周期/会员/代理/活动折扣）
// → 叠加选中的增值服务(addon) → 构造多条 OrderItem → CreateOrderWithItems。
// 支付与开通链路无需改动：ProvisionFromOrder 已按 order_item 逐条开通。
package cart_service

import (
	"Printf/backend_template/biz/service/addon_policy"
	"Printf/backend_template/biz/service/notify_service"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	pricingpb "Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/speckeys"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

var (
	svc  *CartService
	once sync.Once
)

type CartService struct {
	cartRepo    repo.CartItemRepo
	addonRepo   repo.ProductAddonRepo
	productRepo repo.ProductRepo
	orderRepo   repo.OrderRepo
}

func Get() *CartService {
	once.Do(func() {
		svc = &CartService{
			cartRepo:    repo.NewCartItemRepo(),
			addonRepo:   repo.NewProductAddonRepo(),
			productRepo: repo.NewProductRepo(),
			orderRepo:   repo.NewOrderRepo(),
		}
	})
	return svc
}

// tenantOf 取当前租户（tenant_resolver 已注入并惰性建租户）。
func tenantOf(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			return t
		}
	}
	return 0
}

// CartLine 购物车条目（含实时计价结果）。
type CartLine struct {
	Id           int64           `json:"id"`
	ProductId    int64           `json:"product_id"`
	ProductName  string          `json:"product_name"`
	Specs        map[string]any  `json:"specs"`
	Quantity     int32           `json:"quantity"`
	BillingType  int32           `json:"billing_type"`
	BillingCycle int32           `json:"billing_cycle"`
	AddonIds     []int64         `json:"addon_ids"`
	Addons       []CartLineAddon `json:"addons"`
	UnitPrice    string          `json:"unit_price"`    // 单个周期/份的价格（含折扣，不含 addon）
	AddonAmount  string          `json:"addon_amount"`  // 增值服务合计
	GoodsAmount  string          `json:"goods_amount"`  // 商品金额（unit_price × quantity，不含 addon）——用券抵扣的基数
	Amount       string          `json:"amount"`        // 该条目小计（goods_amount + addon_amount）
	DiscountName string          `json:"discount_name"` // 命中的会员/代理/活动折扣名

	// 以下金额字段一律是记账本位币 CNY。Currency 是该商品计价方案的标价币种，
	// 供前端按 ForeignUnitPrice 展示原币；ExchangeRate 是本次取到的汇率。
	Currency         string `json:"currency"`
	ExchangeRate     string `json:"exchange_rate"`
	ForeignUnitPrice string `json:"foreign_unit_price"`

	// 线路（第三步一期）：商品勾了可售线路时由线路推出可用区。没有为 0 / 空串。
	RouteId    int64  `json:"route_id"`
	RouteName  string `json:"route_name"`
	DomainId   int64  `json:"domain_id"`
	DomainName string `json:"domain_name"`

	// Unavailable 该条目当前无法结算（所选周期已停售 / 计价失败 / 线路停售）。
	// 前端据此标灰并提示改周期或删除；金额字段此时全为 0，且不计入合计。
	Unavailable bool `json:"unavailable,omitempty"`
	// UnavailableCode 不可结算的原因码（线路停售等，与结算时回的错误码一致）；计价类原因为 0
	UnavailableCode int `json:"unavailable_code,omitempty"`

	// 计价方案定的计费方式（不是用户在购物车里填的那两个整型）。
	// 结算时 order_item 落的是这两个值，见 Checkout。
	planBillingType  string
	planBillingCycle string
	// plan 本条明细实际成交的那张计价方案。结算时的 specs 白名单要按它取
	// pricing_items —— 白名单和成交价必须来自同一张方案（见 ValidatePurchaseSpecs）。
	plan *entity.PricingPlan
}

// lineError 带业务错误码的明细计价失败。
// 购物车结算要把「周期不对」「计价失败」如实回给用户，
// 一律回 CartProductNotFound 的话客服只会看到"商品已下架"。
type lineError struct {
	code int
	msg  string
}

func (e *lineError) Error() string { return e.msg }

type CartLineAddon struct {
	Id    int64  `json:"id"`
	Name  string `json:"name"`
	Price string `json:"price"`
}

// cartCatalog 一次购物车请求内的商品/增值服务预取结果。
//
// 购物车逐条计价，商品与增值服务这两项只取决于 product_id，同一次请求里
// 反复查是纯浪费：实测 60 条购物车打出 60 条 products + 120 条 product_addons
// （生成的 FindList 自带 COUNT(*)，一次调用两条 SQL）。预取后这两项各 1 条。
//
// 计价引擎那一跳没有并进来：单价取决于条目自己的 specs / billing_cycle /
// quantity 与当时命中的会员/代理/活动折扣，不是 product_id 的函数，
// 合并会改价格 —— 计费正确性比省几条查询重要得多。
type cartCatalog struct {
	products map[int64]*entity.Product
	addons   map[int64][]entity.ProductAddon
}

// loadCatalog 按整车条目预取商品与已启用的增值服务
func (s *CartService) loadCatalog(ctx context.Context, items []entity.CartItem) *cartCatalog {
	ids := make([]int64, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ProductId)
	}
	return &cartCatalog{
		products: s.productRepo.FindByIDs(ctx, ids),
		// status=1 与被替换掉的 addonsOf 里的 enabled 取值一致
		addons: s.addonRepo.FindByProductIds(ctx, ids, 1),
	}
}

// pricedLine 计价一条购物车条目（复用计价引擎 + 叠加 addon）。
// cat 由调用方对整车预取，不能为 nil。
// strict=true（结算路径）时，勾选的增值服务已停用/不属于本商品会直接报错；
// strict=false（列表展示）时静默忽略，否则一条脏 addon_ids 会让整车打不开。
func (s *CartService) pricedLine(ctx context.Context, c *app.RequestContext, item *entity.CartItem, cat *cartCatalog, strict bool) (*CartLine, error) {
	product := cat.products[item.ProductId]
	if product == nil {
		return nil, fmt.Errorf("product %d not found", item.ProductId)
	}
	line := &CartLine{
		Id:           item.Id,
		ProductId:    item.ProductId,
		ProductName:  product.Name,
		Quantity:     int32(item.Quantity),
		BillingType:  int32(item.BillingType),
		BillingCycle: int32(item.BillingCycle),
		Specs:        anyToMap(item.Specs),
		AddonIds:     anyToInt64Slice(item.AddonIds),
	}

	// 计费方式一律以计价方案为准：购物车里存的 billing_type/billing_cycle 是
	// 用户提交的整型，此前直接 billingTypeName/billingCycleName 落进 order_item，
	// 而 billingCycleName 对 1..4 以外的值一律回落 "monthly" —— 一条
	// billing_cycle=5 的明细能拿到 0.80 的周期折扣却按月付落库。
	resolved, planCode := pricing_service.Get().ResolvePlan(ctx, item.ProductId, line.BillingCycle, line.BillingType)
	if planCode != code.PricingSuccess {
		return nil, &lineError{code: planCode,
			msg: fmt.Sprintf("product %d: 计费周期 %d / 计费方式 %d 不可用 (code=%d)",
				item.ProductId, line.BillingCycle, line.BillingType, planCode)}
	}
	line.planBillingType = resolved.BillingType
	line.planBillingCycle = resolved.BillingCycle
	line.plan = resolved.Plan

	// 线路（第三步一期）：与直购 createOrderCore 同一个判定入口（route_policy.ResolvePurchase），
	// 放在规格白名单之前，注入的上游参数（魔方 V10 的 line_id）和客户选的规格一起过校验、计价。
	// 车行上的线路 / 可用区记在 specs 的 _route_id / _domain_id 里（加购时服务端写的）。
	if f := s.resolveLineRoute(ctx, c, item, line); f != nil {
		return nil, f
	}

	// specs 白名单：紧跟在方案定死之后、计价之前，与直购 create_order 同序
	// （见 create_order.go 的「3b. specs 白名单」——那里也是先 ResolvePlan 再校验再计价）。
	//
	// 原先这道闸放在 Checkout 里、pricedLine 返回之后，于是非法规格要先完整跑一遍
	// 计价引擎（查方案、算规格项、套会员/代理/活动折扣、可能还要取一次汇率）才被拒。
	// 一次结算里的每一条明细都这样，等于给"拿脏 specs 反复戳结算接口"这件事
	// 免费提供了算力；顺带还让计价日志里堆满从未成交的行。
	//
	// 白名单取自**已经定死的那张方案**（resolved.Plan），不是"商品 priority 最高的方案"：
	// pricing_items 挂在方案上，两者不是同一张时会出现"按别的方案校验规格"。
	//
	// 只在 strict（结算）路径上校验：列表展示要能把历史脏数据画出来给用户看见并删掉，
	// 在那里报错等于整车打不开。ValidatePurchaseSpecs 会就地剔除 `_` 开头的内部键、补上没交的收费规格、
	// 统一取值写法，因此计价拿到的已经是整理过的 specs。列表只补默认值，让看到的价和结算价一致。
	if !strict {
		specrules.FillForQuote(ctx, item.ProductId, resolved.Plan.Id, line.Specs)
	}
	if strict {
		if vc := service_instance_service.ValidatePurchaseSpecs(ctx, item.ProductId, resolved.Plan, line.Specs); vc != code.Success {
			return nil, &lineError{code: vc,
				msg: fmt.Sprintf("product %d: specs 校验不通过 (code=%d)", item.ProductId, vc)}
		}
	}

	// 单价：按 quantity=1 走计价引擎，享周期/会员/代理/活动折扣。
	// hourly 与「立即购买」同口径：小时价直接取方案 base_price，
	// 规格计价引擎是为包周期总价设计的，不能用它覆盖小时价。
	unitPrice := ""
	planCurrency := currency.Base()
	if resolved.BillingCycle == "hourly" {
		unitPrice = money.Normalize(resolved.Plan.BasePrice)
		planCurrency = currency.Normalize(resolved.Plan.Currency)
	} else {
		one := int32(1)
		cycleCode := resolved.CycleCode
		specsStruct, _ := structpb.NewStruct(line.Specs)
		// 与直购同口径：方案已由 ResolvePlan 定死，计价不再自己挑一遍。
		calcResp, calcCode := pricing_service.Get().CalculateWithPlan(ctx, c, &pricingpb.CalculatePriceReq{
			ProductId:    item.ProductId,
			Specs:        specsStruct,
			BillingType:  int32(item.BillingType),
			BillingCycle: &cycleCode,
			Quantity:     &one,
		}, resolved)
		// 计价失败必须报错。此前失败时 unitPrice 留在初始值 "0.00"，
		// 整车照常结算 —— 计价引擎一抖，这一车商品就是白送。
		if calcCode != code.PricingSuccess || calcResp == nil || calcResp.FinalPrice == "" {
			return nil, &lineError{code: calcCode,
				msg: fmt.Sprintf("product %d: 计价失败 (code=%d)", item.ProductId, calcCode)}
		}
		unitPrice = calcResp.FinalPrice
		planCurrency = currency.Normalize(calcResp.Currency)
		line.DiscountName = calcResp.MemberDiscountName
	}
	if money.Parse(unitPrice).IsNegative() {
		return nil, &lineError{code: code.PricingCalcFailed,
			msg: fmt.Sprintf("product %d: 计价结果为负 %q", item.ProductId, unitPrice)}
	}

	// 外币标价立刻折成 CNY，理由同 create_order：券和增值服务都是人民币口径，
	// 先按外币算完再折会让「减 50」的券在 USD 方案上变成减 50 美元。
	// 取不到汇率就让这条明细报错——静默按 1:1 记账等于少收一个汇率的钱。
	line.Currency = planCurrency
	line.ExchangeRate = "1"
	line.ForeignUnitPrice = money.Normalize(unitPrice)
	if !currency.IsBase(planCurrency) {
		cny, rate, err := currency.ToBase(ctx, globals.DB.Pool, unitPrice, planCurrency)
		if err != nil {
			return nil, fmt.Errorf("product %d: 币种 %s 无可用汇率: %w",
				item.ProductId, planCurrency, err)
		}
		unitPrice = cny
		line.ExchangeRate = rate
	}
	line.UnitPrice = unitPrice

	// 增值服务：走 addon_policy 这个唯一入口，与「立即购买」直接下单同一套规则。
	// 原先这里是 BillingType==1 才乘数量，而前端 market/buy 页是 !==3 才乘，
	// billing_type==2 的 addon 两边能算出不同的价（库里目前只有 1 和 3，属潜伏问题）。
	// 结算走 Strict=true：静默丢弃用户勾选的 addon 等于「用户看着含增值服务的价下单、
	// 平台按不含的价收」，与直购 create_order 同口径（addon_policy 包注释）。
	addonRes, addonCode := addon_policy.ResolveFrom(cat.addons[item.ProductId], addon_policy.ResolveReq{
		ProductID: item.ProductId,
		AddonIDs:  line.AddonIds,
		Quantity:  int32(item.Quantity),
		Strict:    strict,
	})
	if strict && addonCode != code.CartSuccess {
		return nil, &lineError{code: addonCode,
			msg: fmt.Sprintf("product %d: 增值服务不可用 (code=%d)", item.ProductId, addonCode)}
	}
	addonTotal := money.Parse(addonRes.Total)
	for _, a := range addonRes.Addons {
		line.Addons = append(line.Addons, CartLineAddon{Id: a.ID, Name: a.Name, Price: a.Price})
	}

	goods := money.Parse(unitPrice).Mul(decimal.NewFromInt(int64(item.Quantity)))
	line.AddonAmount = money.Format(addonTotal)
	line.GoodsAmount = money.Format(goods)
	line.Amount = money.Format(goods.Add(addonTotal))
	return line, nil
}

// unpricedLine 计价不可用时的占位明细：只回条目本身的信息，金额全 0。
func (s *CartService) unpricedLine(item *entity.CartItem, cat *cartCatalog) CartLine {
	l := s.unpricedLineBase(item, cat)
	m := anyToMap(item.Specs)
	l.RouteId = route_policy.Int64Of(m[route_policy.SpecKeyRoute])
	l.DomainId = route_policy.Int64Of(m[route_policy.SpecKeyDomain])
	return l
}

func (s *CartService) unpricedLineBase(item *entity.CartItem, cat *cartCatalog) CartLine {
	name := ""
	if p := cat.products[item.ProductId]; p != nil {
		name = p.Name
	}
	return CartLine{
		Id:               item.Id,
		ProductId:        item.ProductId,
		ProductName:      name,
		Quantity:         int32(item.Quantity),
		BillingType:      int32(item.BillingType),
		BillingCycle:     int32(item.BillingCycle),
		Specs:            anyToMap(item.Specs),
		AddonIds:         anyToInt64Slice(item.AddonIds),
		UnitPrice:        "0.00",
		AddonAmount:      "0.00",
		GoodsAmount:      "0.00",
		Amount:           "0.00",
		Currency:         currency.Base(),
		ExchangeRate:     "1",
		ForeignUnitPrice: "0.00",
		Unavailable:      true,
	}
}

// List 购物车列表（含实时计价与合计）。
func (s *CartService) List(ctx context.Context, c *app.RequestContext) (map[string]any, int) {
	empty := map[string]any{"list": []CartLine{}, "ext_list": []ExtLine{}, "total": "0.00",
		"product_total": "0.00", "ext_total": "0.00", "count": 0}
	tid := tenantOf(c)
	if tid <= 0 {
		return empty, code.CartUserIdentityMissing
	}
	// 非商品行（域名等，见 ext_lines.go）
	extLines, extTotal := extListLines(ctx, tid)
	res := s.cartRepo.FindList(ctx, &repo.CartItemFindListReq{Page: 1, Limit: 100, TenantId: &tid})
	if (res == nil || len(res.List) == 0) && len(extLines) == 0 {
		return empty, code.CartSuccess
	}
	if res == nil {
		res = &repo.CartItemFindListResp{}
	}
	lines := make([]CartLine, 0, len(res.List))
	total := decimal.Zero
	cat := s.loadCatalog(ctx, res.List)
	for i := range res.List {
		line, err := s.pricedLine(ctx, c, &res.List[i], cat, false)
		if err != nil {
			hlog.CtxWarnf(ctx, "cart: price line %d failed: %v", res.List[i].Id, err)
			// 计价不可用（周期停售/计价失败）的条目仍要展示出来：直接跳过的话
			// 它在列表里消失、结算却一直失败，用户连"哪一条有问题、去哪删"都看不到。
			// 金额留 0 且不计入合计 —— 展示归展示，绝不能按 0 元结算（Checkout 会拒）。
			var le *lineError
			if errors.As(err, &le) {
				ul := s.unpricedLine(&res.List[i], cat)
				if (le.code >= code.RouteInvalidRequest && le.code <= code.RouteToolNothingToDo) || le.code == code.InvalidDomainId {
					ul.UnavailableCode = le.code
				}
				lines = append(lines, ul)
			}
			continue
		}
		total = total.Add(money.Parse(line.Amount))
		lines = append(lines, *line)
	}
	// 不能结算的车行也带上线路名、可用区名
	fillLinePlacementNames(ctx, tid, lines)
	// 返回的规格去掉 _route_id / _domain_id 等内部键（线路和可用区另有字段）；库里的车行不动。
	// 与订单、实例同一个出口函数（保留 _addons；车行的增值服务本来在 addons 字段里，规格里没有它）
	for i := range lines {
		if pub := speckeys.Response(lines[i].Specs); pub != nil {
			lines[i].Specs = pub
		} else {
			lines[i].Specs = map[string]any{}
		}
	}
	// total 是整车应付（商品 + 非商品行），product_total / ext_total 分开给前端展示
	return map[string]any{"list": lines, "ext_list": extLines, "total": money.Format(total.Add(extTotal)),
		"product_total": money.Format(total), "ext_total": money.Format(extTotal),
		"count": len(lines) + len(extLines)}, code.CartSuccess
}

// AddReq 加入购物车入参。
type AddReq struct {
	ProductId    int64          `json:"product_id"`
	Specs        map[string]any `json:"specs"`
	Quantity     int32          `json:"quantity"`
	BillingType  int32          `json:"billing_type"`
	BillingCycle int32          `json:"billing_cycle"`
	AddonIds     []int64        `json:"addon_ids"`
	// RouteId 线路（商品勾了可售线路时必选；没带时按规格里的上游线路唯一推断）。修改时不传 = 不改
	RouteId *int64 `json:"route_id"`
	// DomainId 可用区（可选）。勾了线路的商品由线路推出，传了而对不上就拒；没勾线路的商品照直购口径记下。修改时不传 = 不改
	DomainId *int64 `json:"domain_id"`
}

// categoryGate 商品所在分类买家看不见（被删 / 停用 / 上级停用）时拦下新购，口径见 product_service.CategoryHidden。
func categoryGate(ctx context.Context, p *entity.Product) int {
	hidden, err := product_service.CategoryHidden(ctx, p.CategoryId)
	if err != nil {
		hlog.CtxErrorf(ctx, "cart: 查询商品分类可见性失败 product_id=%d: %v", p.Id, err)
		return code.SystemError
	}
	if hidden {
		return code.ProductNotAvailable
	}
	return code.CartSuccess
}

// Add 加入购物车。
func (s *CartService) Add(ctx context.Context, c *app.RequestContext, req *AddReq) int {
	tid := tenantOf(c)
	if tid <= 0 {
		return code.CartUserIdentityMissing
	}
	if req.ProductId <= 0 {
		return code.CartProductNotFound
	}
	p := s.productRepo.FindByID(ctx, req.ProductId)
	if p == nil {
		return code.CartProductNotFound
	}
	// 分类被删 / 停用的商品目录里看不到，也不让新加进购物车（结算时同样会拦）
	if ret := categoryGate(ctx, p); ret != code.CartSuccess {
		return ret
	}
	if req.Quantity <= 0 {
		req.Quantity = 1
	}
	if req.BillingType <= 0 {
		req.BillingType = 1
	}
	if req.BillingCycle <= 0 {
		req.BillingCycle = 1
	}
	ent := &entity.CartItem{
		TenantId:     tid,
		ProductId:    req.ProductId,
		Quantity:     int(req.Quantity),
		BillingType:  int16(req.BillingType),
		BillingCycle: int16(req.BillingCycle),
	}
	if len(req.Specs) > 0 {
		ent.Specs = req.Specs
	}
	if len(req.AddonIds) > 0 {
		ent.AddonIds = req.AddonIds
	}
	if ret := s.placeCartItem(ctx, tid, ent, deref64(req.RouteId), deref64(req.DomainId)); ret != code.CartSuccess {
		return ret
	}
	if !s.cartRepo.Create(ctx, ent) {
		return code.CartAddFailed
	}
	return code.CartSuccess
}

// Update 修改条目（数量/周期/增值服务）。
func (s *CartService) Update(ctx context.Context, c *app.RequestContext, id int64, req *AddReq) int {
	tid := tenantOf(c)
	if tid <= 0 {
		return code.CartUserIdentityMissing
	}
	ent := s.cartRepo.FindByID(ctx, id)
	if ent == nil || ent.TenantId != tid {
		return code.CartItemNotFound
	}
	if req.Quantity > 0 {
		ent.Quantity = int(req.Quantity)
	}
	if req.BillingCycle > 0 {
		ent.BillingCycle = int16(req.BillingCycle)
	}
	if req.AddonIds != nil {
		ent.AddonIds = req.AddonIds
	}
	if req.RouteId != nil || req.DomainId != nil {
		m := anyToMap(ent.Specs)
		routeID := route_policy.Int64Of(m[route_policy.SpecKeyRoute])
		domainID := route_policy.Int64Of(m[route_policy.SpecKeyDomain])
		if req.RouteId != nil {
			routeID = *req.RouteId
			if req.DomainId == nil {
				domainID = 0 // 换线路：可用区跟着线路重新推
			}
		}
		if req.DomainId != nil {
			domainID = *req.DomainId
		}
		if ret := s.placeCartItem(ctx, tid, ent, routeID, domainID); ret != code.CartSuccess {
			return ret
		}
	}
	if !s.cartRepo.Update(ctx, ent) {
		return code.CartUpdateFailed
	}
	return code.CartSuccess
}

// Remove 删除条目。
func (s *CartService) Remove(ctx context.Context, c *app.RequestContext, id int64) int {
	tid := tenantOf(c)
	if tid <= 0 {
		return code.CartUserIdentityMissing
	}
	ent := s.cartRepo.FindByID(ctx, id)
	if ent == nil || ent.TenantId != tid {
		return code.CartItemNotFound
	}
	if !s.cartRepo.Delete(ctx, id) {
		return code.CartUpdateFailed
	}
	return code.CartSuccess
}

// Clear 清空购物车。
func (s *CartService) Clear(ctx context.Context, c *app.RequestContext) int {
	tid := tenantOf(c)
	if tid <= 0 {
		return code.CartUserIdentityMissing
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM cart_items WHERE tenant_id = $1`, tid); err != nil {
		return code.CartUpdateFailed
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM cart_ext_items WHERE tenant_id = $1`, tid); err != nil {
		return code.CartUpdateFailed
	}
	return code.CartSuccess
}

// CheckoutReq 结算入参。
type CheckoutReq struct {
	// CouponCode 优惠券码（可选）。与单品「立即购买」同一张券池、同一套判定，
	// 消除"同批商品换条路买价格不同"。
	CouponCode string `json:"coupon_code"`
	// Currency 结算币种（可选）：客户在购物车选的；不传按各行标价币种
	Currency string `json:"currency"`
	// ExtSettings 非商品行的结算设置，键是业务类型（如 "domain" → 域名设置：持有人模板、DNS、自动续费），
	// 原样交给对应业务的 Prepare，见 ext_lines.go 与 docs/domain-api.md。
	ExtSettings map[string]any `json:"ext_settings"`
}

// cartRealNameGate 没带可用区（也没带线路）的商品车行：按「商品 → 全站开关」拦（与直购下单没选可用区时
// 同一条规则，见 zone_policy.RealNameBlockFor；社区版不生效）。商品设了「必须实名」回 72934，
// 商品跟随而全站「下单必须实名」打开回 72933，商品设了「不需要」的行不拦。
// 域名、邮箱这类非商品行有各自的实名流程，不在这里拦。购物车不带可用区，所以以前全站开关对购物车结算不起作用（复查 S5）。
func cartRealNameGate(ctx context.Context, tid int64, productIDs []int64) int {
	if len(productIDs) == 0 {
		return code.CartSuccess
	}
	t := repo.NewTenantRepo().FindByID(ctx, tid)
	if t == nil {
		return code.CartSuccess
	}
	site := false
	for _, pid := range productIDs {
		switch zone_policy.RealNameBlockFor(ctx, pid, 0, t.RealNameStatus) {
		case zone_policy.RealNameBlockProduct:
			hlog.CtxInfof(ctx, "cart checkout: 商品 %d 要求实名，租户 %d 未实名（status=%d），拦下", pid, tid, t.RealNameStatus)
			return code.ProductRealNameRequired
		case zone_policy.RealNameBlockSite:
			site = true
		}
	}
	if site {
		hlog.CtxInfof(ctx, "cart checkout: 本站要求实名，租户 %d 未实名（status=%d），拦下", tid, t.RealNameStatus)
		return code.SiteRealNameRequired
	}
	return code.CartSuccess
}

// Checkout 结算：把购物车全部条目合并为一张多条目订单，成功后清空购物车。
//
// 用券语义（coupon_policy.EvaluateCart 保证与单品路径同源）：
//   - 一张券作用于整单，不是每行一张；
//   - 抵扣基数 = 券**适用的那些行**的商品金额之和，不是整车总额
//     （券的适用范围按商品判定，否则限定商品 A 的券会把 B/C 一起打折 = 资损）；
//   - 券只抵商品金额，不抵增值服务(addon)——与 create_order.go 用 goodsAmount
//     而非含 addon 的 subtotal 同口径。
func (s *CartService) Checkout(ctx context.Context, c *app.RequestContext, req *CheckoutReq) (map[string]any, int) {
	if req == nil {
		req = &CheckoutReq{}
	}
	tid := tenantOf(c)
	if tid <= 0 {
		return nil, code.CartUserIdentityMissing
	}
	res := s.cartRepo.FindList(ctx, &repo.CartItemFindListReq{Page: 1, Limit: 100, TenantId: &tid})
	// 非商品行先校验（缺域名设置、没有审核通过的模板这类错误要在建单前回给用户，行留在车里）
	exts, extRet := prepareExt(ctx, tid, req.ExtSettings)
	if extRet != code.CartSuccess {
		return nil, extRet
	}
	if (res == nil || len(res.List) == 0) && len(exts) == 0 {
		return nil, code.CartEmpty
	}
	if res == nil {
		res = &repo.CartItemFindListResp{}
	}
	// 全站实名开关只管没带可用区的车行（老车行就是全部，与改造前一致）；带了可用区 / 线路的车行在下面逐行按可用区查
	if ret := cartRealNameGate(ctx, tid, unplacedProducts(res.List)); ret != code.CartSuccess {
		return nil, ret
	}

	items := make([]*entity.OrderItem, 0, len(res.List))
	couponLines := make([]coupon_policy.CartLine, 0, len(res.List))
	checkedOutIDs := make([]int64, 0, len(res.List))
	total := decimal.Zero
	lineCurrencies := make([][2]string, 0, len(res.List))
	cat := s.loadCatalog(ctx, res.List)
	for i := range res.List {
		ci := &res.List[i]
		// 商品上架状态校验（1上架 2下架 3维护），与直购 create_order 一致：
		// 下架/维护商品不允许经购物车结算。
		p := cat.products[ci.ProductId]
		if p == nil || p.Status != 1 {
			return nil, code.ProductNotAvailable
		}
		// 分类被删 / 停用（含上级停用）：和下架一样不让结算
		if ret := categoryGate(ctx, p); ret != code.CartSuccess {
			return nil, ret
		}
		// 计价前先记下车行是不是带着线路 / 可用区：计价时会把失效的 _route_id 从规格里去掉
		placed := placedBySpecs(ci)
		line, err := s.pricedLine(ctx, c, ci, cat, true)
		if err != nil {
			// 汇率缺失要如实报出来：一律回 CartProductNotFound 的话，
			// 客户和客服看到的是「商品已下架」，谁也想不到去后台补汇率。
			if errors.Is(err, currency.ErrNoRate) || errors.Is(err, currency.ErrUnknownCurrency) {
				return nil, code.ExchangeRateMissing
			}
			// 周期不可用 / 计价失败：原样把业务码回给用户，不能按 0 元继续结算。
			var le *lineError
			if errors.As(err, &le) {
				hlog.CtxWarnf(ctx, "cart checkout: line %d 计价不可用: %v", ci.Id, err)
				return nil, le.code
			}
			return nil, code.CartProductNotFound
		}
		if line.DomainId > 0 {
			if ret := cartZoneRealNameGate(ctx, tid, ci.ProductId, line.DomainId); ret != code.CartSuccess {
				return nil, ret
			}
		} else if placed {
			// 车行记着线路、结算时却没落到可用区上（加购之后商品的线路被全部取消、车行只记了 _route_id）：
			// 上面按「没带可用区」的车行做的检查没包含它，这里按没选可用区补一道（商品 → 全站），免得绕过去
			if ret := cartRealNameGate(ctx, tid, []int64{ci.ProductId}); ret != code.CartSuccess {
				return nil, ret
			}
		}
		checkedOutIDs = append(checkedOutIDs, ci.Id)
		lineCurrencies = append(lineCurrencies, [2]string{line.Currency, line.ExchangeRate})
		amount := money.Parse(line.Amount)
		total = total.Add(amount)
		couponLines = append(couponLines, coupon_policy.CartLine{
			ProductID: ci.ProductId,
			Amount:    line.GoodsAmount,
		})

		// specs 已由 pricedLine 在**计价之前**按白名单校验并剔除内部键
		// （strict=true 路径，与直购 CreateOrder 同序）；校验不过时上面那段
		// lineError 分支已经把业务码回给用户了，这里拿到的一定是干净的 specs。
		specsSnap := line.Specs
		if specsSnap == nil {
			specsSnap = map[string]any{}
		}
		if len(line.Addons) > 0 {
			// 增值服务随规格快照留痕，便于开通与对账
			specsSnap["_addons"] = line.Addons
		}
		// 可用区、线路：和直购同一套内部键，开通时写进实例（domain_id 列、service_instance_routes）
		if line.DomainId > 0 {
			specsSnap[route_policy.SpecKeyDomain] = line.DomainId
		}
		if line.RouteId > 0 {
			specsSnap[route_policy.SpecKeyRoute] = line.RouteId
		}
		items = append(items, &entity.OrderItem{
			ProductId:     ci.ProductId,
			ProductName:   line.ProductName,
			SpecsSnapshot: specsSnap,
			Quantity:      ci.Quantity,
			UnitPrice:     line.UnitPrice,
			Amount:        line.Amount,
			Type:          "new",
			// 计费方式取自计价方案，不是用户塞进购物车的整型
			BillingType:  line.planBillingType,
			BillingCycle: zeronull.Text(line.planBillingCycle),
		})
	}

	// 非商品行并进券判定与合计（金额已是本位币）
	for i := range exts {
		exts[i].firstIdx = len(couponLines)
		for _, ln := range exts[i].co.Lines {
			couponLines = append(couponLines, coupon_policy.CartLine{Kind: exts[i].kind, Amount: ln.Amount})
			lineCurrencies = append(lineCurrencies, [2]string{currency.Base(), "1"})
			total = total.Add(money.Parse(ln.Amount))
		}
	}

	totalStr := money.Format(total)

	// ---- 优惠券（可选）----
	discountAmount := "0.00"
	var couponID int64
	couponBase := "0.00"
	var appliedLines []int
	couponCode := req.CouponCode
	if couponCode != "" {
		// 填的可能是渠道码：绑定 + 发券，换成发的那张券抵扣（口径同单品下单，见 channel_service）
		var ret int
		if couponCode, ret = resolveCheckoutCode(ctx, tid, couponCode); ret != code.Success {
			return nil, ret
		}
	}
	if couponCode != "" {
		evalRes, errCode := coupon_policy.EvaluateCart(ctx, coupon_policy.EvalCartReq{
			Code:     couponCode,
			TenantID: tid,
			Lines:    couponLines,
			// 会员/代理/活动折扣已含在各行单价里，这里没有单独的口子拿到聚合值；
			// stackable 目前只记录不拦截（见 coupon_policy 里的说明），传空即可。
			OtherDiscount: "",
		})
		if errCode != code.CouponSuccess {
			return nil, errCode
		}
		discountAmount, couponID, couponBase = evalRes.Discount, evalRes.CouponID, evalRes.Base
		appliedLines = evalRes.AppliedLines
		hlog.CtxInfof(ctx, "cart checkout: tenant=%d coupon=%s base=%s(适用商品 %v) discount=%s total=%s",
			tid, couponCode, couponBase, evalRes.AppliedProductIDs, discountAmount, totalStr)
	}
	payable := money.SubFloor0(totalStr, discountAmount)

	// 一张订单只能有一个收款币种。整车明细同属一个外币时按该币种收款；
	// 混币购物车（USD 商品 + CNY 商品）没有无歧义的答案，回落本位币结算——
	// 金额本来就已经全部折成 CNY 了，回落只影响客户看到的币种，不影响记账。
	orderCurrency, exchangeRate := checkoutCurrency(lineCurrencies)
	if want := currency.Normalize(req.Currency); req.Currency != "" && want != orderCurrency {
		// 客户选了结算币种：应付额（本位币）按该币汇率折算
		if currency.IsBase(want) {
			orderCurrency, exchangeRate = want, "1"
		} else if r, err := currency.Rate(ctx, globals.DB.Pool, want); err == nil {
			orderCurrency, exchangeRate = want, r.String()
		} else {
			hlog.CtxWarnf(ctx, "Checkout: 结算币种 %s 无可用汇率: %v", want, err)
			return nil, code.ExchangeRateMissing
		}
	}
	foreignAmount := money.Normalize(payable)
	if !currency.IsBase(orderCurrency) {
		foreignAmount = currency.FromBaseAt(payable, exchangeRate,
			currency.Decimals(ctx, globals.DB.Pool, orderCurrency))
	}

	orderNo := checkoutOrderNo(tid)
	order := &entity.Order{
		TenantId:       tid,
		OrderNo:        orderNo,
		Type:           "new",
		Status:         0,
		TotalAmount:    totalStr,
		DiscountAmount: discountAmount,
		PayableAmount:  payable,
		PaidAmount:     "0.00",
		Currency:       orderCurrency,
		ExchangeRate:   exchangeRate,
		ForeignAmount:  foreignAmount,
		ExpiresAt:      types.ZeroNullJsonTime(time.Now().Add(order_service.OrderExpireDuration())),
		CouponId:       zeronull.Int8(couponID),
	}
	created := false
	if len(exts) == 0 {
		created = s.orderRepo.CreateOrderWithItems(ctx, order, items)
	} else {
		// 券抵扣按行分摊：非商品行按实付（金额 - 分摊）落自己的订单行，失败退款用它
		amounts := make([]string, len(couponLines))
		for i, ln := range couponLines {
			amounts[i] = ln.Amount
		}
		alloc := allocateDiscount(discountAmount, amounts, appliedLines)
		created = repo.CreateOrderWithItemsThen(ctx, order, items, func(ctx context.Context, tx pgx.Tx) error {
			for _, p := range exts {
				discounts := map[int64]string{}
				for j, ln := range p.co.Lines {
					if d, ok := alloc[p.firstIdx+j]; ok {
						discounts[ln.CartItemID] = d
					}
				}
				if err := p.co.Persist(ctx, tx, order, discounts); err != nil {
					return fmt.Errorf("persist %s lines: %w", p.kind, err)
				}
			}
			return nil
		})
	}
	if !created {
		hlog.CtxErrorf(ctx, "cart checkout: create order failed tenant=%d", tid)
		return nil, code.CartCheckoutFailed
	}
	notify_service.NotifyOrderCreated(ctx, order)
	// 只删除本次实际下单的条目，不能整车清空：FindList 上限 100，
	// 若车内超过 100 条，第 101 条起并未进订单，整车 DELETE 会把它们一并丢掉。
	if _, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM cart_items WHERE tenant_id = $1 AND id = ANY($2)`, tid, checkedOutIDs); err != nil {
		hlog.CtxWarnf(ctx, "cart checkout: clear cart failed tenant=%d: %v", tid, err)
	}
	extCount := 0
	for _, p := range exts {
		extCount += len(p.ids)
		if _, err := globals.DB.Pool.Exec(ctx,
			`DELETE FROM cart_ext_items WHERE tenant_id = $1 AND id = ANY($2)`, tid, p.ids); err != nil {
			hlog.CtxWarnf(ctx, "cart checkout: clear %s lines failed tenant=%d: %v", p.kind, tid, err)
		}
		if p.co.AfterCommit != nil {
			p.co.AfterCommit(ctx, order)
		}
	}
	hlog.CtxInfof(ctx, "cart checkout: tenant=%d order_no=%s items=%d total=%s discount=%s payable=%s",
		tid, orderNo, len(items), totalStr, discountAmount, payable)
	return map[string]any{
		"order_no":        orderNo,
		"amount":          payable, // 兼容旧字段名：这里一直是"要付多少钱"
		"total_amount":    totalStr,
		"discount_amount": discountAmount,
		"payable_amount":  payable,
		"coupon_base":     couponBase,
		"item_count":      len(items),
		"ext_count":       extCount,
		"order_id":        order.Id,
	}, code.CartSuccess
}

// ---- 小工具 ----

// billingTypeName / billingCycleName 已删除：整型 → 字符串的映射统一在
// pricing_service.ResolvePlan（billing_cycle.go）。这里那份的问题是
// **兜底回落**：1..4 以外的周期一律写成 "monthly"，而计价侧对 5/6 认的是
// 0.80/0.75 的两年/三年折扣，一条 billing_cycle=5 的明细就能按八折买到一个月。

func anyToMap(v any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	if m, ok := v.(map[string]any); ok {
		return m
	}
	raw, err := sonic.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	_ = sonic.Unmarshal(raw, &out)
	return out
}

func anyToInt64Slice(v any) []int64 {
	if v == nil {
		return nil
	}
	raw, err := sonic.Marshal(v)
	if err != nil {
		return nil
	}
	var out []int64
	if sonic.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

var _ = middleware.GetUserIDFromClaims // 身份由 tenant_resolver 注入

// checkoutCurrency 从各明细的 (币种, 汇率) 里定出整单的收款币种。
// 全部一致且非本位币时用该币种，否则回落 CNY（汇率 1）。
func checkoutCurrency(lines [][2]string) (string, string) {
	code, rate := "", "1"
	for _, l := range lines {
		c := currency.Normalize(l[0])
		if code == "" {
			code, rate = c, l[1]
			continue
		}
		if c != code {
			return currency.Base(), "1"
		}
	}
	if code == "" || currency.IsBase(code) {
		return currency.Base(), "1"
	}
	return code, rate
}

// checkoutOrderNo 生成购物车结算订单号：C + 毫秒时间戳 + 租户后 3 位 + 4 位随机。
//
// 原来是 `C%d%03d`（毫秒 + 租户后 3 位），**一位随机都没有**：
//   - 同一租户在同一毫秒内提交两次结算（双击、前端重试）就撞 uk_orders_order_no，
//     第二笔直接建单失败，而此时购物车条目已经被前一笔删掉了；
//   - 单号完全由时间和租户 id 决定，外部拿到一张单号就能推算出别人的单号。
//
// 随机位取 crypto/rand（与 order_service.generateOrderNo 同口径）：math/rand
// 在多副本部署下默认种子相同，几个实例会生成同一串"随机"数，等于没随机。
func checkoutOrderNo(tenantID int64) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 拿不到随机数就退化到纳秒，仍比固定值强
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixNano()))
	}
	return fmt.Sprintf("C%d%03d%04d", time.Now().UnixNano()/1e6, tenantID%1000,
		binary.BigEndian.Uint64(b[:])%10000)
}
