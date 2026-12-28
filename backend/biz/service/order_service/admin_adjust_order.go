package order_service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

// nowFunc 便于测试打桩的时钟。
var nowFunc = time.Now

// warningCouponRemoved 换周期后券不再适用时回给前端的提示。
const warningCouponRemoved = "优惠券已失效，已从订单移除"

// AdminAdjustOrder 管理端编辑待支付订单：改应付金额 / 换计费周期。
//
// 恒等式：payable_amount = total_amount - discount_amount + adjustment_amount。
//   - 传了 billing_cycle 且与当前不同：按新周期用计价引擎重算每条明细
//     （同商品、同 specs、同数量，addon 部分不随周期变），重写 order_items
//     与 total_amount；券仍适用就按新金额重算折扣，不适用则移除并在响应里带 warning；
//     已有的 adjustment_amount 原样保留。续费单、升降配单不能换周期（只能改金额）。
//   - 传了 payable_amount：adjustment_amount = payable - (total - discount)。
//   - 两者都传：先换周期，再按 payable 算调整额。
//
// 守卫：status=0、paid_amount=0（组合支付已经抵扣过余额的单不能改——改了金额
// 抵扣与差额就对不上，让运营先取消退回余额再重下）、未过期。整段一个事务，
// UPDATE 带同样的守卫，命中行数不为 1 就整体回滚。
func (s *OrderService) AdminAdjustOrder(ctx context.Context, c *app.RequestContext, req *order.AdminAdjustOrderReq) (*order.AdminAdjustOrderResp, int) {
	resp := &order.AdminAdjustOrderResp{}

	current := s.orderRepo.FindByID(ctx, req.GetId())
	if current == nil {
		return resp, code.OrderNotFound
	}
	if current.Status == 1 {
		return resp, code.OrderAlreadyPaid
	}
	if current.Status != 0 {
		return resp, code.OrderInvalidStatus
	}
	if orderExpired(current) {
		return resp, code.OrderExpired
	}
	if money.IsPositive(current.PaidAmount) {
		return resp, code.OrderAdjustHeldBalance
	}
	reason := strings.TrimSpace(req.GetReason())
	if reason == "" {
		return resp, code.InvalidRequest
	}
	remark := strings.TrimSpace(req.GetRemark())

	// ---- 入参 ----
	var newPayable *decimal.Decimal
	if v := strings.TrimSpace(req.GetPayableAmount()); v != "" {
		d, err := money.ParseStrict(v)
		if err != nil {
			return resp, code.InvalidAmount
		}
		if d.IsNegative() {
			return resp, code.OrderPayableNegative
		}
		newPayable = &d
	}
	var (
		newCycle  string
		cycleCode int32
	)
	if v := strings.TrimSpace(req.GetBillingCycle()); v != "" {
		cycleCode = parseCycleArg(v)
		if cycleCode == 0 {
			return resp, code.InvalidBillingCycle
		}
		newCycle, _ = pricing_service.CycleName(cycleCode)
	}
	if newPayable == nil && newCycle == "" {
		return resp, code.OrderAdjustNothing
	}

	items := s.orderRepo.FindItemsByOrderId(ctx, current.Id)
	if len(items) == 0 {
		return resp, code.EmptyOrderItems
	}
	oldCycle := string(items[0].BillingCycle)
	cycleChanged := newCycle != "" && newCycle != pricing_service.NormalizeCycle(oldCycle)
	// 续费、升降配的价按机器现在的配置和剩余时间算，明细里存的不是一份新购的规格，套新购的方案重算出来的是另一回事；
	// 周期也跟着机器走，不能在一张单上单独改。要换周期请取消后重新开单
	if cycleChanged && isChangeOrder(current.Type, items) {
		return resp, code.OrderAdjustCycleNotAllowed
	}

	// ---- 换周期：逐条明细重新计价 ----
	type itemChange struct {
		id          int64
		cycle       string
		unitPrice   string
		amount      string
		pricingSnap map[string]any
	}
	var (
		changes       []itemChange
		total         = money.Parse(current.TotalAmount)
		discount      = money.Normalize(current.DiscountAmount)
		couponID      = int64(current.CouponId)
		couponRemoved bool
	)
	if cycleChanged {
		total = decimal.Zero
		var lines []coupon_policy.CartLine
		pricingCtx := app.NewContext(0)
		pricingCtx.Set("tenant_id", current.TenantId)
		for i := range items {
			it := &items[i]
			product := s.productRepo.FindByID(ctx, it.ProductId)
			if product == nil {
				return resp, code.InvalidProductId
			}
			billingType := orderBillingTypeCode(it.BillingType)
			resolved, rc := pricing_service.Get().ResolvePlan(ctx, product.Id, cycleCode, billingType)
			if rc != code.PricingSuccess {
				hlog.CtxWarnf(ctx, "AdminAdjustOrder: order=%d product=%d 不提供周期 %s: code=%d", current.Id, product.Id, newCycle, rc)
				return resp, rc
			}
			quote, qc := quoteLine(ctx, pricingCtx, product, resolved, purchaseSpecsOf(it.SpecsSnapshot), billingType)
			if qc != code.OrderSuccess {
				return resp, qc
			}
			qty := int64(it.Quantity)
			if qty <= 0 {
				qty = 1
			}
			goods := money.MulInt(quote.UnitPrice, qty)
			// 增值服务不随周期变价：明细金额里超出"原单价×数量"的部分就是 addon，原样带过去
			addonPart := money.SubFloor0(it.Amount, money.MulInt(it.UnitPrice, qty))
			amount := money.Add(goods, addonPart)
			changes = append(changes, itemChange{
				id: it.Id, cycle: resolved.BillingCycle, unitPrice: quote.UnitPrice, amount: amount,
				pricingSnap: pricingPlanSnapshot(resolved.Plan),
			})
			total = total.Add(money.Parse(amount))
			lines = append(lines, coupon_policy.CartLine{ProductID: product.Id, Amount: goods})
		}
		// 券：金额变了要重新判一遍适用性与抵扣额（券只抵商品金额，不抵 addon，与建单同口径）
		if couponID > 0 {
			applied := false
			if cp := s.couponRepo.FindByID(ctx, couponID); cp != nil {
				res, ec := coupon_policy.EvaluateCart(ctx, coupon_policy.EvalCartReq{
					Code: cp.Code, TenantID: current.TenantId, Lines: lines, OrderID: current.Id,
				})
				if ec == code.CouponSuccess && res.CouponID == couponID {
					discount = money.Normalize(res.Discount)
					applied = true
				}
			}
			if !applied {
				couponID, discount, couponRemoved = 0, "0.00", true
				resp.Warning = warningCouponRemoved
			}
		}
	}

	// ---- 调整额与应付 ----
	base := total.Sub(money.Parse(discount)) // total - discount
	adjustment := money.Parse(current.AdjustmentAmount)
	if newPayable != nil {
		adjustment = newPayable.Sub(base)
	}
	payable := base.Add(adjustment)
	if payable.IsNegative() {
		return resp, code.OrderPayableNegative
	}
	payableStr := money.Format(payable)
	// 原币应付按订单锁定的汇率重折（本位币结算时就是 payable 本身）
	foreignAmount, _ := settledGatewayAmount(ctx, globals.DB.Pool, payableStr, current.Currency, current.ExchangeRate)

	// ---- 留痕 ----
	adminID, label := adminActor(c)
	now := nowFunc()
	cycleTo := oldCycle
	if cycleChanged {
		cycleTo = newCycle
	}
	note := fmt.Sprintf("[%s] 管理员 %s 调整：原应付 %s→%s", now.Format("2006-01-02 15:04:05"), label,
		money.Normalize(current.PayableAmount), payableStr)
	if cycleChanged {
		note += fmt.Sprintf("，周期 %s→%s", oldCycle, newCycle)
	}
	note += "，原因：" + reason
	if remark != "" {
		note += "（" + remark + "）"
	}
	if couponRemoved {
		note += "；" + warningCouponRemoved
	}
	trail, err := sonic.Marshal([]map[string]any{{
		"at":                now.Format(time.RFC3339),
		"admin_id":          adminID,
		"reason":            reason,
		"remark":            remark,
		"payable_from":      money.Normalize(current.PayableAmount),
		"payable_to":        payableStr,
		"cycle_from":        oldCycle,
		"cycle_to":          cycleTo,
		"adjustment_amount": money.Format(adjustment),
		"coupon_removed":    couponRemoved,
	}})
	if err != nil {
		return resp, code.OrderUpdateFailed
	}

	// 应付变了要关掉本单还开着的待支付单（见下）：关之前先问网关（2.6.3.1 复核 P1-4）。客户其实付了的当场入账、不改价；
	// 暂时查不清的不让改（60712）。
	if payableStr != money.Normalize(current.PayableAmount) {
		if rc, stop := s.guardBeforeClose(ctx, c, current.Id, "改价"); stop {
			return resp, rc
		}
	}

	// ---- 事务 ----
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return resp, code.OrderUpdateFailed
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	// 加锁顺序与取消/回调一致：先 payments 再 orders
	if err := lockOrderPayments(ctx, tx, current.Id); err != nil {
		hlog.CtxErrorf(ctx, "AdminAdjustOrder: lock payments failed order=%d: %v", current.Id, err)
		return resp, code.OrderUpdateFailed
	}
	tag, err := tx.Exec(ctx, `
		UPDATE orders SET
			total_amount = $2::numeric, discount_amount = $3::numeric, adjustment_amount = $4::numeric,
			payable_amount = $5::numeric, foreign_amount = $6::numeric,
			coupon_id = NULLIF($7::bigint, 0),
			admin_notes = CONCAT_WS(E'\n', NULLIF(admin_notes, ''), $8::text),
			extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{adjustments}',
			                  COALESCE(extra->'adjustments', '[]'::jsonb) || $9::jsonb, true),
			updated_at = NOW()
		WHERE id = $1 AND status = 0 AND COALESCE(paid_amount, 0) = 0
		  AND (expires_at IS NULL OR expires_at > NOW())`,
		current.Id, money.Format(total), discount, money.Format(adjustment), payableStr, foreignAmount,
		couponID, note, string(trail))
	if err != nil {
		hlog.CtxErrorf(ctx, "AdminAdjustOrder: update order failed id=%d: %v", current.Id, err)
		return resp, code.OrderUpdateFailed
	}
	if tag.RowsAffected() != 1 {
		// 并发下被支付/取消/抵扣了：守卫没命中，什么都不改
		return resp, code.OrderInvalidStatus
	}
	for _, ch := range changes {
		if _, err := tx.Exec(ctx, `
			UPDATE order_items SET billing_cycle = $2, unit_price = $3::numeric, amount = $4::numeric,
				pricing_snapshot = $5, billing_period_start = NULL, billing_period_end = NULL
			WHERE id = $1 AND order_id = $6`,
			ch.id, ch.cycle, ch.unitPrice, ch.amount, ch.pricingSnap, current.Id); err != nil {
			hlog.CtxErrorf(ctx, "AdminAdjustOrder: update item failed id=%d: %v", ch.id, err)
			return resp, code.OrderUpdateFailed
		}
	}
	// 应付变了：本单还挂着的待支付网关单金额已经不对，一律关掉，
	// 否则用户在旧链接上按旧金额付款，回调会按旧额入账。
	if payableStr != money.Normalize(current.PayableAmount) {
		if _, err := tx.Exec(ctx, `
			UPDATE payments SET status = $2, remark = COALESCE(NULLIF(remark, ''), '') || '[订单金额已调整，自动关闭]', updated_at = NOW()
			WHERE related_type = 'order' AND related_id = $1 AND status = $3`,
			current.Id, paymentStatusClosed, paymentStatusPending); err != nil {
			hlog.CtxErrorf(ctx, "AdminAdjustOrder: close pending payments failed order=%d: %v", current.Id, err)
			return resp, code.OrderUpdateFailed
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return resp, code.OrderUpdateFailed
	}
	live.Notify(live.ModuleOrders, current.TenantId, current.Id)
	hlog.CtxInfof(ctx, "AdminAdjustOrder: admin=%d order_no=%s payable %s→%s cycle %s→%s adjustment=%s",
		adminID, current.OrderNo, current.PayableAmount, payableStr, oldCycle, cycleTo, money.Format(adjustment))

	resp.Order = s.adminOrderInfo(ctx, current.Id)
	return resp, code.OrderSuccess
}

// isChangeOrder 是不是续费、升降配单（只要有一条明细是就算）。
func isChangeOrder(orderType string, items []entity.OrderItem) bool {
	change := func(typ string) bool { return typ == "renew" || typ == "upgrade" || typ == "downgrade" }
	if change(orderType) {
		return true
	}
	for i := range items {
		if change(items[i].Type) {
			return true
		}
	}
	return false
}

// parseCycleArg 解析管理端传的周期：接受规范名/别名（monthly、annually、yearly、月…）
// 或 1-5 的整型串。认不出返回 0。
func parseCycleArg(v string) int32 {
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		if _, ok := pricing_service.CycleName(int32(n)); ok {
			return int32(n)
		}
		return 0
	}
	return pricing_service.CycleCodeLoose(v)
}

// purchaseSpecsOf 从明细的 specs_snapshot 还原用户当初提交的规格：
// 剔除服务端自己写进去的 `_` 开头内部键（_addons/_domain_id），交给计价引擎。
func purchaseSpecsOf(snap any) *structpb.Struct {
	m, _ := snap.(map[string]any)
	clean := make(map[string]any, len(m))
	for k, v := range m {
		if strings.HasPrefix(k, "_") {
			continue
		}
		clean[k] = v
	}
	st, err := structpb.NewStruct(clean)
	if err != nil {
		return nil
	}
	return st
}
