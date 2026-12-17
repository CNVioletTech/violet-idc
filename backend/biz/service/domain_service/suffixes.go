package domain_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// PublicSuffix 客户端/访客看到的一个后缀。
type PublicSuffix struct {
	Suffix   string `json:"suffix"`
	Prices   Prices `json:"prices"`
	MinYears int    `json:"min_years"`
	MaxYears int    `json:"max_years"`
	IsTest   bool   `json:"is_test,omitempty"`
	Transfer bool   `json:"transfer"` // 支持转入
}

// PublicSuffixes 在售后缀与价格（访客可看）。测试后缀只在非生产环境、且 includeTest 时返回。
func PublicSuffixes(ctx context.Context, includeTest bool) []PublicSuffix {
	s := LoadSettings(ctx)
	out := []PublicSuffix{}
	for _, row := range loadSuffixes(ctx) {
		row := row
		if !row.Enabled || (row.IsTest && (!includeTest || isProduction())) {
			continue
		}
		r, ok := registrar(ctx, row.Registrar)
		if !ok {
			continue
		}
		p := priced(&row, s)
		if !money.IsPositive(p.Register) {
			continue
		}
		min, max := yearsRange(&row, r)
		out = append(out, PublicSuffix{Suffix: row.Suffix, Prices: p, MinYears: min, MaxYears: max, IsTest: row.IsTest,
			Transfer: featuresOf(ctx, r).Transfer && money.IsPositive(p.Transfer)})
	}
	return out
}

// AdminSuffix 管理端后缀行：成本、规则、手填价、算出来的售价。
type AdminSuffix struct {
	entity.DomainSuffix
	RegistrarTitle string `json:"registrar_title"`
	RegistrarReady bool   `json:"registrar_ready"` // 注册商插件已启用
	Effective      Markup `json:"effective_markup"`
	Prices         Prices `json:"prices"`
	// BelowCost 售价低于成本（手填价或特惠价填低了）——后台标红提醒，不拦截。
	BelowCost []string `json:"below_cost"`
}

// AdminListSuffixes 全部后缀。
func AdminListSuffixes(ctx context.Context, registrarName, keyword string, enabled *bool) []AdminSuffix {
	s := LoadSettings(ctx)
	out := []AdminSuffix{}
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	for _, row := range loadSuffixes(ctx) {
		row := row
		if registrarName != "" && row.Registrar != registrarName {
			continue
		}
		if keyword != "" && !strings.Contains(row.Suffix, keyword) {
			continue
		}
		if enabled != nil && row.Enabled != *enabled {
			continue
		}
		_, ready := registrar(ctx, row.Registrar)
		p := priced(&row, s)
		a := AdminSuffix{DomainSuffix: row, RegistrarTitle: registrarTitle(row.Registrar), RegistrarReady: ready,
			Effective: markupOf(&row, s.DefaultMarkup), Prices: p, BelowCost: []string{}}
		for _, pair := range [][3]string{
			{"register", p.Register, row.CostRegister}, {"renew", p.Renew, row.CostRenew},
			{"transfer", p.Transfer, row.CostTransfer}, {"redeem", p.Redeem, row.CostRedeem},
		} {
			if money.IsPositive(pair[2]) && money.Cmp(pair[1], pair[2]) < 0 {
				a.BelowCost = append(a.BelowCost, pair[0])
			}
		}
		out = append(out, a)
	}
	return out
}

// SyncResult 同步结果。
type SyncResult struct {
	Registrar string   `json:"registrar"`
	Created   []string `json:"created"`
	Updated   []string `json:"updated"`
	Skipped   []string `json:"skipped"` // 后缀已归属其它注册商，没动
}

