// Package coupon_policy 是下单/变配时优惠券可用性的**唯一**判定入口。
//
// 为什么单独一个包：order_service（新购）和 service_instance_service（续费/升配）
// 各自有一份"同语义的镜像实现"，而镜像从来不会同步 —— 上一轮审计里新购路径补了
// 折扣封顶，变配路径就漏了三个月。更要命的是归属校验：两边都没有，任何人拿到别人的
// 券码就能抵扣自己的订单。service_instance_service 被 order_service 反向引用
// （provisioning），两边不能互相 import，所以判定逻辑只能提到一个双方都能依赖的包里。
//
// 本包只依赖 repo/entity/money/code，不依赖任何 service，不会成环。
package coupon_policy

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// EvalReq 一次用券判定的全部输入。
type EvalReq struct {
	Code      string // 券码
	TenantID  int64  // 当前下单租户（归属校验用，必填）
	ProductID int64  // 下单商品（适用范围校验用，0 表示无法判定商品时跳过范围校验）
	Subtotal  string // 折前金额

	// OtherDiscount 本单在用券之前已经吃到的其它优惠（会员/代理/活动折扣）金额。
	// 只用于 stackable 判定，见下方 evaluate 里的说明。
	OtherDiscount string
}

// EvalResult 判定通过时的结果。
type EvalResult struct {
	Discount string // 券抵扣金额，已封顶且不超过 Subtotal
	CouponID int64  // 券实例 ID，写入 orders.coupon_id
}

// CartLine 一张多商品订单里的一行。购物车结算用。
//
// Amount 只放**商品金额**，不含增值服务(addon) —— 与单品下单
// （order_service.CreateOrder 用 goodsAmount 而非含 addon 的 subtotal）同口径。
type CartLine struct {
	ProductID int64
	Amount    string
	// Kind 非商品行的业务类型（"domain" 等，见 cart_service/ext_lines.go）；空 = 商品行。
	// 非商品行**默认不享受优惠券**，只有券模板的适用范围勾了这个业务（extra.ext_scopes）才算适用。
	Kind string
}

// EvalCartReq 购物车（多商品单）一次用券判定的输入。
type EvalCartReq struct {
	Code          string
	TenantID      int64
	Lines         []CartLine
	OtherDiscount string
	// OrderID 给已经用着这张券的订单重算时填它自己的 id：判「券是不是挂在别的订单上」时不算它。新下单为 0。
	OrderID int64
}

// EvalCartResult 购物车判定通过时的结果。
type EvalCartResult struct {
	Discount string // 券抵扣金额
	CouponID int64
	// Base 实际参与抵扣的基数 = 券适用的那些行的金额之和。
	// 前端/日志用它解释"为什么整车 900 却只减了适用商品那 300 的额度"。
	Base string
	// AppliedProductIDs 命中适用范围的商品 ID，供日志与对账追溯。
	AppliedProductIDs []int64
	// AppliedLines 命中适用范围的行在 Lines 里的下标（按行分摊抵扣额用，如域名失败按实付退款）。
	AppliedLines []int
}

var zeroResult = EvalResult{Discount: "0.00", CouponID: 0}
var zeroCartResult = EvalCartResult{Discount: "0.00", Base: "0.00"}

// Evaluate 校验券是否可用于本单并算出抵扣金额（单商品路径）。
// 返回的 int 是业务错误码，等于 code.CouponSuccess 才表示通过。
//
// 单商品就是"只有一行的购物车"，因此直接委托给 evaluate —— 不另写一份，
// 本包存在的全部理由就是消灭镜像实现。
func Evaluate(ctx context.Context, req EvalReq) (EvalResult, int) {
	res, errCode := evaluate(ctx, evalInput{
		Code:          req.Code,
		TenantID:      req.TenantID,
		Lines:         []CartLine{{ProductID: req.ProductID, Amount: req.Subtotal}},
		OtherDiscount: req.OtherDiscount,
	})
	if errCode != code.CouponSuccess {
		return zeroResult, errCode
	}
	return EvalResult{Discount: res.Discount, CouponID: res.CouponID}, code.CouponSuccess
}

// EvaluateCart 校验券是否可用于一张多商品订单并算出抵扣金额。
//
// 与单品路径**唯一**的差别是抵扣基数：券的适用范围是按商品判定的
// （checkScope 吃 product_id），而购物车是多商品，所以
//
//	抵扣基数 = 券适用的那些行的金额之和，而不是整车总额。
//
// 否则一张限定商品 A 的券会把整车（含商品 B/C）一起打折，这是资损。
// 归属 / 模板状态 / 每用户限领 / 占用 / 门槛 / 封顶这些一次性校验全部复用，
// 一张券作用于整单（不是每行一张）。
func EvaluateCart(ctx context.Context, req EvalCartReq) (EvalCartResult, int) {
	return evaluate(ctx, evalInput{
		Code:          req.Code,
		TenantID:      req.TenantID,
		Lines:         req.Lines,
		OtherDiscount: req.OtherDiscount,
		OrderID:       req.OrderID,
	})
}

