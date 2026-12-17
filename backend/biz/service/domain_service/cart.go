package domain_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 统一购物车里的域名行（kind = "domain"）。
//
// payload（加车 / 改行时提交）：
//
//	{"name":"example.com","years":1,"action":"register"}
//	{"name":"example.net","action":"transfer","auth_code":"…"}     // 转入，年限固定 1（附带续费 1 年）
//
// 结算设置（checkout 的 ext_settings.domain，一单共用一份）：
//
//	{"contact_id":12,"dns_mode":"default","name_servers":[],"auto_renew":true}

// CartKind 购物车里域名行的 kind。
const CartKind = "domain"

func init() { cart_service.RegisterExtKind(CartKind, cartKind{}) }

type cartKind struct{}

// cartPayload 规范化后的车内字段。
type cartPayload struct {
	Name        string `json:"name"`
	UnicodeName string `json:"unicode_name"`
	Suffix      string `json:"suffix"`
	Years       int    `json:"years"`
	Action      string `json:"action"`
	AuthCode    string `json:"auth_code,omitempty"`
}

func parsePayload(v any) cartPayload {
	m := toMap(v)
	return cartPayload{Name: strOf(m, "name"), UnicodeName: strOf(m, "unicode_name"), Suffix: strOf(m, "suffix"),
		Years: intOf(m, "years"), Action: strOf(m, "action"), AuthCode: strOf(m, "auth_code")}
}

// lineCheck 校验一条车内域名行能不能买，返回规范化后的字段、后缀行、注册商与售价。
func lineCheck(ctx context.Context, tenantID int64, in cartPayload, s Settings) (cartPayload, *entity.DomainSuffix, *Registrar, Prices, *Err) {
	ascii, uni, err := NormalizeName(in.Name)
	if err != nil {
		return in, nil, nil, Prices{}, fail(code.DomainInvalidName)
	}
	in.Name, in.UnicodeName = ascii, uni
	if in.Action == "" {
		in.Action = entity.DomainActionRegister
	}
	idx := suffixIndex(ctx, true)
	_, sfx, good := splitName(ascii, suffixSet(idx))
	if !good {
		return in, nil, nil, Prices{}, failf(code.DomainSuffixUnsupported, "%s 的后缀暂不支持", uni)
	}
	in.Suffix = sfx
	row := idx[sfx]
	if row.IsTest && isProduction() {
		return in, nil, nil, Prices{}, failf(code.DomainSuffixUnsupported, "%s 的后缀暂不支持", uni)
	}
	r, rok := registrar(ctx, row.Registrar)
	if !rok {
		return in, row, nil, Prices{}, failf(code.DomainSuffixUnsupported, "%s 的后缀暂停销售", uni)
	}
	p := priced(row, s)
	switch in.Action {
	case entity.DomainActionRegister:
		min, max := yearsRange(row, r)
		if in.Years == 0 {
			in.Years = min
		}
		if in.Years < min || in.Years > max {
			return in, row, r, p, failf(code.DomainInvalidYears, "%s 可注册 %d–%d 年", uni, min, max)
		}
		in.AuthCode = ""
	case entity.DomainActionTransfer:
		if !plugin.RegistrarSupports(ctx, r.P, "transfer") {
			return in, row, r, p, failf(code.DomainFeatureUnsupported, "%s 暂不支持转入", uni)
		}
		in.Years = 1
		in.AuthCode = strings.TrimSpace(in.AuthCode)
		if in.AuthCode == "" {
			return in, row, r, p, failf(code.DomainAuthCodeRequired, "%s 缺少转移码", uni)
		}
		if len(in.AuthCode) > 128 {
			return in, row, r, p, failf(code.DomainInvalidRequest, "转移码太长")
		}
	default:
		return in, row, r, p, failf(code.DomainInvalidRequest, "购物车只能加注册或转入")
	}
	if !money.IsPositive(AmountFor(p, in.Action, in.Years)) {
		return in, row, r, p, failf(code.DomainPriceUnavailable, "%s 暂未定价", uni)
	}
	if ownedNames(ctx, []string{ascii})[ascii] {
		return in, row, r, p, failf(code.DomainAlreadyOwned, "%s 已在平台上", uni)
	}
	if tenantID > 0 && pendingOrderNames(ctx, tenantID, []string{ascii})[ascii] {
		return in, row, r, p, failf(code.DomainAlreadyOwned, "%s 已有待支付或处理中的订单", uni)
	}
	return in, row, r, p, nil
}