// SyncPrices 从注册商同步成本价。新后缀默认停售（enableNew 时直接上架），
// 已归属别的注册商的后缀不动（一个后缀只从一个上游买）。
func SyncPrices(ctx context.Context, registrarName string, enableNew bool) (*SyncResult, *Err) {
	r, ok := registrar(ctx, registrarName)
	if !ok {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	list, err := r.P.Prices(ctx)
	if err != nil {
		return nil, failf(code.DomainSyncFailed, "%v", err)
	}
	testSet := map[string]bool{}
	for _, t := range r.Info.TestSuffixes {
		if s, err := NormalizeSuffix(t); err == nil {
			testSet[s] = true
		}
	}
	existing := suffixIndex(ctx, false)
	res := &SyncResult{Registrar: registrarName, Created: []string{}, Updated: []string{}, Skipped: []string{}}
	for _, p := range list {
		sfx, err := NormalizeSuffix(p.Suffix)
		if err != nil {
			hlog.CtxWarnf(ctx, "domain sync: %s 返回了非法后缀 %q，跳过", registrarName, p.Suffix)
			continue
		}
		costs := [4]string{}
		cur := currency.Normalize(p.Currency)
		bad := false
		for i, v := range []string{p.Register, p.Renew, p.Transfer, p.Redeem} {
			v = strings.TrimSpace(v)
			if v == "" {
				v = "0"
			}
			d, err := money.ParseStrict(v)
			if err != nil || d.IsNegative() {
				bad = true
				break
			}
			if !currency.IsBase(cur) && d.IsPositive() {
				cny, _, err := currency.ToBase(ctx, globals.DB.Pool, v, cur)
				if err != nil {
					return nil, failf(code.DomainSyncFailed, "币种 %s 没有可用汇率，请先在「币种与汇率」里补上", cur)
				}
				v = cny
			}
			costs[i] = money.Normalize(v)
		}
		if bad {
			hlog.CtxWarnf(ctx, "domain sync: %s 的 %s 价格不合法，跳过", registrarName, sfx)
			continue
		}
		min, max := p.MinYears, p.MaxYears
		if min <= 0 {
			min = 1
		}
		if max <= 0 || max > 10 {
			max = 10
		}
		if row, has := existing[sfx]; has {
			if row.Registrar != registrarName {
				res.Skipped = append(res.Skipped, sfx)
				continue
			}
			if _, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_suffixes SET cost_currency = $2,
				cost_register = $3, cost_renew = $4, cost_transfer = $5, cost_redeem = $6,
				min_years = $7, max_years = $8, is_test = $9, synced_at = NOW(), updated_at = NOW() WHERE id = $1`,
				row.Id, cur, costs[0], costs[1], costs[2], costs[3], min, max, testSet[sfx]); err != nil {
				return nil, failf(code.DomainSyncFailed, "%v", err)
			}
			res.Updated = append(res.Updated, sfx)
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO domain_suffixes
			(suffix, registrar, enabled, is_test, cost_currency, cost_register, cost_renew, cost_transfer, cost_redeem,
			 min_years, max_years, synced_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NOW(), NOW(), NOW())
			ON CONFLICT (suffix) DO NOTHING`,
			sfx, registrarName, enableNew, testSet[sfx], cur, costs[0], costs[1], costs[2], costs[3], min, max); err != nil {
			return nil, failf(code.DomainSyncFailed, "%v", err)
		}
		res.Created = append(res.Created, sfx)
	}
	invalidateSuffixCache()
	return res, nil
}

// SuffixPatch 后台改一个后缀。字段为 nil 表示不改；价格字段给空串表示清空手填价（回到按成本加价）。
type SuffixPatch struct {
	Registrar     *string `json:"registrar"`
	Enabled       *bool   `json:"enabled"`
	MarkupType    *string `json:"markup_type"` // "" = 用默认规则
	MarkupValue   *string `json:"markup_value"`
	PriceRegister *string `json:"price_register"`
	PriceRenew    *string `json:"price_renew"`
	PriceTransfer *string `json:"price_transfer"`
	PriceRedeem   *string `json:"price_redeem"`
	PromoPrice    *string `json:"promo_price"`
	PromoStart    *string `json:"promo_start"` // 2006-01-02 15:04:05，空串清空
	PromoEnd      *string `json:"promo_end"`
	MinYears      *int    `json:"min_years"`
	MaxYears      *int    `json:"max_years"`
	SortOrder     *int    `json:"sort_order"`
}

func parseOptPrice(v *string) (any, bool) {
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil, true
	}
	d, err := money.ParseStrict(s)
	if err != nil || d.IsNegative() {
		return nil, false
	}
	return money.Format(d), true
}

func parseOptTime(v *string) (any, bool) {
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil, true
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return nil, false
}

// UpdateSuffix 改一个后缀（手填价、特惠、加价规则、上下架、归属注册商）。
// 返回的 warnings 是保存成功但值得提醒的事（如特惠没设截止时间）。
func UpdateSuffix(ctx context.Context, id int64, p SuffixPatch) ([]string, *Err) {
	w, e := updateSuffix(ctx, id, p)
	if w == nil {
		w = []string{}
	}
	return w, e
}