// evalInput 单品与购物车两条路径归一后的内部输入。
type evalInput struct {
	Code          string
	TenantID      int64
	Lines         []CartLine
	OtherDiscount string
	OrderID       int64
}

// evaluate 用券判定的唯一实现。
//
// 校验顺序按"越具体的错误越先报"排：券本身 → 归属 → 模板 → 适用范围 →
// 限领 → 占用 → 门槛 → 叠加。顺序影响的是用户看到哪条错误，不影响安全性。
func evaluate(ctx context.Context, req evalInput) (EvalCartResult, int) {
	if req.Code == "" {
		return zeroCartResult, code.CouponSuccess
	}

	cp := repo.NewCouponRepo().FindByCode(ctx, req.Code)
	if cp == nil {
		return zeroCartResult, code.CouponInvalid
	}
	switch cp.Status {
	case 1: // 可用
	case 2:
		return zeroCartResult, code.CouponUsed
	case 3:
		return zeroCartResult, code.CouponExpired
	case 4:
		return zeroCartResult, code.CouponRevoked
	default:
		return zeroCartResult, code.CouponInvalidStatus
	}
	now := time.Now()
	if vf := time.Time(cp.ValidFrom); !vf.IsZero() && now.Before(vf) {
		return zeroCartResult, code.CouponNotAvailable
	}
	if vt := time.Time(cp.ValidTo); !vt.IsZero() && now.After(vt) {
		return zeroCartResult, code.CouponExpired
	}

	// 归属：券已发给某个租户后只能本人用。tenant_id 为空表示"公共券码"，
	// 与 coupon_service.RedeemCoupon 的兑换语义保持一致（未归属者先到先得）。
	if owner := int64(cp.TenantId); owner != 0 && owner != req.TenantID {
		hlog.CtxWarnf(ctx, "coupon_policy: 券 %s 属于租户 %d，租户 %d 试图使用", req.Code, owner, req.TenantID)
		return zeroCartResult, code.CouponNotApplicableForUser
	}

	tpl := repo.NewCouponTemplateRepo().FindByID(ctx, cp.TemplateId)
	if tpl == nil {
		return zeroCartResult, code.CouponInvalid
	}
	// 模板停用是运营的止血开关：已经发出去的券必须立刻失效，
	// 否则"点了停用"只是让新券发不出来，存量券继续抵扣。
	if tpl.Status != 1 {
		return zeroCartResult, code.CouponNotAvailable
	}

	// 适用范围：逐行判定，命中的行累加成抵扣基数。
	// 一行都没命中 = 这张券对本单不适用（单品路径下即原来的 checkScope 结果）。
	base := decimal.Zero
	var applied []int64
	var appliedLines []int
	scopeErr := code.CouponInvalidForOrder
	extScopes, extOnly := ExtScopes(tpl)
	for i, ln := range req.Lines {
		if ln.Kind != "" {
			// 非商品行：只认模板显式勾选的业务
			if !extScopes[ln.Kind] {
				continue
			}
		} else {
			if extOnly {
				continue // 券限定只用于所选业务，商品行不参与
			}
			if errCode := checkScope(ctx, tpl, ln.ProductID); errCode != code.CouponSuccess {
				scopeErr = errCode
				continue
			}
			applied = append(applied, ln.ProductID)
		}
		base = base.Add(money.Parse(ln.Amount))
		appliedLines = append(appliedLines, i)
	}
	if len(appliedLines) == 0 {
		return zeroCartResult, scopeErr
	}

	if errCode := checkPerUserLimit(ctx, tpl, cp, req.TenantID); errCode != code.CouponSuccess {
		return zeroCartResult, errCode
	}
	// 券在下单时只做引用、支付成功才核销，中间这段窗口原本没人守着：
	// 同一张券可以挂到任意多张待支付订单上，逐张支付后每张都拿到了抵扣，
	// 而 RedeemCoupon 只有第一次会成功（其余的返回值被丢弃）。实测两单各减 5 元。
	//
	// 这里只挡住串行重放。真正并发提交的两笔仍可能同时通过本检查 —— 要彻底封死
	// 得给 orders(coupon_id) 加 status IN (0,1) 的部分唯一索引，那是迁移层的事，
	// 而外部利用面（拿到券码反复下单）走的是串行路径，先把它堵上。
	if occupied(ctx, cp.Id, req.OrderID) {
		return zeroCartResult, code.CouponUsed
	}

	sub := base
	if !sub.IsPositive() {
		return zeroCartResult, code.CouponInvalid
	}
	// 门槛也按抵扣基数判定，与抵扣基数同口径：一张限定商品 A 的满减券，
	// 拿商品 B 的钱去凑门槛同样是资损（"满 500 减 50"被 A 只买了 100 的单薅走）。
	if minOrder := money.Parse(string(tpl.MinOrderAmount)); minOrder.IsPositive() && sub.LessThan(minOrder) {
		return zeroCartResult, code.CouponMinOrderNotMet
	}

	// stackable（是否可叠加）故意**不**在这里设卡，理由是实测出来的：
	//
	//   1. 管理端建/改模板的 HTTP 接口根本没有 stackable 字段
	//      （coupon.pb.go 里 grep Stackable 零命中），运营无从配置；
	//   2. 于是库里每一个模板的 stackable 都停留在 DB 默认 false；
	//   3. 本系统里唯一称得上"其它优惠"的是会员/代理/活动折扣
	//      （pricing_service.applyIdentityDiscount）。
	//
	// 把 false 当"不可叠加"执行，等于让所有 level>0 的租户一张券都用不了 ——
	// 这是运营从没配过的规则，属于误伤而不是风控。真要启用，先给管理端接口
	// 补上 stackable 字段、让运营显式选，再回到这里放开。
	// 调用方传进来的 OtherDiscount 就是为那一天准备的，现在只做记录。
	if !tpl.Stackable && money.Parse(req.OtherDiscount).IsPositive() {
		hlog.CtxInfof(ctx, "coupon_policy: 券 %s 标记不可叠加，本单已有其它优惠 %s（当前仅记录不拦截）",
			req.Code, req.OtherDiscount)
	}

	discount, errCode := computeDiscount(tpl, sub)
	if errCode != code.CouponSuccess {
		return zeroCartResult, errCode
	}
	return EvalCartResult{
		Discount:          money.Format(discount),
		CouponID:          cp.Id,
		Base:              money.Format(sub),
		AppliedProductIDs: applied,
		AppliedLines:      appliedLines,
	}, code.CouponSuccess
}

