package mail_service

import (
	"context"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 定价口径（docs/mail-api.md「价格」一节同内容）。三个价都是**每用户每年**：
//
//	售价       = 手填价（有就用） 否则 成本 + 加价规则（版本自己的规则 → 默认规则），向上取整到分
//	新购       = 用户数 × (首年价 + 续费价 × (年数 − 1))
//	续费       = 用户数 × 续费价 × 年数
//	加用户     = 新增用户数 × 每用户单价 × 剩余天数 / 365
//	升级版本   = 用户数 × (新版本每用户单价 − 原版本每用户单价) × 剩余天数 / 365
//	折算的结果向上取整到分；剩余天数不足一天按一天算。

const editionCols = `id, provider, edition, title, description, enabled, cost_currency,
	cost_first_year::text AS cost_first_year, cost_renew::text AS cost_renew, cost_per_user::text AS cost_per_user,
	markup_type, markup_value::text AS markup_value,
	price_first_year::text AS price_first_year, price_renew::text AS price_renew, price_per_user::text AS price_per_user,
	min_users, max_users, sort_order, synced_at, created_at, updated_at`

var (
	editionCacheMu  sync.Mutex
	editionCache    []entity.MailEdition
	editionCacheAt  time.Time
	editionCacheTTL = 15 * time.Second
)

func invalidateEditionCache() {
	editionCacheMu.Lock()
	editionCache, editionCacheAt = nil, time.Time{}
	editionCacheMu.Unlock()
}

// loadEditions 全部版本行（含停售），短缓存。表很小，整表读。
func loadEditions(ctx context.Context) []entity.MailEdition {
	editionCacheMu.Lock()
	if editionCache != nil && time.Since(editionCacheAt) < editionCacheTTL {
		out := editionCache
		editionCacheMu.Unlock()
		return out
	}
	editionCacheMu.Unlock()
	if !dbReady() {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+editionCols+` FROM mail_editions ORDER BY sort_order, provider, id`)
	if err != nil {
		return nil
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailEdition])
	if err != nil {
		return nil
	}
	editionCacheMu.Lock()
	editionCache, editionCacheAt = list, time.Now()
	editionCacheMu.Unlock()
	return list
}

func editionByID(ctx context.Context, id int64) (*entity.MailEdition, bool) {
	for _, e := range loadEditions(ctx) {
		if e.Id == id {
			e := e
			return &e, true
		}
	}
	return nil, false
}

func editionByCode(ctx context.Context, providerName, editionCode string) (*entity.MailEdition, bool) {
	for _, e := range loadEditions(ctx) {
		if e.Provider == providerName && e.Edition == editionCode {
			e := e
			return &e, true
		}
	}
	return nil, false
}

// Prices 一个版本的售价（每用户每年）。
type Prices struct {
	FirstYear string `json:"first_year"` // 首年价
	Renew     string `json:"renew"`      // 续费价（第 2 年起与续费）
	PerUser   string `json:"per_user"`   // 每用户单价（加用户、升级按剩余时间折算用）
	Currency  string `json:"currency"`
}

func markupOf(row *entity.MailEdition, def Markup) Markup {
	if t := strings.TrimSpace(row.MarkupType); t == "percent" || t == "fixed" {
		return Markup{Type: t, Value: row.MarkupValue}
	}
	return def
}

// applyMarkup 成本 + 加价，向上取整到分。
func applyMarkup(cost string, m Markup) string {
	c := money.Parse(cost)
	v := money.Parse(m.Value)
	var p decimal.Decimal
	switch m.Type {
	case "percent":
		p = c.Mul(decimal.NewFromInt(100).Add(v)).Div(decimal.NewFromInt(100))
	case "fixed":
		p = c.Add(v)
	default:
		p = c
	}
	if p.IsNegative() {
		p = decimal.Zero
	}
	return money.Format(p.RoundCeil(2))
}

func pick(override *string, cost string, m Markup) string {
	if override != nil && strings.TrimSpace(*override) != "" {
		return money.Normalize(*override)
	}
	return applyMarkup(cost, m)
}

// computePrices 一个版本在给定默认规则下的售价。每用户单价没有成本也没手填时，同续费价。
func computePrices(row *entity.MailEdition, def Markup) Prices {
	m := markupOf(row, def)
	p := Prices{
		FirstYear: pick(row.PriceFirstYear, row.CostFirstYear, m),
		Renew:     pick(row.PriceRenew, row.CostRenew, m),
		Currency:  "CNY",
	}
	if (row.PricePerUser != nil && strings.TrimSpace(*row.PricePerUser) != "") || money.IsPositive(row.CostPerUser) {
		p.PerUser = pick(row.PricePerUser, row.CostPerUser, m)
	} else {
		p.PerUser = p.Renew
	}
	return p
}

