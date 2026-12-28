package mail_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 统一购物车里的企业邮箱行（kind = "mail"），只用于**新购**；续费、加用户、升级直接建单（renew.go）。
//
// payload（加车 / 改行时提交）：
//
//	{"edition_id":3,"users":5,"years":1,"domain":"example.com"}   // domain 可不填：先买，之后再绑定
//
// 结算设置（checkout 的 ext_settings.mail，一单共用一份）：
//
//	{"auto_renew":true}

// CartKind 购物车里邮箱行的 kind（也是优惠券 ext_scopes 里的业务名）。
const CartKind = "mail"

func init() { cart_service.RegisterExtKind(CartKind, cartKind{}) }

type cartKind struct{}

type cartPayload struct {
	EditionID     int64  `json:"edition_id"`
	Users         int    `json:"users"`
	Years         int    `json:"years"`
	Domain        string `json:"domain"`
	UnicodeDomain string `json:"unicode_domain"`
}

func parsePayload(v any) cartPayload {
	m := toMap(v)
	return cartPayload{EditionID: int64Of(m, "edition_id"), Users: intOf(m, "users"), Years: intOf(m, "years"),
		Domain: strOf(m, "domain"), UnicodeDomain: strOf(m, "unicode_domain")}
}

type checkedLine struct {
	p       cartPayload
	row     *entity.MailEdition
	prov    *Provider
	prices  Prices
	amount  string
	minU    int
	maxU    int
	minY    int
	maxY    int
	edTitle string
}

// lineCheck 校验一条车内邮箱行能不能买，返回规范化后的字段与定价。
func lineCheck(ctx context.Context, tenantID int64, in cartPayload, s Settings) (*checkedLine, *Err) {
	ln := &checkedLine{p: in}
	row, p, pr, e := sellableEdition(ctx, in.EditionID)
	ln.row, ln.prov, ln.prices = row, p, pr
	if row != nil {
		ln.edTitle = editionTitle(row, p)
	}
	if e != nil {
		return ln, e
	}
	ln.minU, ln.maxU, ln.minY, ln.maxY = limits(row, p, s)
	users, years, e := checkUsersYears(row, p, s, in.Users, in.Years)
	ln.p.Users, ln.p.Years = users, years
	if e != nil {
		return ln, e
	}
	if strings.TrimSpace(in.Domain) != "" {
		ascii, uni, err := NormalizeDomain(in.Domain)
		if err != nil {
			return ln, failf(code.MailInvalidDomain, "%s 不是合法的域名", in.Domain)
		}
		ln.p.Domain, ln.p.UnicodeDomain = ascii, uni
		if domainUsed(ctx, ascii, 0) {
			return ln, failf(code.MailDomainInUse, "%s 已绑定了企业邮箱", uni)
		}
		if tenantID > 0 && domainInPendingOrder(ctx, tenantID, ascii) {
			return ln, failf(code.MailDomainInUse, "%s 已有待支付或处理中的企业邮箱订单", uni)
		}
	} else {
		ln.p.Domain, ln.p.UnicodeDomain = "", ""
	}
	ln.amount = CreateAmount(pr, users, years)
	if !money.IsPositive(ln.amount) {
		return ln, failf(code.MailPriceUnavailable, "「%s」暂未定价", ln.edTitle)
	}
	return ln, nil
}

func setDetail(ctx context.Context, e *Err) int {
	if e.Detail != "" {
		errdetail.Set(ctx, e.Detail)
	}
	return e.Code
}

func (cartKind) Normalize(ctx context.Context, tenantID int64, payload map[string]any) (map[string]any, string, int) {
	ln, e := lineCheck(ctx, tenantID, parsePayload(payload), LoadSettings(ctx))
	if e != nil {
		return nil, "", setDetail(ctx, e)
	}
	m := map[string]any{"edition_id": ln.p.EditionID, "users": ln.p.Users, "years": ln.p.Years,
		"domain": ln.p.Domain, "unicode_domain": ln.p.UnicodeDomain}
	key := ""
	if ln.p.Domain != "" {
		// 同一个域名只留一行（再加一次 = 改这一行）；没填域名的每次都是新的一行
		key = "domain:" + ln.p.Domain
	}
	return m, key, code.CartSuccess
}

func subtitle(users, years int, uniDomain string) string {
	s := itoa(users) + " 用户 · " + itoa(years) + " 年"
	if uniDomain != "" {
		return s + " · " + uniDomain
	}
	return s + " · 稍后绑定域名"
}