// computeDiscount 按模板类型算抵扣额并封顶。
//   - discount_amount / credit: 直接面值
//   - discount_rate:            subtotal × value%（value 是百分比）
//   - free_trial:               全免
func computeDiscount(tpl *entity.CouponTemplate, sub decimal.Decimal) (decimal.Decimal, int) {
	value := money.Parse(string(tpl.Value))
	var discount decimal.Decimal
	switch tpl.Type {
	case "discount_amount", "credit":
		discount = value
	case "discount_rate":
		discount = sub.Mul(value).Div(decimal.NewFromInt(100))
	case "free_trial":
		discount = sub
	default:
		return decimal.Zero, code.CouponInvalid
	}
	// 抵扣封顶。对 discount_rate 这类百分比券这是风控项：没有上限时，
	// 一张九折券用在十万元订单上就是一万块的损失，远超运营发券时的预期。
	// 上限存在模板的 extra JSONB（表里没有 max_discount_amount 列，见 entity.CouponTemplate.ExtraFields）。
	if maxOff := money.Parse(tpl.ExtraFields().MaxDiscountAmount); maxOff.IsPositive() && discount.GreaterThan(maxOff) {
		discount = maxOff
	}
	if discount.GreaterThan(sub) {
		discount = sub
	}
	return discount, code.CouponSuccess
}

// checkScope 校验模板的适用商品/适用分类。
//
// 两列都为空 = 全场通用。任一列非空就必须命中，否则运营配的适用范围形同虚设
// （实测：applicable_products 改成 [999999] 后仍能用在别的商品上）。
//
// 适用分类按「含子分类」判：选了一级分类，挂在它子分类下的商品同样适用。
func checkScope(ctx context.Context, tpl *entity.CouponTemplate, productID int64) int {
	products := jsonIDs(tpl.ApplicableProducts)
	categories := jsonIDs(tpl.ApplicableCategories)
	if len(products) == 0 && len(categories) == 0 {
		return code.CouponSuccess
	}
	if productID <= 0 {
		// 配了范围却判不出商品，只能按不适用处理：放行等于范围没配
		return code.CouponInvalidForOrder
	}
	if len(products) > 0 && containsID(products, productID) {
		return code.CouponSuccess
	}
	if len(categories) > 0 {
		pr := repo.NewProductRepo()
		if p := pr.FindByID(ctx, productID); p != nil && categoryInScope(categories, p.CategoryId, pr.CategoryLineage(ctx, p.CategoryId)) {
			return code.CouponSuccess
		}
	}
	return code.CouponInvalidForOrder
}

