package domain_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/coupon_policy"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
)

// 续费 / 赎回：对已有域名直接建一张订单（不经过购物车），付款走现有的订单支付接口；
// 付款后由同一个履约器提交上游。自动续费是系统替客户建单并用余额付款。

// CreatedOrder 建单结果。
type CreatedOrder struct {
	OrderID        int64  `json:"order_id"`
	OrderNo        string `json:"order_no"`
	TotalAmount    string `json:"total_amount"`
	DiscountAmount string `json:"discount_amount"`
	PayableAmount  string `json:"payable_amount"`
	ItemCount      int    `json:"item_count"`
}

type orderLine struct {
	d      *entity.Domain
	action string
	years  int
	amount string
}

// renewBusy 该域名有没有进行中的续费/赎回（未过期的待支付单，或已付款还没出结果）。
func renewBusy(ctx context.Context, domainID int64) bool {
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.domain_id = $1 AND i.action IN ('renew','redeem')
		  AND ((i.status = 'unpaid' AND o.status = 0 AND (o.expires_at IS NULL OR o.expires_at > NOW()))
		       OR i.status IN ('queued','processing','suspended'))`, domainID).Scan(&n)
	return n > 0
}

// createDomainOrder 建一张只有域名行的订单。
func createDomainOrder(ctx context.Context, tenantID int64, orderType string, lines []orderLine, couponCode string) (*CreatedOrder, *Err) {
	total := decimal.Zero
	couponLines := make([]coupon_policy.CartLine, 0, len(lines))
	for _, ln := range lines {
		total = total.Add(money.Parse(ln.amount))
		couponLines = append(couponLines, coupon_policy.CartLine{Kind: CartKind, Amount: ln.amount})
	}
	totalStr := money.Format(total)
	discount := "0.00"
	var couponID int64
	alloc := map[int]string{}
	if couponCode != "" {
		res, rc := coupon_policy.EvaluateCart(ctx, coupon_policy.EvalCartReq{Code: couponCode, TenantID: tenantID, Lines: couponLines})
		if rc != code.CouponSuccess {
			return nil, fail(rc)
		}
		discount, couponID = res.Discount, res.CouponID
		alloc = allocate(discount, couponLines, res.AppliedLines)
	}
	payable := money.SubFloor0(totalStr, discount)
	ord := &entity.Order{
		TenantId: tenantID, OrderNo: newOrderNo(tenantID), Type: orderType, Status: 0,
		TotalAmount: totalStr, DiscountAmount: discount, PayableAmount: payable, PaidAmount: "0.00",
		Currency: currency.Base(), ExchangeRate: "1", ForeignAmount: payable,
		ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(order_service.OrderExpireDuration())),
		CouponId:  zeronull.Int8(couponID),
	}
	okCreate := repo.CreateOrderWithItemsThen(ctx, ord, nil, func(ctx context.Context, tx pgx.Tx) error {
		for i, ln := range lines {
			disc := alloc[i]
			if disc == "" {
				disc = "0.00"
			}
			p := cartPayload{Name: ln.d.Name, UnicodeName: ln.d.UnicodeName, Suffix: ln.d.Suffix, Years: ln.years, Action: ln.action}
			if err := insertOrderItem(ctx, tx, ord, ln.d.Id, p, ln.d.Registrar, ln.amount, disc, itemSettings{
				ContactID: ln.d.ContactId, DNSMode: ln.d.DnsMode, NameServers: []string{}, AutoRenew: ln.d.AutoRenew}); err != nil {
				return err
			}
		}
		return nil
	})
	if !okCreate {
		return nil, fail(code.DomainOrderFailed)
	}
	notify_service.NotifyOrderCreated(ctx, ord)
	return &CreatedOrder{OrderID: ord.Id, OrderNo: ord.OrderNo, TotalAmount: totalStr, DiscountAmount: discount,
		PayableAmount: payable, ItemCount: len(lines)}, nil
}

// allocate 券抵扣按金额分摊到适用行（末行吃余数）。
func allocate(discount string, lines []coupon_policy.CartLine, applied []int) map[int]string {
	out := map[int]string{}
	d := money.Parse(discount)
	if !d.IsPositive() || len(applied) == 0 {
		return out
	}
	base := decimal.Zero
	for _, i := range applied {
		base = base.Add(money.Parse(lines[i].Amount))
	}
	if !base.IsPositive() {
		return out
	}
	left := d
	for n, i := range applied {
		share := left
		if n < len(applied)-1 {
			share = d.Mul(money.Parse(lines[i].Amount)).Div(base).Round(2)
			if share.GreaterThan(left) {
				share = left
			}
		}
		left = left.Sub(share)
		out[i] = money.Format(share)
	}
	return out
}

// renewPrice 一个已有域名续费 years 年的金额（后缀停售也能续费，只要注册商还在、价格有效）。
func renewPrice(ctx context.Context, d *entity.Domain, years int, s Settings) (string, *Err) {
	row, ok := suffixOfName(ctx, d.Name)
	if !ok || row == nil {
		return "", failf(code.DomainPriceUnavailable, "%s 的后缀暂未定价", domainLabel(d, d.Name))
	}
	r, rok := registrarForExisting(ctx, d.Registrar)
	if !rok {
		return "", fail(code.DomainRegistrarNotFound)
	}
	min, max := yearsRange(row, r)
	if years < min || years > max {
		return "", failf(code.DomainInvalidYears, "可续费 %d–%d 年", min, max)
	}
	// 注册局一般只允许到期时间在 10 年以内
	if exp := time.Time(d.ExpiresAt); !exp.IsZero() && exp.AddDate(years, 0, 0).After(nowFn().AddDate(10, 0, 0)) {
		return "", failf(code.DomainInvalidYears, "续费后到期时间不能超过 10 年")
	}
	amt := AmountFor(priced(row, s), entity.DomainActionRenew, years)
	if !money.IsPositive(amt) {
		return "", failf(code.DomainPriceUnavailable, "%s 暂未定价", domainLabel(d, d.Name))
	}
	return amt, nil
}

// CreateRenewOrder 批量续费建单。全部校验通过才建单。
func CreateRenewOrder(ctx context.Context, tenantID int64, ids []int64, years int, couponCode string) (*CreatedOrder, *Err) {
	ids = dedupIDs(ids)
	if len(ids) == 0 || len(ids) > 100 {
		return nil, failf(code.DomainInvalidRequest, "一次 1–100 个")
	}
	if years <= 0 {
		years = 1
	}
	s := LoadSettings(ctx)
	lines := make([]orderLine, 0, len(ids))
	for _, id := range ids {
		d, ok := loadDomain(ctx, tenantID, id)
		if !ok {
			return nil, fail(code.DomainNotFound)
		}
		if !liveStatus(d.Status) {
			if d.Status == entity.DomainStatusRedemption {
				return nil, failf(code.DomainStatusInvalid, "%s 已进入赎回期，请走赎回", domainLabel(d, d.Name))
			}
			return nil, failf(code.DomainStatusInvalid, "%s 当前不能续费", domainLabel(d, d.Name))
		}
		if renewBusy(ctx, d.Id) {
			return nil, failf(code.DomainTaskBusy, "%s 已有待支付或处理中的续费", domainLabel(d, d.Name))
		}
		amt, e := renewPrice(ctx, d, years, s)
		if e != nil {
			return nil, e
		}
		lines = append(lines, orderLine{d: d, action: entity.DomainActionRenew, years: years, amount: amt})
	}
	return createDomainOrder(ctx, tenantID, "renew", lines, couponCode)
}

// RedeemQuote 赎回报价。
func RedeemQuote(ctx context.Context, tenantID, id int64) (string, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return "", fail(code.DomainNotFound)
	}
	return redeemPrice(ctx, d)
}

func redeemPrice(ctx context.Context, d *entity.Domain) (string, *Err) {
	if d.Status != entity.DomainStatusRedemption {
		return "", failf(code.DomainStatusInvalid, "只有赎回期内的域名可以赎回")
	}
	r, rok := registrarForExisting(ctx, d.Registrar)
	if !rok {
		return "", fail(code.DomainRegistrarNotFound)
	}
	if !plugin.RegistrarSupports(ctx, r.P, "redeem") {
		return "", fail(code.DomainFeatureUnsupported)
	}
	row, ok := suffixOfName(ctx, d.Name)
	if !ok || row == nil {
		return "", fail(code.DomainPriceUnavailable)
	}
	amt := AmountFor(priced(row, LoadSettings(ctx)), entity.DomainActionRedeem, 1)
	if !money.IsPositive(amt) {
		return "", fail(code.DomainPriceUnavailable)
	}
	return amt, nil
}

// CreateRedeemOrder 赎回建单。
func CreateRedeemOrder(ctx context.Context, tenantID, id int64, couponCode string) (*CreatedOrder, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainNotFound)
	}
	amt, e := redeemPrice(ctx, d)
	if e != nil {
		return nil, e
	}
	if renewBusy(ctx, d.Id) {
		return nil, fail(code.DomainTaskBusy)
	}
	return createDomainOrder(ctx, d.TenantId, "renew", []orderLine{{d: d, action: entity.DomainActionRedeem, years: 1, amount: amt}}, couponCode)
}

// spendable 租户能用来付款的余额（各资产账户之和，不含授信——自动续费不透支）。
func spendable(ctx context.Context, tenantID int64) decimal.Decimal {
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, tenantID).Scan(&raw); err != nil {
		return decimal.Zero
	}
	return money.Parse(raw)
}

// AutoRenewResult 一轮自动续费的结果。
type AutoRenewResult struct {
	Paid         int `json:"paid"`
	Insufficient int `json:"insufficient"`
	Failed       int `json:"failed"`
}

// RunAutoRenew 自动续费：到期前 AutoRenewDaysBefore 天内、开了自动续费的域名，续 1 年、扣余额。
// 余额不足不建单，发「自动续费失败」提醒（每个域名每天最多一条），第二天再试，直到过了续费期。
func RunAutoRenew(ctx context.Context) AutoRenewResult {
	var res AutoRenewResult
	if !dbReady() {
		return res
	}
	s := LoadSettings(ctx)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_names d
		WHERE d.auto_renew AND d.status IN ('active','expired') AND d.expires_at IS NOT NULL
		  AND d.expires_at <= NOW() + make_interval(days => $1)
		ORDER BY d.expires_at LIMIT 500`, s.AutoRenewDaysBefore)
	if err != nil {
		hlog.CtxErrorf(ctx, "domain auto renew: query: %v", err)
		return res
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.Domain])
	if err != nil {
		hlog.CtxErrorf(ctx, "domain auto renew: scan: %v", err)
		return res
	}
	for i := range list {
		d := &list[i]
		if renewBusy(ctx, d.Id) {
			continue
		}
		amt, e := renewPrice(ctx, d, 1, s)
		if e != nil {
			res.Failed++
			notifyAutoRenewFailed(ctx, d, "", "续费价格不可用："+e.Detail)
			continue
		}
		if spendable(ctx, d.TenantId).LessThan(money.Parse(amt)) {
			res.Insufficient++
			notifyAutoRenewFailed(ctx, d, amt, "账户余额不足")
			continue
		}
		co, e := createDomainOrder(ctx, d.TenantId, "renew", []orderLine{{d: d, action: entity.DomainActionRenew, years: 1, amount: amt}}, "")
		if e != nil {
			res.Failed++
			continue
		}
		if rc := order_service.PayOrderByBalanceSystem(ctx, co.OrderID, "域名自动续费 "+d.Name); rc != code.OrderSuccess {
			// 并发下余额被别的扣款用掉了：撤掉这张单，明天再试
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE orders SET status = 2, cancelled_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = 0`, co.OrderID)
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'cancelled', updated_at = NOW() WHERE order_id = $1 AND status = 'unpaid'`, co.OrderID)
			if rc == code.InsufficientBalance {
				res.Insufficient++
				notifyAutoRenewFailed(ctx, d, amt, "账户余额不足")
			} else {
				res.Failed++
				hlog.CtxWarnf(ctx, "domain auto renew: %s 扣款失败 code=%d", d.Name, rc)
			}
			continue
		}
		res.Paid++
	}
	return res
}

// notifyAutoRenewFailed 每个域名每天最多提醒一次。
func notifyAutoRenewFailed(ctx context.Context, d *entity.Domain, amount, reason string) {
	if globals.CacheClient != nil {
		key := "domain:autorenew_notified:" + itoa(int(d.Id)) + ":" + nowFn().Format("20060102")
		if okSet, err := globals.CacheClient.SetNX(ctx, key, "1", 26*time.Hour); err == nil && !okSet {
			return
		}
	}
	if amount == "" {
		amount = "-"
	}
	sendTenant(ctx, d.TenantId, EventAutoRenewFail, "domain_auto_renew_failed", map[string]string{
		"name": domainLabel(d, d.Name), "amount": amount, "reason": reason,
	})
}
