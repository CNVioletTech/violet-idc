package mail_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// EditionRef 一个可以升级到的版本。
type EditionRef struct {
	Id    int64  `json:"id"`
	Title string `json:"title"`
}

// PublicEdition 客户端 / 访客看到的一个版本。
type PublicEdition struct {
	Id          int64             `json:"id"`
	Provider    string            `json:"provider"`
	Edition     string            `json:"edition"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Specs       []plugin.MailSpec `json:"specs"`
	Prices      Prices            `json:"prices"`
	MinUsers    int               `json:"min_users"`
	MaxUsers    int               `json:"max_users"`
	MinYears    int               `json:"min_years"`
	MaxYears    int               `json:"max_years"`
	UpgradeTo   []EditionRef      `json:"upgrade_to"`
	Features    Features          `json:"features"`
	IsTest      bool              `json:"is_test,omitempty"` // 测试用服务商（mail_mock）的版本
}

// PurchaseNotice 下单页要展示的购买须知。
type PurchaseNotice struct {
	// NoRefund 开通后不退款（恒为 true，前端据此在下单页、结算页显示提示并要求勾选确认）
	NoRefund bool   `json:"no_refund"`
	Text     string `json:"text"`
	// DomainLater 可以先买、之后再绑定域名
	DomainLater bool `json:"domain_later"`
}

func purchaseNotice(s Settings) PurchaseNotice {
	return PurchaseNotice{NoRefund: true, Text: s.NoRefundNotice, DomainLater: true}
}

// upgradeTargets 这个版本能升级到的在售版本（同一服务商、插件声明了 UpgradeTo、后台在售且有价）。
func upgradeTargets(ctx context.Context, row *entity.MailEdition, p *Provider, s Settings) []EditionRef {
	out := []EditionRef{}
	if p == nil || !plugin.MailSupports(ctx, p.P, "upgrade_edition") {
		return out
	}
	for _, codeTo := range editionMeta(p, row.Edition).UpgradeTo {
		t, ok := editionByCode(ctx, row.Provider, codeTo)
		if !ok || !sellable(t, priced(t, s), p) {
			continue
		}
		out = append(out, EditionRef{Id: t.Id, Title: editionTitle(t, p)})
	}
	return out
}

func publicEdition(ctx context.Context, row *entity.MailEdition, p *Provider, s Settings) PublicEdition {
	meta := editionMeta(p, row.Edition)
	minU, maxU, minY, maxY := limits(row, p, s)
	specs := meta.Specs
	if specs == nil {
		specs = []plugin.MailSpec{}
	}
	return PublicEdition{Id: row.Id, Provider: row.Provider, Edition: row.Edition, Title: editionTitle(row, p),
		Description: editionDescription(row, p), Specs: specs, Prices: priced(row, s),
		MinUsers: minU, MaxUsers: maxU, MinYears: minY, MaxYears: maxY,
		UpgradeTo: upgradeTargets(ctx, row, p, s), Features: featuresOf(ctx, p), IsTest: p != nil && p.Info.TestOnly}
}

// EditionsResp 在售版本列表 + 购买须知。
type EditionsResp struct {
	List   []PublicEdition `json:"list"`
	Notice PurchaseNotice  `json:"notice"`
}

// PublicEditions 在售版本与价格（访客可看）。生产环境不返回测试服务商的版本。
func PublicEditions(ctx context.Context) EditionsResp {
	s := LoadSettings(ctx)
	out := EditionsResp{List: []PublicEdition{}, Notice: purchaseNotice(s)}
	for _, row := range loadEditions(ctx) {
		row := row
		p, ok := usableProvider(ctx, row.Provider)
		if !ok || !sellable(&row, priced(&row, s), p) {
			continue
		}
		out.List = append(out.List, publicEdition(ctx, &row, p, s))
	}
	return out
}

// Quote 报价结果。
type Quote struct {
	Action    string `json:"action"` // create / renew / add_users / upgrade
	Amount    string `json:"amount"`
	UnitPrice string `json:"unit_price"` // 用到的每用户每年单价（升级时是两版本差价）
	Users     int    `json:"users"`
	AddUsers  int    `json:"add_users,omitempty"`
	Years     int    `json:"years,omitempty"`
	Days      int    `json:"days,omitempty"` // 按剩余时间折算的天数
	// Formula 算式说明（给客户看，如「5 用户 × (首年 120.00 + 续费 150.00 × 1)」）
	Formula string `json:"formula"`
	Prices  Prices `json:"prices"`
}

// QuoteCreate 新购报价（访客可调）。
func QuoteCreate(ctx context.Context, editionID int64, users, years int) (*Quote, *Err) {
	row, p, pr, e := sellableEdition(ctx, editionID)
	if e != nil {
		return nil, e
	}
	s := LoadSettings(ctx)
	if users, years, e = checkUsersYears(row, p, s, users, years); e != nil {
		return nil, e
	}
	q := &Quote{Action: entity.MailActionCreate, Amount: CreateAmount(pr, users, years), UnitPrice: pr.FirstYear,
		Users: users, Years: years, Prices: pr}
	q.Formula = itoa(users) + " 用户 × 首年 " + pr.FirstYear
	if years > 1 {
		q.Formula = itoa(users) + " 用户 × (首年 " + pr.FirstYear + " + 续费 " + pr.Renew + " × " + itoa(years-1) + ")"
	}
	return q, nil
}

// sellableEdition 取一个在售版本与它的服务商、售价。
func sellableEdition(ctx context.Context, editionID int64) (*entity.MailEdition, *Provider, Prices, *Err) {
	row, ok := editionByID(ctx, editionID)
	if !ok {
		return nil, nil, Prices{}, fail(code.MailEditionNotFound)
	}
	p, pok := usableProvider(ctx, row.Provider)
	if !pok || !row.Enabled {
		return row, nil, Prices{}, failf(code.MailEditionNotFound, "「%s」暂停销售", nonEmpty(row.Title, row.Edition))
	}
	pr := priced(row, LoadSettings(ctx))
	if !sellable(row, pr, p) {
		return row, p, pr, failf(code.MailPriceUnavailable, "「%s」暂未定价", editionTitle(row, p))
	}
	return row, p, pr, nil
}

// checkUsersYears 用户数与年限是否在范围内（0 = 取最小值）。
func checkUsersYears(row *entity.MailEdition, p *Provider, s Settings, users, years int) (int, int, *Err) {
	minU, maxU, minY, maxY := limits(row, p, s)
	if users == 0 {
		users = minU
	}
	if years == 0 {
		years = minY
	}
	if users < minU || users > maxU {
		return users, years, failf(code.MailInvalidUsers, "用户数应在 %d–%d 之间", minU, maxU)
	}
	if years < minY || years > maxY {
		return users, years, failf(code.MailInvalidYears, "可购买 %d–%d 年", minY, maxY)
	}
	return users, years, nil
}

// ---------------------------------------------------------------- 管理端

// AdminEdition 管理端版本行：成本、规则、手填价、算出来的售价。
type AdminEdition struct {
	entity.MailEdition
	ProviderTitle  string            `json:"provider_title"`
	ProviderReady  bool              `json:"provider_ready"`  // 服务商插件已启用
	DeclaredTitle  string            `json:"declared_title"`  // 插件声明的版本名
	Declared       bool              `json:"declared"`        // 插件现在还声明着这个版本
	EffectiveTitle string            `json:"effective_title"` // 实际展示名
	Specs          []plugin.MailSpec `json:"specs"`
	Effective      Markup            `json:"effective_markup"`
	Prices         Prices            `json:"prices"`
	MinUsersEff    int               `json:"effective_min_users"`
	MaxUsersEff    int               `json:"effective_max_users"`
	UpgradeTo      []EditionRef      `json:"upgrade_to"`
	// BelowCost 售价低于成本的项（first_year / renew / per_user），后台标红提醒，不拦截。
	BelowCost []string `json:"below_cost"`
}

// AdminListEditions 全部版本。
func AdminListEditions(ctx context.Context, providerName string, enabled *bool) []AdminEdition {
	s := LoadSettings(ctx)
	out := []AdminEdition{}
	for _, row := range loadEditions(ctx) {
		row := row
		if providerName != "" && row.Provider != providerName {
			continue
		}
		if enabled != nil && row.Enabled != *enabled {
			continue
		}
		p, ready := provider(ctx, row.Provider)
		pr := priced(&row, s)
		meta := editionMeta(p, row.Edition)
		declared := false
		if p != nil {
			_, declared = p.Info.Edition(row.Edition)
		}
		minU, maxU, _, _ := limits(&row, p, s)
		specs := meta.Specs
		if specs == nil {
			specs = []plugin.MailSpec{}
		}
		a := AdminEdition{MailEdition: row, ProviderTitle: providerTitle(row.Provider), ProviderReady: ready,
			DeclaredTitle: meta.Title, Declared: declared, EffectiveTitle: editionTitle(&row, p), Specs: specs,
			Effective: markupOf(&row, s.DefaultMarkup), Prices: pr, MinUsersEff: minU, MaxUsersEff: maxU,
			UpgradeTo: upgradeTargets(ctx, &row, p, s), BelowCost: []string{}}
		for _, pair := range [][3]string{{"first_year", pr.FirstYear, row.CostFirstYear}, {"renew", pr.Renew, row.CostRenew},
			{"per_user", pr.PerUser, nonEmpty(zeroToEmpty(row.CostPerUser), row.CostRenew)}} {
			if money.IsPositive(pair[2]) && money.Cmp(pair[1], pair[2]) < 0 {
				a.BelowCost = append(a.BelowCost, pair[0])
			}
		}
		out = append(out, a)
	}
	return out
}

func zeroToEmpty(s string) string {
	if !money.IsPositive(s) {
		return ""
	}
	return s
}

// SyncResult 同步结果。
type SyncResult struct {
	Provider string   `json:"provider"`
	Created  []string `json:"created"`
	Updated  []string `json:"updated"`
	// Missing 后台有、插件已经不声明的版本（不删，标出来给管理员决定下架）
	Missing []string `json:"missing"`
}

// SyncEditions 从服务商同步版本与成本价。新版本默认停售（enableNew 时直接上架）。
func SyncEditions(ctx context.Context, providerName string, enableNew bool) (*SyncResult, *Err) {
	p, ok := provider(ctx, providerName)
	if !ok {
		return nil, fail(code.MailProviderNotFound)
	}
	list, err := p.P.Prices(ctx)
	if err != nil {
		return nil, failf(code.MailSyncFailed, "%v", err)
	}
	prices := map[string]plugin.MailEditionPrice{}
	for _, x := range list {
		prices[x.Edition] = x
	}
	res := &SyncResult{Provider: providerName, Created: []string{}, Updated: []string{}, Missing: []string{}}
	declared := map[string]bool{}
	for i, ed := range p.Info.Editions {
		if strings.TrimSpace(ed.Code) == "" {
			continue
		}
		declared[ed.Code] = true
		pr := prices[ed.Code]
		cur := currency.Normalize(pr.Currency)
		costs := [3]string{}
		bad := false
		for j, v := range []string{pr.FirstYear, pr.Renew, pr.PerUser} {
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
					return nil, failf(code.MailSyncFailed, "币种 %s 没有可用汇率，请先在「币种与汇率」里补上", cur)
				}
				v = cny
			}
			costs[j] = money.Normalize(v)
		}
		if bad {
			hlog.CtxWarnf(ctx, "mail sync: %s 的 %s 价格不合法，跳过", providerName, ed.Code)
			continue
		}
		if row, has := editionByCode(ctx, providerName, ed.Code); has {
			if _, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_editions SET cost_currency = $2, cost_first_year = $3,
				cost_renew = $4, cost_per_user = $5, synced_at = NOW(), updated_at = NOW() WHERE id = $1`,
				row.Id, cur, costs[0], costs[1], costs[2]); err != nil {
				return nil, failf(code.MailSyncFailed, "%v", err)
			}
			res.Updated = append(res.Updated, ed.Code)
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO mail_editions (provider, edition, enabled, cost_currency,
			cost_first_year, cost_renew, cost_per_user, sort_order, synced_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW(), NOW()) ON CONFLICT (provider, edition) DO NOTHING`,
			providerName, ed.Code, enableNew, cur, costs[0], costs[1], costs[2], (i+1)*10); err != nil {
			return nil, failf(code.MailSyncFailed, "%v", err)
		}
		res.Created = append(res.Created, ed.Code)
	}
	invalidateEditionCache()
	for _, row := range loadEditions(ctx) {
		if row.Provider == providerName && !declared[row.Edition] {
			res.Missing = append(res.Missing, row.Edition)
		}
	}
	return res, nil
}

// EditionPatch 后台改一个版本。字段为 nil 表示不改；价格字段给空串表示清空手填价（回到按成本加价）。
type EditionPatch struct {
	Enabled        *bool   `json:"enabled"`
	Title          *string `json:"title"`       // "" = 用插件声明的
	Description    *string `json:"description"` // "" = 用插件声明的
	MarkupType     *string `json:"markup_type"` // "" = 用默认规则
	MarkupValue    *string `json:"markup_value"`
	PriceFirstYear *string `json:"price_first_year"`
	PriceRenew     *string `json:"price_renew"`
	PricePerUser   *string `json:"price_per_user"`
	MinUsers       *int    `json:"min_users"` // 0 = 按设置与插件
	MaxUsers       *int    `json:"max_users"`
	SortOrder      *int    `json:"sort_order"`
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

// UpdateEdition 改一个版本（展示名、上下架、加价规则、手填价、用户数范围、排序）。
func UpdateEdition(ctx context.Context, id int64, p EditionPatch) *Err {
	sets := []string{}
	args := []any{id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if p.Enabled != nil {
		add("enabled", *p.Enabled)
	}
	if p.Title != nil {
		t := strings.TrimSpace(*p.Title)
		if len([]rune(t)) > 64 {
			return failf(code.MailInvalidRequest, "版本名最多 64 字")
		}
		add("title", t)
	}
	if p.Description != nil {
		t := strings.TrimSpace(*p.Description)
		if len([]rune(t)) > 500 {
			return failf(code.MailInvalidRequest, "说明最多 500 字")
		}
		add("description", t)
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
			return failf(code.MailPriceInvalid, "加价规则不合法")
		}
		add("markup_type", m.Type)
		add("markup_value", money.Normalize(m.Value))
	}
	for _, f := range []struct {
		col string
		v   *string
	}{{"price_first_year", p.PriceFirstYear}, {"price_renew", p.PriceRenew}, {"price_per_user", p.PricePerUser}} {
		if f.v == nil {
			continue
		}
		v, good := parseOptPrice(f.v)
		if !good {
			return failf(code.MailPriceInvalid, "%s 不是合法金额", f.col)
		}
		add(f.col, v)
	}
	if p.MinUsers != nil {
		if *p.MinUsers < 0 || *p.MinUsers > 100000 {
			return failf(code.MailInvalidUsers, "最少用户数不合法")
		}
		add("min_users", *p.MinUsers)
	}
	if p.MaxUsers != nil {
		if *p.MaxUsers < 0 || *p.MaxUsers > 100000 {
			return failf(code.MailInvalidUsers, "最多用户数不合法")
		}
		add("max_users", *p.MaxUsers)
	}
	if p.SortOrder != nil {
		add("sort_order", *p.SortOrder)
	}
	if len(sets) == 0 {
		return nil
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_editions SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $1`, args...)
	if err != nil {
		return failf(code.MailSaveFailed, "%v", err)
	}
	if tag.RowsAffected() == 0 {
		return fail(code.MailEditionNotFound)
	}
	invalidateEditionCache()
	return nil
}

// BatchSetEditionEnabled 批量上下架。
func BatchSetEditionEnabled(ctx context.Context, ids []int64, enabled bool) (int64, *Err) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_editions SET enabled = $2, updated_at = NOW() WHERE id = ANY($1)`, ids, enabled)
	if err != nil {
		return 0, failf(code.MailSaveFailed, "%v", err)
	}
	invalidateEditionCache()
	return tag.RowsAffected(), nil
}

// DeleteEdition 删一个版本行（已有邮箱用着也能删：只影响新购；续费、加用户、升级找不到价格时会提示暂停销售）。
func DeleteEdition(ctx context.Context, id int64) *Err {
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM mail_editions WHERE id = $1`, id)
	if err != nil {
		return failf(code.MailSaveFailed, "%v", err)
	}
	if tag.RowsAffected() == 0 {
		return fail(code.MailEditionNotFound)
	}
	invalidateEditionCache()
	return nil
}