// categoryInScope 商品所在分类或它的任一上级在适用分类里。lineage 是 [自身, 上级…]，
// 查不出来（nil）时退回只比商品直属分类，至少不比改动前更宽。
func categoryInScope(scope []int64, categoryID int64, lineage []int64) bool {
	if containsID(scope, categoryID) {
		return true
	}
	for _, id := range lineage {
		if containsID(scope, id) {
			return true
		}
	}
	return false
}

// checkPerUserLimit 校验模板的"每人限用"上限。
//
// 统计口径是该租户名下**同模板**已经用掉的券：已核销(status=2)的，
// 加上正挂在有效订单上的（下单即占坑，避免同时开 N 单绕过上限）。
// max_uses_per_user <= 0 视为不限。
func checkPerUserLimit(ctx context.Context, tpl *entity.CouponTemplate, cp *entity.Coupon, tenantID int64) int {
	if tpl.MaxUsesPerUser <= 0 || tenantID <= 0 || dbUnavailable() {
		return code.CouponSuccess
	}
	var used int
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM coupons c
		WHERE c.template_id = $1 AND c.tenant_id = $2 AND c.id <> $3
		  AND (c.status = 2 OR EXISTS (
		        SELECT 1 FROM orders o
		        WHERE o.coupon_id = c.id AND o.status IN (0, 1)
		          AND (o.status = 1 OR o.expires_at IS NULL OR o.expires_at > NOW() OR `+repo.VoucherHeldOrderSQL("o")+`)))`,
		tpl.Id, tenantID, cp.Id).Scan(&used)
	if err != nil {
		// 查不出来不放行：限领是资损闸门，宁可拒单也不能默认无限量
		hlog.CtxErrorf(ctx, "coupon_policy: 统计每人限用失败 template_id=%d tenant_id=%d: %v", tpl.Id, tenantID, err)
		return code.CouponLimitExceeded
	}
	if used >= tpl.MaxUsesPerUser {
		return code.CouponLimitExceeded
	}
	return code.CouponSuccess
}

// occupied 判断券是否已经挂在另一张仍然有效的订单上（待支付未过期 / 已支付 / 过了付款时限但传过凭证、还在等财务确认）。
// exceptOrder 是正在重算的那张订单，不算。
func occupied(ctx context.Context, couponID, exceptOrder int64) bool {
	if dbUnavailable() {
		return false
	}
	var exists bool
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM orders o
			WHERE o.coupon_id = $1 AND o.id <> $2 AND o.status IN (0, 1)
			  AND (o.status = 1 OR o.expires_at IS NULL OR o.expires_at > NOW() OR `+repo.VoucherHeldOrderSQL("o")+`))`, couponID, exceptOrder).Scan(&exists)
	if err != nil {
		hlog.CtxErrorf(ctx, "coupon_policy: 查券占用失败 coupon_id=%d: %v", couponID, err)
		return false // 查不出来时不拦：这条是防重复占用，误拦正常下单代价更大
	}
	return exists
}

func dbUnavailable() bool { return globals.DB == nil || globals.DB.Pool == nil }

func containsID(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// jsonIDs 从 jsonb 列里抽出一组 ID。
//
// 这两列没有约束住的写法：管理端 proto 声明成 structpb.Struct（对象），
// 库里也存在 [1,2,3] 这样的裸数组，历史数据还可能是 JSON 字符串。
// 与其赌某一种形态，不如把三种都认下来 —— 解不出任何 ID 一律按"没配范围"处理，
// 由 checkScope 决定是否放行。
func jsonIDs(v any) []int64 {
	if v == nil {
		return nil
	}
	var raw []byte
	switch t := v.(type) {
	case string:
		raw = []byte(t)
	case []byte:
		raw = t
	default:
		buf, err := sonic.Marshal(v)
		if err != nil {
			return nil
		}
		raw = buf
	}
	if len(raw) == 0 {
		return nil
	}
	var decoded any
	if err := sonic.Unmarshal(raw, &decoded); err != nil {
		return nil
	}
	return collectIDs(decoded)
}

// collectIDs 递归收集容器里所有能解释为正整数 ID 的值；对象的键也算
// （{"653": true} 这种"集合"写法在 jsonb 里很常见）。
func collectIDs(v any) []int64 {
	var out []int64
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			out = append(out, collectIDs(item)...)
		}
	case map[string]any:
		for key, item := range t {
			if id, ok := toID(key); ok {
				out = append(out, id)
			}
			out = append(out, collectIDs(item)...)
		}
	default:
		if id, ok := toID(v); ok {
			out = append(out, id)
		}
	}
	return out
}

func toID(v any) (int64, bool) {
	switch t := v.(type) {
	case float64:
		if t > 0 && t == float64(int64(t)) {
			return int64(t), true
		}
	case int64:
		if t > 0 {
			return t, true
		}
	case string:
		if id, err := strconv.ParseInt(t, 10, 64); err == nil && id > 0 {
			return id, true
		}
	}
	return 0, false
}