func (cartKind) Lines(ctx context.Context, tenantID int64, items []entity.CartExtItem) []cart_service.ExtLine {
	s := LoadSettings(ctx)
	out := make([]cart_service.ExtLine, 0, len(items))
	for _, it := range items {
		in := parsePayload(it.Payload)
		ln, e := lineCheck(ctx, tenantID, in, s)
		title := "企业邮箱"
		if ln.edTitle != "" {
			title = "企业邮箱 · " + ln.edTitle
		}
		uni := ln.p.UnicodeDomain
		if uni == "" {
			uni = ln.p.Domain
		}
		row := cart_service.ExtLine{Id: it.Id, Kind: CartKind, Title: title, Subtitle: subtitle(ln.p.Users, ln.p.Years, uni),
			Payload: map[string]any{"edition_id": ln.p.EditionID, "users": ln.p.Users, "years": ln.p.Years,
				"domain": ln.p.Domain, "unicode_domain": uni},
			Amount: "0.00"}
		if e != nil {
			row.Unavailable = true
			row.Reason = e.Detail
			if row.Reason == "" {
				row.Reason = "暂不能购买"
			}
			out = append(out, row)
			continue
		}
		row.Amount = ln.amount
		row.Extra = map[string]any{"prices": ln.prices, "min_users": ln.minU, "max_users": ln.maxU,
			"min_years": ln.minY, "max_years": ln.maxY, "provider": ln.row.Provider, "edition": ln.row.Edition,
			"notice": purchaseNotice(s), "is_test": ln.prov != nil && ln.prov.Info.TestOnly}
		out = append(out, row)
	}
	return out
}

// CheckoutSettings 结算时的「企业邮箱设置」，一单里的邮箱共用一份。
type CheckoutSettings struct {
	AutoRenew bool `json:"auto_renew"`
}

// itemSettings 落到 mail_order_items.settings 的内容。
type itemSettings struct {
	AutoRenew     bool   `json:"auto_renew"`
	UnicodeDomain string `json:"unicode_domain,omitempty"`
	BaseExpires   string `json:"base_expires,omitempty"` // 续费 / 加用户 / 升级：开单时的到期日，付款时核对用（change_guard.go）
}

func parseItemSettings(v any) itemSettings {
	m := toMap(v)
	return itemSettings{AutoRenew: boolOf(m, "auto_renew"), UnicodeDomain: strOf(m, "unicode_domain")}
}

func (cartKind) Prepare(ctx context.Context, tenantID int64, items []entity.CartExtItem, raw []byte) (*cart_service.ExtCheckout, int) {
	if len(items) == 0 {
		return nil, code.CartSuccess
	}
	var cs CheckoutSettings
	if len(raw) > 0 && string(raw) != "null" {
		if err := sonic.Unmarshal(raw, &cs); err != nil {
			return nil, setDetail(ctx, failf(code.MailInvalidRequest, "企业邮箱设置格式不对"))
		}
	}
	s := LoadSettings(ctx)
	lines := make([]*checkedLine, 0, len(items))
	ids := make([]int64, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		ln, e := lineCheck(ctx, tenantID, parsePayload(it.Payload), s)
		if e != nil {
			return nil, setDetail(ctx, e)
		}
		if ln.p.Domain != "" {
			if seen[ln.p.Domain] {
				return nil, setDetail(ctx, failf(code.MailDomainInUse, "%s 在购物车里出现了两次", ln.p.UnicodeDomain))
			}
			seen[ln.p.Domain] = true
		}
		lines = append(lines, ln)
		ids = append(ids, it.Id)
	}
	// 结算前问一次上游：填了域名的，域名能不能开通。上游查不了（网络等）就放过，以开通结果为准
	if bad := precheckDomains(ctx, lines); len(bad) > 0 {
		return nil, setDetail(ctx, failf(code.MailDomainUnavailable, "%s，请换一个域名或先不填域名", strings.Join(bad, "；")))
	}
	co := &cart_service.ExtCheckout{}
	for i, ln := range lines {
		co.Lines = append(co.Lines, cart_service.ExtCheckoutLine{CartItemID: ids[i], Amount: ln.amount})
	}
	co.Persist = func(ctx context.Context, tx pgx.Tx, ord *entity.Order, discounts map[int64]string) error {
		for i, ln := range lines {
			disc := money.Normalize(discounts[ids[i]])
			if disc == "" {
				disc = "0.00"
			}
			if err := insertOrderItem(ctx, tx, ord, orderItem{action: entity.MailActionCreate, provider: ln.row.Provider,
				editionID: ln.row.Id, edition: ln.row.Edition, editionTitle: ln.edTitle, domain: ln.p.Domain,
				users: ln.p.Users, years: ln.p.Years, amount: ln.amount, discount: disc,
				settings: itemSettings{AutoRenew: cs.AutoRenew, UnicodeDomain: ln.p.UnicodeDomain}}); err != nil {
				return err
			}
		}
		return nil
	}
	co.AfterCommit = func(ctx context.Context, ord *entity.Order) {
		hlog.CtxInfof(ctx, "mail checkout: order=%s tenant=%d mailboxes=%d", ord.OrderNo, tenantID, len(lines))
	}
	return co, code.CartSuccess
}

// precheckDomains 填了域名的行，问服务商能不能开通。返回不能开通的说明。
func precheckDomains(ctx context.Context, lines []*checkedLine) []string {
	var bad []string
	for _, ln := range lines {
		if ln.p.Domain == "" || ln.prov == nil {
			continue
		}
		res, err := ln.prov.P.CheckDomain(ctx, ln.p.Domain)
		if err != nil {
			hlog.CtxWarnf(ctx, "mail checkout precheck %s: %v", ln.p.Domain, err)
			continue
		}
		if res != nil && !res.Available {
			bad = append(bad, ln.p.UnicodeDomain+" 不能开通企业邮箱（"+nonEmpty(res.Reason, "服务商拒绝")+"）")
		}
	}
	return bad
}