func (cartKind) Normalize(ctx context.Context, tenantID int64, payload map[string]any) (map[string]any, string, int) {
	in := parsePayload(payload)
	out, _, _, _, e := lineCheck(ctx, tenantID, in, LoadSettings(ctx))
	if e != nil {
		if e.Detail != "" {
			errdetail.Set(ctx, e.Detail)
		}
		return nil, "", e.Code
	}
	m := map[string]any{"name": out.Name, "unicode_name": out.UnicodeName, "suffix": out.Suffix,
		"years": out.Years, "action": out.Action}
	if out.AuthCode != "" {
		m["auth_code"] = out.AuthCode
	}
	return m, out.Name, code.CartSuccess
}

func subtitle(action string, years int) string {
	switch action {
	case entity.DomainActionTransfer:
		return "转入（含续费 1 年）"
	case entity.DomainActionRenew:
		return "续费 · " + itoa(years) + " 年"
	case entity.DomainActionRedeem:
		return "赎回"
	}
	return "注册 · " + itoa(years) + " 年"
}

func (cartKind) Lines(ctx context.Context, tenantID int64, items []entity.CartExtItem) []cart_service.ExtLine {
	s := LoadSettings(ctx)
	out := make([]cart_service.ExtLine, 0, len(items))
	for _, it := range items {
		in := parsePayload(it.Payload)
		got, row, r, p, e := lineCheck(ctx, tenantID, in, s)
		title := got.UnicodeName
		if title == "" {
			title = in.Name
		}
		ln := cart_service.ExtLine{Id: it.Id, Kind: CartKind, Title: title, Subtitle: subtitle(got.Action, got.Years),
			Payload: map[string]any{"name": got.Name, "unicode_name": got.UnicodeName, "suffix": got.Suffix,
				"years": got.Years, "action": got.Action, "has_auth_code": got.AuthCode != ""},
			Amount: "0.00"}
		if e != nil {
			ln.Unavailable = true
			ln.Reason = e.Detail
			if ln.Reason == "" {
				ln.Reason = "暂不能购买"
			}
			out = append(out, ln)
			continue
		}
		min, max := yearsRange(row, r)
		ln.Amount = AmountFor(p, got.Action, got.Years)
		ln.Extra = map[string]any{"prices": p, "min_years": min, "max_years": max, "registrar": row.Registrar,
			"is_test": row.IsTest}
		out = append(out, ln)
	}
	return out
}

// CheckoutSettings 结算时的「域名设置」，一单里的域名共用一份。
type CheckoutSettings struct {
	ContactID   int64    `json:"contact_id"`
	DNSMode     string   `json:"dns_mode"` // default（注册商默认 DNS）/ custom
	NameServers []string `json:"name_servers"`
	AutoRenew   bool     `json:"auto_renew"`
}

// itemSettings 落到 domain_order_items.settings 的内容。
type itemSettings struct {
	ContactID   int64    `json:"contact_id"`
	DNSMode     string   `json:"dns_mode"`
	NameServers []string `json:"name_servers"`
	AutoRenew   bool     `json:"auto_renew"`
	AuthCode    string   `json:"auth_code,omitempty"`
}

type preparedLine struct {
	cartID int64
	p      cartPayload
	row    *entity.DomainSuffix
	amount string
}