func updateSuffix(ctx context.Context, id int64, p SuffixPatch) ([]string, *Err) {
	sets := []string{}
	args := []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if p.Registrar != nil {
		name := strings.TrimSpace(*p.Registrar)
		if name == "" {
			return nil, failf(code.DomainInvalidRequest, "注册商不能为空")
		}
		add("registrar", name)
	}
	if p.Enabled != nil {
		add("enabled", *p.Enabled)
	}
	if p.MarkupType != nil || p.MarkupValue != nil {
		m := Markup{}
		if p.MarkupType != nil {
			m.Type = strings.TrimSpace(*p.MarkupType)
		}
		if p.MarkupValue != nil {
			m.Value = strings.TrimSpace(*p.MarkupValue)
		}
		if m.Type == "" {
			m.Value = "0"
		}
		if !validMarkup(m, true) {
			return nil, failf(code.DomainPriceInvalid, "加价规则不合法")
		}
		add("markup_type", m.Type)
		add("markup_value", money.Normalize(m.Value))
	}
	for _, f := range []struct {
		col string
		v   *string
	}{{"price_register", p.PriceRegister}, {"price_renew", p.PriceRenew}, {"price_transfer", p.PriceTransfer},
		{"price_redeem", p.PriceRedeem}, {"promo_price", p.PromoPrice}} {
		if f.v == nil {
			continue
		}
		v, good := parseOptPrice(f.v)
		if !good {
			return nil, failf(code.DomainPriceInvalid, "%s 不是合法金额", f.col)
		}
		add(f.col, v)
	}
	for _, f := range []struct {
		col string
		v   *string
	}{{"promo_start", p.PromoStart}, {"promo_end", p.PromoEnd}} {
		if f.v == nil {
			continue
		}
		v, good := parseOptTime(f.v)
		if !good {
			return nil, failf(code.DomainInvalidRequest, "%s 时间格式应为 2006-01-02 15:04:05", f.col)
		}
		add(f.col, v)
	}
	if p.MinYears != nil || p.MaxYears != nil {
		min, max := 1, 10
		if p.MinYears != nil {
			min = *p.MinYears
		}
		if p.MaxYears != nil {
			max = *p.MaxYears
		}
		if min < 1 || max > 10 || min > max {
			return nil, failf(code.DomainInvalidYears, "年限范围应在 1–10 之间")
		}
		if p.MinYears != nil {
			add("min_years", min)
		}
		if p.MaxYears != nil {
			add("max_years", max)
		}
	}
	if p.SortOrder != nil {
		add("sort_order", *p.SortOrder)
	}
	if len(sets) == 0 {
		return nil, nil
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_suffixes SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $1`, args...)
	if err != nil {
		return nil, failf(code.DomainSaveFailed, "%v", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, fail(code.DomainSuffixNotFound)
	}
	// 特惠价必须带截止时间：没有截止的特惠等于把首年价永久改了，运营多半不是这个意思
	var promo *string
	var end *time.Time
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT promo_price::text, promo_end FROM domain_suffixes WHERE id = $1`, id).Scan(&promo, &end)
	invalidateSuffixCache()
	if promo != nil && end == nil {
		return []string{"特惠价没有设置截止时间，会一直生效"}, nil
	}
	return nil, nil
}

// CreateSuffix 手工加一个后缀（上游价格接口没给、或想先录价再同步时用）。
func CreateSuffix(ctx context.Context, suffix, registrarName string) (int64, *Err) {
	sfx, err := NormalizeSuffix(suffix)
	if err != nil {
		return 0, fail(code.DomainSuffixUnsupported)
	}
	if strings.TrimSpace(registrarName) == "" {
		return 0, failf(code.DomainInvalidRequest, "注册商不能为空")
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO domain_suffixes (suffix, registrar, created_at, updated_at)
		VALUES ($1, $2, NOW(), NOW()) ON CONFLICT (suffix) DO NOTHING RETURNING id`, sfx, registrarName).Scan(&id); err != nil {
		return 0, failf(code.DomainSaveFailed, "后缀 %s 已存在", sfx)
	}
	invalidateSuffixCache()
	return id, nil
}

// BatchSetSuffixEnabled 批量上下架。
func BatchSetSuffixEnabled(ctx context.Context, ids []int64, enabled bool) (int64, *Err) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_suffixes SET enabled = $2, updated_at = NOW() WHERE id = ANY($1)`, ids, enabled)
	if err != nil {
		return 0, failf(code.DomainSaveFailed, "%v", err)
	}
	invalidateSuffixCache()
	return tag.RowsAffected(), nil
}

// DeleteSuffix 删一个后缀（已有域名用着也能删：只影响新购，续费按域名自己的后缀找不到时会提示停售）。
func DeleteSuffix(ctx context.Context, id int64) *Err {
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM domain_suffixes WHERE id = $1`, id)
	if err != nil {
		return failf(code.DomainSaveFailed, "%v", err)
	}
	if tag.RowsAffected() == 0 {
		return fail(code.DomainSuffixNotFound)
	}
	invalidateSuffixCache()
	return nil
}
