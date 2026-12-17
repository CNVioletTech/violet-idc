package domain_service

import (
	"context"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 定价口径（docs/domain-api.md「价格」一节同内容）：
//
//	售价 = 手填价（有就用） 否则 成本 + 加价规则（后缀自己的规则 → 默认规则），向上取整到分
//	首年注册价 = 特惠期内用特惠价，否则用注册售价
//	注册 N 年   = 首年注册价 + 续费价 × (N-1)
//	续费 N 年   = 续费价 × N
//	转入        = 转入价（含续费 1 年）
//	赎回        = 赎回价（一次的总价）

// suffixCols 读后缀表的列（numeric 一律转 text，金额全程字符串）。
const suffixCols = `id, suffix, registrar, enabled, is_test, cost_currency,
	cost_register::text AS cost_register, cost_renew::text AS cost_renew,
	cost_transfer::text AS cost_transfer, cost_redeem::text AS cost_redeem,
	markup_type, markup_value::text AS markup_value,
	price_register::text AS price_register, price_renew::text AS price_renew,
	price_transfer::text AS price_transfer, price_redeem::text AS price_redeem,
	promo_price::text AS promo_price, promo_start, promo_end,
	min_years, max_years, sort_order, synced_at, created_at, updated_at`

var (
	suffixCacheMu  sync.Mutex
	suffixCache    []entity.DomainSuffix
	suffixCacheAt  time.Time
	suffixCacheTTL = 15 * time.Second
)

func invalidateSuffixCache() {
	suffixCacheMu.Lock()
	suffixCache, suffixCacheAt = nil, time.Time{}
	suffixCacheMu.Unlock()
}

// loadSuffixes 全部后缀（含停售的），短缓存。表很小（几百行），整表读。
func loadSuffixes(ctx context.Context) []entity.DomainSuffix {
	suffixCacheMu.Lock()
	if suffixCache != nil && time.Since(suffixCacheAt) < suffixCacheTTL {
		out := suffixCache
		suffixCacheMu.Unlock()
		return out
	}
	suffixCacheMu.Unlock()
	if !dbReady() {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+suffixCols+` FROM domain_suffixes ORDER BY sort_order, suffix`)
	if err != nil {
		return nil
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainSuffix])
	if err != nil {
		return nil
	}
	suffixCacheMu.Lock()
	suffixCache, suffixCacheAt = list, time.Now()
	suffixCacheMu.Unlock()
	return list
}

// suffixIndex 后缀 → 行。onlyEnabled 只要在售的。
func suffixIndex(ctx context.Context, onlyEnabled bool) map[string]*entity.DomainSuffix {
	list := loadSuffixes(ctx)
	out := make(map[string]*entity.DomainSuffix, len(list))
	for i := range list {
		if onlyEnabled && !list[i].Enabled {
			continue
		}
		out[list[i].Suffix] = &list[i]
	}
	return out
}

func suffixSet(idx map[string]*entity.DomainSuffix) map[string]bool {
	out := make(map[string]bool, len(idx))
	for k := range idx {
		out[k] = true
	}
	return out
}

// Prices 一个后缀的售价。
type Prices struct {
	Register         string `json:"register"`          // 首年注册价（特惠期内是特惠价）
	RegisterOriginal string `json:"register_original"` // 不含特惠的首年价
	Renew            string `json:"renew"`             // 续费价/年
	Transfer         string `json:"transfer"`          // 转入价（含续费 1 年）
	Redeem           string `json:"redeem"`            // 赎回价
	PromoActive      bool   `json:"promo_active"`
	PromoEndsAt      string `json:"promo_ends_at,omitempty"` // 特惠截止（2006-01-02 15:04:05）
	Currency         string `json:"currency"`
}

// markupOf 后缀实际生效的加价规则。
func markupOf(row *entity.DomainSuffix, def Markup) Markup {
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

// computePrices 算一个后缀在 now 时刻的售价。
func computePrices(row *entity.DomainSuffix, def Markup, now time.Time) Prices {
	m := markupOf(row, def)
	p := Prices{
		Register: pick(row.PriceRegister, row.CostRegister, m),
		Renew:    pick(row.PriceRenew, row.CostRenew, m),
		Transfer: pick(row.PriceTransfer, row.CostTransfer, m),
		Redeem:   pick(row.PriceRedeem, row.CostRedeem, m),
		Currency: "CNY",
	}
	p.RegisterOriginal = p.Register
	if promoActive(row, now) {
		p.Register = money.Normalize(*row.PromoPrice)
		p.PromoActive = true
		if end := time.Time(row.PromoEnd); !end.IsZero() {
			p.PromoEndsAt = end.Format("2006-01-02 15:04:05")
		}
	}
	return p
}

func promoActive(row *entity.DomainSuffix, now time.Time) bool {
	if row.PromoPrice == nil || strings.TrimSpace(*row.PromoPrice) == "" {
		return false
	}
	if st := time.Time(row.PromoStart); !st.IsZero() && now.Before(st) {
		return false
	}
	if end := time.Time(row.PromoEnd); !end.IsZero() && !now.Before(end) {
		return false
	}
	return true
}

// AmountFor 某个动作的应付金额。
func AmountFor(p Prices, action string, years int) string {
	switch action {
	case entity.DomainActionRegister:
		if years < 1 {
			years = 1
		}
		return money.Format(money.Parse(p.Register).Add(money.Parse(p.Renew).Mul(decimal.NewFromInt(int64(years - 1)))))
	case entity.DomainActionRenew:
		if years < 1 {
			years = 1
		}
		return money.Format(money.Parse(p.Renew).Mul(decimal.NewFromInt(int64(years))))
	case entity.DomainActionTransfer:
		return money.Normalize(p.Transfer)
	case entity.DomainActionRedeem:
		return money.Normalize(p.Redeem)
	}
	return "0.00"
}

// priced 一个后缀在当前设置下的售价（调用方已读过设置时传进来，避免重复查库）。
func priced(row *entity.DomainSuffix, s Settings) Prices {
	return computePrices(row, s.DefaultMarkup, time.Now())
}

// yearsRange 后缀年限范围与注册商年限范围的交集。
func yearsRange(row *entity.DomainSuffix, r *Registrar) (int, int) {
	min, max := 1, 10
	if r != nil {
		min, max = r.Info.Years()
	}
	if row != nil {
		if row.MinYears > min {
			min = row.MinYears
		}
		if row.MaxYears > 0 && row.MaxYears < max {
			max = row.MaxYears
		}
	}
	if min > max {
		min = max
	}
	return min, max
}

// sellable 后缀能不能卖：在售、注册商已启用、售价为正。
func sellable(ctx context.Context, row *entity.DomainSuffix, p Prices, action string) bool {
	if row == nil || !row.Enabled {
		return false
	}
	if _, ok := registrar(ctx, row.Registrar); !ok {
		return false
	}
	return money.IsPositive(AmountFor(p, action, 1))
}