func (cartKind) Prepare(ctx context.Context, tenantID int64, items []entity.CartExtItem, raw []byte) (*cart_service.ExtCheckout, int) {
	if len(items) == 0 {
		return nil, code.CartSuccess
	}
	set := func(e *Err) int {
		if e.Detail != "" {
			errdetail.Set(ctx, e.Detail)
		}
		return e.Code
	}
	var cs CheckoutSettings
	if len(raw) > 0 && string(raw) != "null" {
		if err := sonic.Unmarshal(raw, &cs); err != nil {
			return nil, set(failf(code.DomainInvalidRequest, "域名设置格式不对"))
		}
	}
	s := LoadSettings(ctx)
	lines := make([]preparedLine, 0, len(items))
	registrars := []string{}
	seenReg := map[string]bool{}
	for _, it := range items {
		got, row, _, p, e := lineCheck(ctx, tenantID, parsePayload(it.Payload), s)
		if e != nil {
			return nil, set(e)
		}
		lines = append(lines, preparedLine{cartID: it.Id, p: got, row: row, amount: AmountFor(p, got.Action, got.Years)})
		if !seenReg[row.Registrar] {
			seenReg[row.Registrar] = true
			registrars = append(registrars, row.Registrar)
		}
	}
	// 持有人模板：没有任何审核通过的模板时回专门的码，前端提示去建模板（域名行留在车里）
	if cs.ContactID <= 0 {
		if !hasApprovedContact(ctx, tenantID, registrars) {
			return nil, code.DomainNoApprovedContact
		}
		return nil, code.DomainContactRequired
	}
	c, cok := loadContact(ctx, tenantID, cs.ContactID)
	if !cok {
		return nil, code.DomainContactNotFound
	}
	for _, reg := range registrars {
		if up, st := approvedUpstream(ctx, tenantID, c.Id, reg); up == "" {
			if !hasApprovedContact(ctx, tenantID, registrars) {
				return nil, code.DomainNoApprovedContact
			}
			return nil, set(failf(code.DomainContactNotApproved, "所选模板在「%s」的实名状态为%s", registrarTitle(reg), contactStatusLabel(st)))
		}
	}
	// DNS
	mode := strings.TrimSpace(cs.DNSMode)
	if mode == "" {
		mode = "default"
	}
	var ns []string
	switch mode {
	case "default":
	case "custom":
		var okNS bool
		if ns, okNS = normalizeNameServers(cs.NameServers); !okNS {
			return nil, code.DomainNameServersInvalid
		}
	default:
		return nil, code.DomainNameServersInvalid
	}
	// 提交前再问一次上游（注册的那些）：加车到结算之间可能被别人抢注了，当场告诉用户比付完钱再退款好
	if taken := precheckTaken(ctx, lines); len(taken) > 0 {
		return nil, set(failf(code.DomainNotAvailable, "%s 已被注册，请从购物车删除", strings.Join(taken, "、")))
	}
	co := &cart_service.ExtCheckout{}
	for _, ln := range lines {
		co.Lines = append(co.Lines, cart_service.ExtCheckoutLine{CartItemID: ln.cartID, Amount: ln.amount})
	}
	co.Persist = func(ctx context.Context, tx pgx.Tx, ord *entity.Order, discounts map[int64]string) error {
		for _, ln := range lines {
			st := itemSettings{ContactID: c.Id, DNSMode: mode, NameServers: ns, AutoRenew: cs.AutoRenew, AuthCode: ln.p.AuthCode}
			if st.NameServers == nil {
				st.NameServers = []string{}
			}
			disc := money.Normalize(discounts[ln.cartID])
			if disc == "" {
				disc = "0.00"
			}
			if err := insertOrderItem(ctx, tx, ord, 0, ln.p, ln.row.Registrar, ln.amount, disc, st); err != nil {
				return err
			}
		}
		return nil
	}
	co.AfterCommit = func(ctx context.Context, ord *entity.Order) {
		hlog.CtxInfof(ctx, "domain checkout: order=%s tenant=%d domains=%d", ord.OrderNo, tenantID, len(lines))
	}
	return co, code.CartSuccess
}

func contactStatusLabel(st string) string {
	switch st {
	case entity.ContactRegPending:
		return "「审核中」"
	case entity.ContactRegRejected:
		return "「未通过」"
	case entity.ContactRegApproved:
		return "「已通过」"
	}
	return "「未提交」"
}

// precheckTaken 结算前对注册行再查一次可注册性。上游查不了（网络等）就放过，以注册结果为准。
func precheckTaken(ctx context.Context, lines []preparedLine) []string {
	byReg := map[string][]string{}
	uni := map[string]string{}
	for _, ln := range lines {
		if ln.p.Action != entity.DomainActionRegister {
			continue
		}
		byReg[ln.row.Registrar] = append(byReg[ln.row.Registrar], ln.p.Name)
		uni[ln.p.Name] = ln.p.UnicodeName
	}
	var taken []string
	for reg, names := range byReg {
		r, ok := registrar(ctx, reg)
		if !ok {
			continue
		}
		res, err := r.P.Check(ctx, names)
		if err != nil {
			hlog.CtxWarnf(ctx, "domain checkout precheck: %s: %v", reg, err)
			continue
		}
		for _, x := range res {
			if !x.Available {
				taken = append(taken, uni[strings.ToLower(x.Name)])
				putCheckCache(ctx, strings.ToLower(x.Name), CheckRegistered, "已被注册")
			}
		}
	}
	return taken
}