func priced(row *entity.MailEdition, s Settings) Prices { return computePrices(row, s.DefaultMarkup) }

func mul(unit string, n int) decimal.Decimal {
	return money.Parse(unit).Mul(decimal.NewFromInt(int64(n)))
}

// CreateAmount 新购金额：用户数 × (首年价 + 续费价 × (年数 − 1))。
func CreateAmount(p Prices, users, years int) string {
	if users < 1 || years < 1 {
		return "0.00"
	}
	perUser := money.Parse(p.FirstYear).Add(mul(p.Renew, years-1))
	return money.Format(perUser.Mul(decimal.NewFromInt(int64(users))).RoundCeil(2))
}

// RenewAmount 续费金额：用户数 × 续费价 × 年数。
func RenewAmount(p Prices, users, years int) string {
	if users < 1 || years < 1 {
		return "0.00"
	}
	return money.Format(mul(p.Renew, users*years).RoundCeil(2))
}

// ProrateAmount 按剩余天数折算：单价 × 数量 × 天数 / 365，向上取整到分。
func ProrateAmount(unit string, qty, days int) string {
	if qty <= 0 || days <= 0 {
		return "0.00"
	}
	v := mul(unit, qty).Mul(decimal.NewFromInt(int64(days))).Div(decimal.NewFromInt(365))
	if v.IsNegative() {
		return "0.00"
	}
	return money.Format(v.RoundCeil(2))
}

// remainingDays 距到期还有几天（不足一天算一天；已过期回 0）。
func remainingDays(exp, now time.Time) int {
	if exp.IsZero() || !exp.After(now) {
		return 0
	}
	h := exp.Sub(now).Hours()
	d := int(h / 24)
	if float64(d)*24 < h {
		d++
	}
	return d
}

// limits 一个版本的用户数与年限范围：后台设置、服务商声明、版本声明、后台版本行四者取交集。
func limits(row *entity.MailEdition, p *Provider, s Settings) (minUsers, maxUsers, minYears, maxYears int) {
	minUsers, maxUsers = s.MinUsers, s.MaxUsers
	minYears, maxYears = 1, s.MaxYears
	if p != nil {
		if p.Info.MinUsers > minUsers {
			minUsers = p.Info.MinUsers
		}
		if p.Info.MaxUsers > 0 && p.Info.MaxUsers < maxUsers {
			maxUsers = p.Info.MaxUsers
		}
		if ed, ok := p.Info.Edition(row.Edition); ok {
			if ed.MinUsers > minUsers {
				minUsers = ed.MinUsers
			}
			if ed.MaxUsers > 0 && ed.MaxUsers < maxUsers {
				maxUsers = ed.MaxUsers
			}
		}
		pMin, pMax := p.Info.Years()
		if pMin > minYears {
			minYears = pMin
		}
		if pMax < maxYears {
			maxYears = pMax
		}
	}
	if row != nil {
		if row.MinUsers > minUsers {
			minUsers = row.MinUsers
		}
		if row.MaxUsers > 0 && row.MaxUsers < maxUsers {
			maxUsers = row.MaxUsers
		}
	}
	if minUsers < 1 {
		minUsers = 1
	}
	if maxUsers < minUsers {
		maxUsers = minUsers
	}
	if minYears > maxYears {
		minYears = maxYears
	}
	return
}

// editionMeta 插件对这个版本的声明（标题、说明、规格、可升级到哪些）。
func editionMeta(p *Provider, code string) plugin.MailEdition {
	if p != nil {
		if ed, ok := p.Info.Edition(code); ok {
			return ed
		}
	}
	return plugin.MailEdition{Code: code, Title: code}
}

func editionTitle(row *entity.MailEdition, p *Provider) string {
	if strings.TrimSpace(row.Title) != "" {
		return row.Title
	}
	return nonEmpty(editionMeta(p, row.Edition).Title, row.Edition)
}

func editionDescription(row *entity.MailEdition, p *Provider) string {
	if strings.TrimSpace(row.Description) != "" {
		return row.Description
	}
	return editionMeta(p, row.Edition).Description
}

// sellable 版本能不能卖：在售、服务商可用、首年价与续费价为正。
func sellable(row *entity.MailEdition, p Prices, prov *Provider) bool {
	if row == nil || !row.Enabled || prov == nil {
		return false
	}
	return money.IsPositive(p.FirstYear) && money.IsPositive(p.Renew)
}

// usableProvider 一个服务商现在能不能卖（已启用；生产环境的测试插件不算）。
func usableProvider(ctx context.Context, name string) (*Provider, bool) {
	p, ok := provider(ctx, name)
	if !ok {
		return nil, false
	}
	if p.Info.TestOnly && isProduction() && !testAllowedInProd(name) {
		return nil, false
	}
	return p, true
}
