package mail_service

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
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
)

// 续费 / 加用户 / 升级版本：对已有邮箱直接建一张订单（不经过购物车），付款走现有的订单支付接口；
// 付款后由同一个履约器提交上游。自动续费是系统替客户建单并用余额付款。
// 开通后不退款：这些订单只有在上游失败时才自动退回余额。

// CreatedOrder 建单结果。
type CreatedOrder struct {
	OrderID        int64  `json:"order_id"`
	OrderNo        string `json:"order_no"`
	TotalAmount    string `json:"total_amount"`
	DiscountAmount string `json:"discount_amount"`
	PayableAmount  string `json:"payable_amount"`
	ItemCount      int    `json:"item_count"`
}

// changeBusy 该邮箱有没有进行中的变更（未过期的待支付单，或已付款还没出结果，或换绑在处理）。
// 续费、加用户、升级互相按当时的用户数 / 版本算价，同一时刻只允许一个。
func changeBusy(ctx context.Context, mailboxID int64) bool {
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.mailbox_id = $1 AND i.action IN ('renew','add_users','upgrade')
		  AND ((i.status = 'unpaid' AND o.status = 0 AND (o.expires_at IS NULL OR o.expires_at > NOW()))
		       OR i.status IN ('queued','processing','suspended'))`, mailboxID).Scan(&n)
	return n > 0 || hasBusy(ctx, mailboxID, entity.MailActionChangeDomain)
}

// pricedForMailbox 已有邮箱当前版本的售价（版本停售了也能续费 / 加用户，只要服务商还在、版本行还在、有价格）。
func pricedForMailbox(ctx context.Context, mb *entity.MailMailbox, s Settings) (*entity.MailEdition, *Provider, Prices, *Err) {
	p, ok := providerForExisting(ctx, mb.Provider)
	if !ok {
		return nil, nil, Prices{}, fail(code.MailProviderNotFound)
	}
	row, ok := editionByID(ctx, mb.EditionId)
	if !ok {
		return nil, p, Prices{}, failf(code.MailPriceUnavailable, "「%s」已暂停销售，请联系客服", nonEmpty(mb.EditionTitle, mb.Edition))
	}
	pr := priced(row, s)
	if !money.IsPositive(pr.Renew) {
		return row, p, pr, failf(code.MailPriceUnavailable, "「%s」暂未定价", editionTitle(row, p))
	}
	return row, p, pr, nil
}

// QuoteChange 已有邮箱的报价：action = renew（years）/ add_users（addUsers）/ upgrade（targetEditionID）。
func QuoteChange(ctx context.Context, tenantID, id int64, action string, years, addUsers int, targetEditionID int64) (*Quote, *entity.MailMailbox, *Err) {
	mb, ok := loadMailbox(ctx, tenantID, id)
	if !ok {
		return nil, nil, fail(code.MailNotFound)
	}
	if mb.Status == entity.MailStatusPendingDomain {
		return nil, mb, failf(code.MailDomainRequired, "邮箱还没开通，先绑定域名")
	}
	s := LoadSettings(ctx)
	row, p, pr, e := pricedForMailbox(ctx, mb, s)
	if e != nil {
		return nil, mb, e
	}
	_, maxU, minY, maxY := limits(row, p, s)
	now := nowFn()
	switch action {
	case entity.MailActionRenew:
		if !liveStatus(mb.Status) {
			return nil, mb, failf(code.MailStatusInvalid, "邮箱当前不能续费")
		}
		if years == 0 {
			years = minY
		}
		if years < minY || years > maxY {
			return nil, mb, failf(code.MailInvalidYears, "可续费 %d–%d 年", minY, maxY)
		}
		if exp := time.Time(mb.ExpiresAt); !exp.IsZero() && exp.AddDate(years, 0, 0).After(now.AddDate(10, 0, 0)) {
			return nil, mb, failf(code.MailInvalidYears, "续费后到期时间不能超过 10 年")
		}
		return &Quote{Action: action, Amount: RenewAmount(pr, mb.Users, years), UnitPrice: pr.Renew, Users: mb.Users, Years: years,
			Prices: pr, Formula: itoa(mb.Users) + " 用户 × 续费 " + pr.Renew + " × " + itoa(years) + " 年"}, mb, nil
	case entity.MailActionAddUsers:
		if mb.Status != entity.MailStatusActive {
			if mb.Status == entity.MailStatusExpired {
				return nil, mb, fail(code.MailExpired)
			}
			return nil, mb, failf(code.MailStatusInvalid, "邮箱当前不能增加用户")
		}
		days := remainingDays(time.Time(mb.ExpiresAt), now)
		if days <= 0 {
			return nil, mb, fail(code.MailExpired)
		}
		if addUsers < 1 || mb.Users+addUsers > maxU {
			return nil, mb, failf(code.MailInvalidUsers, "最多再加 %d 个用户（上限 %d）", max(maxU-mb.Users, 0), maxU)
		}
		return &Quote{Action: action, Amount: ProrateAmount(pr.PerUser, addUsers, days), UnitPrice: pr.PerUser, Users: mb.Users + addUsers,
			AddUsers: addUsers, Days: days, Prices: pr,
			Formula: itoa(addUsers) + " 用户 × " + pr.PerUser + " × " + itoa(days) + " / 365 天"}, mb, nil
	case entity.MailActionUpgrade:
		if mb.Status != entity.MailStatusActive {
			if mb.Status == entity.MailStatusExpired {
				return nil, mb, fail(code.MailExpired)
			}
			return nil, mb, failf(code.MailStatusInvalid, "邮箱当前不能升级")
		}
		if !plugin.MailSupports(ctx, p.P, "upgrade_edition") {
			return nil, mb, failf(code.MailFeatureUnsupported, "「%s」不支持升级版本", providerTitle(mb.Provider))
		}
		allowed := false
		for _, t := range upgradeTargets(ctx, row, p, s) {
			if t.Id == targetEditionID {
				allowed = true
			}
		}
		if !allowed {
			return nil, mb, fail(code.MailCannotUpgrade)
		}
		target, _ := editionByID(ctx, targetEditionID)
		tp := priced(target, s)
		tMin, tMax, _, _ := limits(target, p, s)
		if mb.Users < tMin || mb.Users > tMax {
			return nil, mb, failf(code.MailInvalidUsers, "「%s」要求 %d–%d 个用户", editionTitle(target, p), tMin, tMax)
		}
		days := remainingDays(time.Time(mb.ExpiresAt), now)
		if days <= 0 {
			return nil, mb, fail(code.MailExpired)
		}
		diff := money.Parse(tp.PerUser).Sub(money.Parse(pr.PerUser))
		if !diff.IsPositive() {
			return nil, mb, failf(code.MailPriceUnavailable, "两个版本的单价没有差额，暂不能在线升级，请联系客服")
		}
		unit := money.Format(diff)
		return &Quote{Action: action, Amount: ProrateAmount(unit, mb.Users, days), UnitPrice: unit, Users: mb.Users, Days: days,
			Prices: tp, Formula: itoa(mb.Users) + " 用户 × (" + tp.PerUser + " − " + pr.PerUser + ") × " + itoa(days) + " / 365 天"}, mb, nil
	}
	return nil, mb, failf(code.MailInvalidRequest, "action 只能是 renew / add_users / upgrade")
}

type changeLine struct {
	mb     *entity.MailMailbox
	action string
	q      *Quote
	target int64
}

// createMailOrder 建一张只有邮箱行的订单。
func createMailOrder(ctx context.Context, tenantID int64, orderType string, lines []changeLine, couponCode string) (*CreatedOrder, *Err) {
	total := decimal.Zero
	couponLines := make([]coupon_policy.CartLine, 0, len(lines))
	for _, ln := range lines {
		total = total.Add(money.Parse(ln.q.Amount))
		couponLines = append(couponLines, coupon_policy.CartLine{Kind: CartKind, Amount: ln.q.Amount})
	}
	totalStr := money.Format(total)
	if !total.IsPositive() {
		return nil, fail(code.MailPriceUnavailable)
	}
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
			disc := nonEmpty(alloc[i], "0.00")
			it := orderItem{action: ln.action, provider: ln.mb.Provider, editionID: ln.mb.EditionId, edition: ln.mb.Edition,
				editionTitle: ln.mb.EditionTitle, targetEditionID: ln.target, mailboxID: ln.mb.Id, domain: ln.mb.Domain,
				users: ln.mb.Users, addUsers: ln.q.AddUsers, years: ln.q.Years, days: ln.q.Days,
				amount: ln.q.Amount, discount: disc, settings: itemSettings{AutoRenew: ln.mb.AutoRenew, UnicodeDomain: ln.mb.UnicodeDomain}}
			if err := insertOrderItem(ctx, tx, ord, it); err != nil {
				return err
			}
		}
		return nil
	})
	if !okCreate {
		return nil, fail(code.MailOrderFailed)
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

// CreateRenewOrder 批量续费建单。全部校验通过才建单。
func CreateRenewOrder(ctx context.Context, tenantID int64, ids []int64, years int, couponCode string) (*CreatedOrder, *Err) {
	ids = dedupIDs(ids)
	if len(ids) == 0 || len(ids) > 100 {
		return nil, failf(code.MailInvalidRequest, "一次 1–100 个")
	}
	lines := make([]changeLine, 0, len(ids))
	for _, id := range ids {
		q, mb, e := QuoteChange(ctx, tenantID, id, entity.MailActionRenew, years, 0, 0)
		if e != nil {
			if mb != nil && e.Detail != "" {
				e.Detail = nonEmpty(mb.UnicodeDomain, mb.Domain) + "：" + e.Detail
			}
			return nil, e
		}
		if changeBusy(ctx, mb.Id) {
			return nil, failf(code.MailTaskBusy, "%s 已有待支付或处理中的变更", nonEmpty(mb.UnicodeDomain, mb.Domain))
		}
		lines = append(lines, changeLine{mb: mb, action: entity.MailActionRenew, q: q})
	}
	return createMailOrder(ctx, tenantID, "renew", lines, couponCode)
}

// CreateAddUsersOrder 加用户建单（按剩余时间折算）。
func CreateAddUsersOrder(ctx context.Context, tenantID, id int64, addUsers int, couponCode string) (*CreatedOrder, *Err) {
	q, mb, e := QuoteChange(ctx, tenantID, id, entity.MailActionAddUsers, 0, addUsers, 0)
	if e != nil {
		return nil, e
	}
	if changeBusy(ctx, mb.Id) {
		return nil, fail(code.MailTaskBusy)
	}
	return createMailOrder(ctx, tenantID, "upgrade", []changeLine{{mb: mb, action: entity.MailActionAddUsers, q: q}}, couponCode)
}

// CreateUpgradeOrder 升级版本建单（按剩余时间折算差价）。
func CreateUpgradeOrder(ctx context.Context, tenantID, id, targetEditionID int64, couponCode string) (*CreatedOrder, *Err) {
	q, mb, e := QuoteChange(ctx, tenantID, id, entity.MailActionUpgrade, 0, 0, targetEditionID)
	if e != nil {
		return nil, e
	}
	if changeBusy(ctx, mb.Id) {
		return nil, fail(code.MailTaskBusy)
	}
	return createMailOrder(ctx, tenantID, "upgrade", []changeLine{{mb: mb, action: entity.MailActionUpgrade, q: q, target: targetEditionID}}, couponCode)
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

// RunAutoRenew 自动续费：到期前 AutoRenewDaysBefore 天内、开了自动续费的邮箱，续 1 年、扣余额。
// 余额不足不建单，发「自动续费失败」提醒（每个邮箱每天最多一条），第二天再试，直到过了保留期。
func RunAutoRenew(ctx context.Context) AutoRenewResult {
	var res AutoRenewResult
	if !dbReady() {
		return res
	}
	s := LoadSettings(ctx)
	list, err := mailboxesWhere(ctx, `auto_renew AND status IN ('active','expired') AND expires_at IS NOT NULL
		AND expires_at <= NOW() + make_interval(days => $1) ORDER BY expires_at LIMIT 500`, s.AutoRenewDaysBefore)
	if err != nil {
		hlog.CtxErrorf(ctx, "mail auto renew: query: %v", err)
		return res
	}
	for i := range list {
		mb := &list[i]
		if changeBusy(ctx, mb.Id) {
			continue
		}
		q, _, e := QuoteChange(ctx, mb.TenantId, mb.Id, entity.MailActionRenew, 1, 0, 0)
		if e != nil {
			res.Failed++
			notifyAutoRenewFailed(ctx, mb, "", "续费价格不可用："+nonEmpty(e.Detail, "版本已停售"))
			continue
		}
		if spendable(ctx, mb.TenantId).LessThan(money.Parse(q.Amount)) {
			res.Insufficient++
			notifyAutoRenewFailed(ctx, mb, q.Amount, "账户余额不足")
			continue
		}
		co, e := createMailOrder(ctx, mb.TenantId, "renew", []changeLine{{mb: mb, action: entity.MailActionRenew, q: q}}, "")
		if e != nil {
			res.Failed++
			continue
		}
		if rc := order_service.PayOrderByBalanceSystem(ctx, co.OrderID, "企业邮箱自动续费 "+mb.Domain); rc != code.OrderSuccess {
			// 并发下余额被别的扣款用掉了：撤掉这张单，明天再试
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE orders SET status = 2, cancelled_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = 0`, co.OrderID)
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'cancelled', updated_at = NOW() WHERE order_id = $1 AND status = 'unpaid'`, co.OrderID)
			if rc == code.InsufficientBalance {
				res.Insufficient++
				notifyAutoRenewFailed(ctx, mb, q.Amount, "账户余额不足")
			} else {
				res.Failed++
				hlog.CtxWarnf(ctx, "mail auto renew: %s 扣款失败 code=%d", mb.Domain, rc)
			}
			continue
		}
		res.Paid++
	}
	return res
}

// notifyAutoRenewFailed 每个邮箱每天最多提醒一次。
func notifyAutoRenewFailed(ctx context.Context, mb *entity.MailMailbox, amount, reason string) {
	if globals.CacheClient != nil {
		key := "mail:autorenew_notified:" + itoa(int(mb.Id)) + ":" + nowFn().Format("20060102")
		if okSet, err := globals.CacheClient.SetNX(ctx, key, "1", 26*time.Hour); err == nil && !okSet {
			return
		}
	}
	sendTenant(ctx, mb.TenantId, EventAutoRenewFail, "mail_auto_renew_failed", map[string]string{
		"domain": nonEmpty(mb.UnicodeDomain, mb.Domain), "amount": nonEmpty(amount, "-"), "reason": reason,
	})
}
