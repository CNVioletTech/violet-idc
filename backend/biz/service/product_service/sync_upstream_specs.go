package product_service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/specrule"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// SyncUpstreamSpecsResult 「从上游同步规格」的结果。
type SyncUpstreamSpecsResult struct {
	Specs int `json:"synced"` // 建好的规格数
	// Priced 按上游价写成计价项的规格数（所有周期合计）。0 表示没写：渠道不给价、
	// 商品没有计价方案、或方案上运营已经手工配过同名计价项。
	Priced int `json:"priced"`
	// Rules 同步下来的上游组合规则条数（渠道不支持或读取失败时为 0，库里原有的上游规则不动）
	Rules    int      `json:"rules"`
	Warnings []string `json:"warnings"`
	// CostPriced 自定价商品：这次按上游成本价补上的地方（新增的档位、放大的数量范围…），已有的售价没动。
	// 要提醒运营去计价页改成自己的售价；Warnings 里有同一件事给人看的话。
	CostPriced []SpecPriceNote `json:"cost_priced,omitempty"`
	// Held 上游有、但有方案定不了价，这次先没放开的档位 / 数量范围
	Held []SpecHold `json:"held,omitempty"`
	// BelowCost 这次放开的部分落在站长自己写的价里、按它卖低于成本的：价没动，点名
	BelowCost []SpecBelowCost `json:"below_cost,omitempty"`
	// Duplicates 方案里写重了的价：收成一条的，和分不出来、要站长自己删的
	Duplicates []SpecPriceDuplicate `json:"duplicates,omitempty"`
}

// customCostMarkup 自定价商品补的是成本价：不加价，四舍五入到分。
var customCostMarkup = Markup{Type: "fixed", Value: "0", Rounding: "cent"}

// SyncUpstreamSpecs 「从上游同步规格」：把转售商品在上游的可选配置项拉下来，
// 建成本地规格模板，并把 spec_map（本地规格 code → 上游配置项键）写回商品开通参数。
//
// 不做这一步的话，转售商品在购买页是**没有配置可选**的：规格只存在于上游，本地商品
// 只有一份写死在 provision_params 里的配置，客户选不了，运营也看不到卖的到底是什么。
//
// 同步是**覆盖式**的：先软删该商品现有的规格模板再重建，避免上游改档位后本地留下
// 已经不存在的选项。已下单实例的规格快照存在实例上，不受影响。
//
// 档位价一并处理：渠道能读上游全貌（zjmf / 老财务）时，第一次同步顺手把每个档位在每个周期下的
// 上游价按方案周期写成计价项（成本价，不加价）；以后再同步，已有的价一个不动，只给上游新增的档位、
// 放大的数量范围补成本价，结果里点名（规则见 custom_price_fill.go）。内测客户踩的坑正是没有价这里——
// 同步完规格购买页能选 2 核到 32 核，但计价方案下一条计价项都没有，选 16 核价格纹丝不动，
// 等于把 16 核按 2 核的价卖。
//
// 「跟随上游」商品的规格和价格是一体的：只换规格不重算价，新规格会落不进旧档位（老财务数量型
// 配置项从「子项 id」改成「数量」后，旧的按 id 分档的阶梯一个都命中不了，等于白送），
// 所以对它直接走「同步上游」整套重建（规格 + 价格 + 规则）。
func SyncUpstreamSpecs(ctx context.Context, productID int64) (*SyncUpstreamSpecsResult, error) {
	return syncUpstreamSpecs(ctx, productID, true)
}

// syncUpstreamSpecsBatch 批量「更新已导入」对自定价商品用。价格规则和单个同步一样（已有的不动，新增的补成本价并点名），
// 只少做两件要运营自己看着做的事：第一次生成整套档位价、把旧口径的价整项重写——碰到就报错，请运营单独同步那个商品。
func syncUpstreamSpecsBatch(ctx context.Context, productID int64) (*SyncUpstreamSpecsResult, error) {
	return syncUpstreamSpecs(ctx, productID, false)
}

func syncUpstreamSpecs(ctx context.Context, productID int64, single bool) (*SyncUpstreamSpecsResult, error) {
	product := repo.NewProductRepo().FindByID(ctx, productID)
	if product == nil {
		return nil, fmt.Errorf("商品不存在")
	}
	st, hasState := loadFollowState(product)
	if hasState && st != nil && st.Mode == "follow" {
		rs, err := ResyncUpstreamProduct(ctx, productID, true)
		if err != nil {
			return nil, err
		}
		out := &SyncUpstreamSpecsResult{Specs: rs.Specs, Priced: rs.Priced, Warnings: uniqueStrings(rs.Warnings)}
		if rs.Rules != nil {
			out.Rules = len(rs.Rules.Added) + rs.Rules.Unchanged
		}
		return out, nil
	}
	// 从「跟随上游」转成自定价的商品（extra.upstream_follow.mode=custom 只有 SwitchFollowOff 会写；复制商品连 extra 一起带走，
	// 副本也算）：方案基础价还是跟随时写进去的上游整机价，已经含了默认配置那份钱，档位价得照跟随时一样按差价写，
	// 不能再把默认部分加回每一档——否则默认配置在基础价里收一次、在计价项里又收一次（V-1）。
	fromFollow := hasState && st != nil && st.Mode == "custom"
	params := map[string]any{}
	if m, ok := any(product.ProvisionParams).(map[string]any); ok {
		params = m
	}
	name, endpointID := "", int64(0)
	if product.ResourceTypeId > 0 {
		if rt := repo.NewCloudResourceTypeRepo().FindByID(ctx, product.ResourceTypeId); rt != nil {
			name = rt.ProvisionerType
		}
	}
	if v, ok := params["endpoint_id"]; ok {
		endpointID, _ = strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64)
	}
	if name == "" {
		return nil, fmt.Errorf("商品未绑定开通渠道")
	}
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, name, endpointID)
	if !enabled {
		return nil, fmt.Errorf("开通渠道 %s 未启用", name)
	}
	src, ok := pp.(plugin.ProductSpecSource)
	if !ok {
		return nil, fmt.Errorf("渠道 %s 不支持从上游同步规格", name)
	}
	res := &SyncUpstreamSpecsResult{Warnings: []string{}}

	// 先在事务外把上游读完：全貌接口要逐档位调几十次算价，几秒钟，不该拿着事务等。
	var specs []plugin.ProductSpec
	var fp *FollowPlan
	charged := map[string]bool{} // 上游收钱的规格
	turnedNote := ""
	noPrice := "" // 档位价没生成的原因（fp == nil 时）
	// 临时没读到价（再同步一次可能就有了）：本地没有的先不放开。unreadAll = 连哪几项收钱都不知道
	unreadWhy, unreadAll := "", false
	var conv func(string) string
	if cat, ok := pp.(plugin.ProductCatalogSource); ok {
		up, err := fetchUpstream(ctx, cat, product.ResourceTypeId, params, false)
		switch {
		case errors.Is(err, plugin.ErrCatalogUnsupported):
			// 渠道对这类商品本来就读不了档位价：不拦规格同步，退回只拉配置项，价由运营手填
			noPrice = "上游档位价未能读取：" + err.Error()
			res.Warnings = append(res.Warnings, "上游档位价未能读取，只同步了规格："+err.Error())
		case err != nil:
			noPrice = "上游档位价未能读取：" + err.Error()
			unreadWhy, unreadAll = noPrice, true
			res.Warnings = append(res.Warnings, "上游档位价未能读取，这次没有生成任何价格："+err.Error())
		case upstreamPriceIncomplete(up) != nil:
			// 缺价的档位写进去就是那一档免费，宁可整个不写
			noPrice = upstreamPriceIncomplete(up).Error()
			unreadWhy, unreadAll = noPrice, true
			res.Warnings = append(res.Warnings, "上游报价不全，档位价未生成，请稍后再同步一次："+noPrice)
			specs = up.Specs
			for _, pr := range up.Prices {
				charged[pr.SpecCode] = true
			}
		default:
			specs = up.Specs
			var cerr error
			if conv, _, cerr = upstreamConverter(ctx, up.Currency); cerr != nil {
				noPrice, unreadWhy = cerr.Error(), cerr.Error()
				for _, pr := range up.Prices {
					charged[pr.SpecCode] = true
				}
				res.Warnings = append(res.Warnings, "档位价未生成："+cerr.Error())
			} else {
				prices := absoluteUpstreamPrices(up)
				if fromFollow {
					prices = up
					if hasUpstreamRefs(up) {
						turnedNote = followTurnedCustomNote
					}
				}
				fp = BuildFollowPlan(prices, customCostMarkup, conv)
				res.Warnings = append(res.Warnings, fp.Warnings...)
				for _, sp := range fp.Specs {
					if sp.Priced {
						charged[sp.Code] = true
					}
				}
			}
		}
	} else {
		noPrice = "渠道不提供档位价"
	}
	if len(specs) == 0 {
		var err error
		specs, err = src.ListProductSpecs(ctx, params)
		if err != nil {
			return nil, err
		}
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("上游没有可同步的配置项")
	}
	rules, ruleWarns, rulesOK := fetchUpstreamRules(ctx, pp, params, specs)
	res.Warnings = append(res.Warnings, ruleWarns...)

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	extra, err := lockProductForSync(ctx, tx, productID) // 第一句：锁到以后再读本地的规格和方案
	if err != nil {
		return nil, err
	}
	toQty, err := recordLegacySpecValues(ctx, tx, productID, specs)
	if err != nil {
		return nil, err
	}
	ps := &customPriceSync{single: single, fp: fp, charged: charged, specs: specs, toQty: toQty,
		unreadWhy: unreadWhy, unreadAll: unreadAll, conv: conv, markups: []Markup{customCostMarkup},
		legacyAll: versionLess(specSyncVersion(extra), customResyncRequiredSince[name])}
	if fromFollow {
		ps.markups = append(ps.markups, st.Markup)
	}
	if ps.local, err = loadLocalSpecs(ctx, tx, productID); err != nil {
		return nil, err
	}
	if !single && len(ps.local) == 0 && (len(charged) > 0 || unreadAll) {
		return nil, fmt.Errorf("这个商品还没有同步过规格：第一次同步会按上游成本价生成整套档位价，批量更新不替你做，请对它单独点「从上游同步规格」，再到计价页调价")
	}
	var warns []string
	if ps.plans, warns, err = loadPricePlans(ctx, tx, productID, fp, noPrice); err != nil {
		return nil, err
	}
	res.Warnings = append(res.Warnings, warns...)
	skipped, err := ps.rewriteLegacy(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := ps.mergeDuplicates(ctx, tx); err != nil {
		return nil, err
	}
	if err := ps.uncover(ctx, tx); err != nil {
		return nil, err
	}
	if err := ps.settle(); err != nil {
		return nil, err
	}
	specs = ps.specs
	if unreadWhy != "" && len(ps.held) > 0 && (len(specs) == 0 || len(ps.local) == 0) {
		return nil, fmt.Errorf("这次同步没有保存：没读到上游的价（%s），现在放开会按 0 元卖。请处理好以后再同步一次；想先同步规格、自己配价的，先停用这个商品的计价方案", unreadWhy)
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("这次同步没有保存：有方案定不了上游这些配置项的价：%s。%s", holdPlansText(ps.held[0].Plans), holdAdvice(false, "给这个方案补上价"))
	}
	if _, err := writeUpstreamSpecs(ctx, tx, productID, specs); err != nil {
		return nil, err
	}
	if err := stampSpecSync(ctx, tx, productID, name, pluginVersionOf(pp)); err != nil {
		return nil, err
	}
	if rulesOK {
		if err := specrules.ReplaceUpstream(ctx, tx, productID, rules); err != nil {
			return nil, err
		}
		res.Rules = len(rules)
	}
	if err := ps.fill(ctx, tx); err != nil {
		return nil, err
	}
	res.Priced, res.CostPriced, res.Held, res.BelowCost, res.Duplicates = ps.total, ps.priced, ps.held, ps.below, ps.dups
	if len(ps.priced) > 0 && turnedNote != "" {
		res.Warnings = append(res.Warnings, turnedNote)
	}
	if single && fp != nil && ps.total == 0 && !ps.anyEnabledPlan() {
		res.Warnings = append(res.Warnings, "商品还没有启用的计价方案，档位价未生成；建好方案后再同步一次即可")
	}
	// 上次的档位价是旧口径时（规格刚从下拉改成数量 / 上次是旧版插件同步的），这次必须全部重写：
	// 留着的话按子项 id 分档的阶梯一档都命不中，数量型配置按 0 元卖，上游照扣。重写不了就整个不做。
	if len(toQty) > 0 || ps.legacyAll {
		if !single {
			noPrice = "批量更新不重写档位价，请对这个商品单独点「从上游同步规格」"
		}
		var codes []string // 空 = 全部
		if !ps.legacyAll {
			for code := range toQty {
				codes = append(codes, code)
			}
		}
		if err := checkNoStaleUpstreamPricing(ctx, tx, productID, codes, fp != nil && single, noPrice, skipped); err != nil {
			return nil, err
		}
	}
	// 点名放最前面：老财务的提示有时很长，要运营去改价的不能淹在里面
	res.Warnings = append(ps.messages(), res.Warnings...)
	res.Warnings = uniqueStrings(res.Warnings)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	res.Specs = len(specs)
	hlog.CtxInfof(ctx, "sync upstream specs: product %d 同步 %d 项规格，写入 %d 个档位计价项", productID, len(specs), res.Priced)
	return res, nil
}

// fetchUpstreamRules 渠道支持时读上游的规格组合规则（魔方云「高级规则」）。
// ok=false 表示这次没拿到（渠道不支持 / 读取失败）：调用方不该动库里已有的上游规则——
// 读失败就清空，等于把「上游不卖的组合」全放开，客户付了钱上游开不出来。
// 读失败只出提示，不拦规格同步。
func fetchUpstreamRules(ctx context.Context, src any, params map[string]any, specs []plugin.ProductSpec) (rules []specrule.Rule, warns []string, ok bool) {
	rs, can := src.(plugin.SpecRuleSource)
	if !can {
		return nil, nil, false
	}
	rules, warns, err := rs.ListSpecRules(ctx, params, specs)
	if err != nil {
		hlog.CtxWarnf(ctx, "sync upstream rules failed: %v", err)
		return nil, []string{"上游组合规则未能读取，保留了原有的上游规则：" + err.Error()}, false
	}
	return rules, warns, true
}

// absoluteUpstreamPrices 自定价用的上游报价：渠道并进整机价的默认部分（UpstreamPrice.Refs）加回每一档，
// 档位价变回绝对价。自定价商品的基础价是运营照上游「不含配置的商品价」定的，按差价写就少收了默认配置
// 那份钱（老财务默认 1 个 IP 的 10 元）。跟随上游的基础价就是整机价，不走这里；从跟随上游转成自定价的商品
// 基础价也还是整机价，同样不走这里（见 syncUpstreamSpecs 的 fromFollow）。
// 周期整机价不动：自定价只写档位价。up 可能是目录缓存里的那份，只拷不改。
func absoluteUpstreamPrices(up *plugin.UpstreamProduct) *plugin.UpstreamProduct {
	out := *up
	out.Prices = make([]plugin.UpstreamPrice, len(up.Prices))
	for i, pr := range up.Prices {
		if len(pr.Refs) > 0 {
			prices := make(map[string]string, len(pr.Prices))
			for cy, v := range pr.Prices {
				prices[cy] = money.Format(money.Parse(v).Add(money.Parse(pr.Refs[cy])))
			}
			tiers := make(map[string][]plugin.UpstreamTier, len(pr.Tiers))
			for cy, ts := range pr.Tiers {
				ref := money.Parse(pr.Refs[cy])
				cp := make([]plugin.UpstreamTier, len(ts))
				for j, t := range ts {
					t.Flat = money.Format(money.Parse(t.Flat).Add(ref))
					cp[j] = t
				}
				tiers[cy] = cp
			}
			pr.Prices, pr.Tiers, pr.Refs = prices, tiers, nil
		}
		out.Prices[i] = pr
	}
	return &out
}

// followTurnedCustomNote 从「跟随上游」转成自定价的商品同步规格时给运营的说明（只在渠道有「默认部分」这个口径时说：老财务）。
const followTurnedCustomNote = "该商品是从「跟随上游」转为自定价的：方案基础价已包含默认配置，各档位按相对默认配置的差价填写（默认档为 0 元）。" +
	"如果你已将基础价改为不含默认配置的价格，请到计价页补上默认档价格，否则默认配置会少收钱。"

// hasUpstreamRefs 渠道有没有给「并进整机价的默认部分」（UpstreamPrice.Refs）：有的话绝对价和差价才不一样。
func hasUpstreamRefs(up *plugin.UpstreamProduct) bool {
	for _, pr := range up.Prices {
		for _, v := range pr.Refs {
			if !money.Parse(v).IsZero() {
				return true
			}
		}
	}
	return false
}

// checkNoStaleUpstreamPricing 上次自动生成的档位价是旧口径时，确认这次都重写了。
// 没重写成的方案（这次上游报价不全 / 方案缺汇率 / 周期上游没有）会带着按子项 id 分档的旧阶梯留下来：
// 规格已经改成数量，那些阶梯一档都命不中，数量型配置按 0 元成交，上游照扣。
// 宁可整个同步不做（事务回滚，规格、价格、同步戳都不动，商品继续留在待同步列表里），报清楚原因。
// codes 是要重写的规格（空 = 全部）；priced=false 是这次一档都没写（报价不全等，原因在 noPrice），否则只看 skipped 里的方案。
func checkNoStaleUpstreamPricing(ctx context.Context, tx pgx.Tx, productID int64, codes []string, priced bool, noPrice string, skipped map[int64]string) error {
	if priced && len(skipped) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT pp.id, pp.name FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		 WHERE pp.product_id = $1 AND pp.deleted_at IS NULL AND pp.status = 1 AND pi.metadata->>'source' = 'upstream'
		   AND ($2::text[] IS NULL OR pi.spec_code = ANY($2::text[]))
		 ORDER BY pp.id`, productID, codes)
	if err != nil {
		return err
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		reason := noPrice
		if priced {
			if reason = skipped[id]; reason == "" {
				continue // 这次重写过了，查到的是刚写的
			}
		}
		parts = append(parts, fmt.Sprintf("方案「%s」：%s", name, reason))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(parts) == 0 {
		return nil
	}
	return fmt.Errorf("这次同步没有保存：上游档位价没能全部重写（%s）。这些方案里还是升级前按子项 id 定的旧档位价，"+
		"规格改成数量后它们一档都对不上，留着会让数量型配置按 0 元成交。上游报价没拿全的多半是临时波动，请稍后再同步；"+
		"缺汇率的先补汇率；周期上游没有的，先停用该方案再同步", strings.Join(parts, "；"))
}

// writeUpstreamSpecs 在事务里用上游配置项重建商品的规格模板，并把 spec_map
// 写回开通参数。返回本地 code → 上游键的映射。导入与重同步共用。
//
// 运营停用的规格、档位同步后还是停用（按规格编码、档位取值认），上游新增的照常启用。
func writeUpstreamSpecs(ctx context.Context, tx pgx.Tx, productID int64, specs []plugin.ProductSpec) (map[string]any, error) {
	specMap := map[string]any{}
	oldDefault := map[string]string{}
	drows, err := tx.Query(ctx, `SELECT code, COALESCE(default_value,'') FROM spec_templates WHERE product_id = $1 AND deleted_at IS NULL`, productID)
	if err != nil {
		return nil, err
	}
	for drows.Next() {
		var c, d string
		if err := drows.Scan(&c, &d); err != nil {
			drows.Close()
			return nil, err
		}
		oldDefault[c] = d
	}
	drows.Close()
	if err := drows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE spec_templates SET deleted_at = NOW() WHERE product_id = $1 AND deleted_at IS NULL`, productID); err != nil {
		return nil, err
	}
	for i, sp := range specs {
		if strings.TrimSpace(sp.Code) == "" {
			continue
		}
		inputType := "select"
		var minV, maxV, stepV any
		if sp.Type == "number" {
			inputType = "number"
			if sp.Input == "slider" {
				inputType = "slider" // 老财务数量型：购买页滑块 + 数字框，与上游下单页一致
			}
			minV, maxV = sp.Min, sp.Max
			if sp.Step > 0 {
				stepV = sp.Step
			}
		}
		var dependsOn any
		if len(sp.When) > 0 {
			raw, _ := sonic.Marshal(sp.When)
			dependsOn = string(raw)
		}
		// 按 (product_id, code) 落库：同一商品第二次同步时，上一轮的行只是被软删了
		// （上面那句 UPDATE），而唯一索引 uk_st_product_code 不看 deleted_at ——
		// 再 INSERT 同样的 code 就是 23505 duplicate key。内测客户点第二次"同步上游规格"
		// 撞的正是这个。改成有则复活并更新、无则新建，选项整体重建。
		var tplID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, step, default_value, depends_on, sort_order, status, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, false, $6, $7, $10, $8, $11::jsonb, $9, 1, NOW(), NOW())
			ON CONFLICT (product_id, code) DO UPDATE SET
				name = EXCLUDED.name, input_type = EXCLUDED.input_type, unit = EXCLUDED.unit,
				min_value = EXCLUDED.min_value, max_value = EXCLUDED.max_value, step = EXCLUDED.step,
				default_value = EXCLUDED.default_value, depends_on = EXCLUDED.depends_on, sort_order = EXCLUDED.sort_order,
				deleted_at = NULL, updated_at = NOW()
			RETURNING id`,
			productID, sp.Name, sp.Code, inputType, sp.Unit, minV, maxV, nullIfEmpty(sp.Default), i, stepV, dependsOn).Scan(&tplID); err != nil {
			return nil, err
		}
		// 选项以上游为准整体重建：复活的模板下可能还挂着上一轮的旧选项。
		// 运营在规格页给选项设的价格系数（计价引擎拿它给 Windows 授权费之类加价）按取值带过去，不重置成 1
		factors := map[string]string{}
		disabled := map[string]int16{} // 停用的档位：取值 → 原来的状态
		frows, err := tx.Query(ctx, `SELECT value, COALESCE(price_factor::text, ''), COALESCE(status, 1) FROM spec_options WHERE template_id = $1`, tplID)
		if err != nil {
			return nil, err
		}
		for frows.Next() {
			var v, f string
			var st int16
			if err := frows.Scan(&v, &f, &st); err != nil {
				frows.Close()
				return nil, err
			}
			factors[v] = f
			if st != 1 {
				disabled[v] = st
			}
		}
		frows.Close()
		if _, err := tx.Exec(ctx, `DELETE FROM spec_options WHERE template_id = $1`, tplID); err != nil {
			return nil, err
		}
		for j, opt := range sp.Options {
			factor := "1"
			if f, ok := factors[opt.Value]; ok && strings.TrimSpace(f) != "" {
				factor = f
			}
			status := int16(1)
			if st, ok := disabled[opt.Value]; ok {
				status = st
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status, created_at, updated_at)
				VALUES ($1, $2, $3, $5::numeric, $4, $6, NOW(), NOW())`, tplID, opt.Label, opt.Value, j, factor, status); err != nil {
				return nil, err
			}
		}
		if def := usableDefault(sp, oldDefault[sp.Code], disabled); def != sp.Default {
			if _, err := tx.Exec(ctx, `UPDATE spec_templates SET default_value = $2, updated_at = NOW() WHERE id = $1`, tplID, nullIfEmpty(def)); err != nil {
				return nil, err
			}
		}
		// 本地 code → 上游键；渠道没另外指定时两者同名
		up := sp.UpstreamKey
		if strings.TrimSpace(up) == "" {
			up = sp.Code
		}
		specMap[sp.Code] = up
	}
	// spec_map 写回开通参数：下单时客户选的规格按它翻成上游配置项
	raw, _ := sonic.Marshal(specMap)
	if _, err := tx.Exec(ctx,
		`UPDATE products SET provision_params = COALESCE(provision_params, '{}'::jsonb) || jsonb_build_object('spec_map', $2::text), updated_at = NOW() WHERE id = $1`,
		productID, string(raw)); err != nil {
		return nil, err
	}
	return specMap, nil
}

// usableDefault 上游的默认档被运营停用时换一个能选的：原来的默认档还能选就用它，否则取第一个没停用的。
func usableDefault(sp plugin.ProductSpec, old string, disabled map[string]int16) string {
	if _, off := disabled[sp.Default]; !off {
		return sp.Default
	}
	first := ""
	for _, o := range sp.Options {
		if _, off := disabled[o.Value]; off {
			continue
		}
		if o.Value == old {
			return old
		}
		if first == "" {
			first = o.Value
		}
	}
	if first == "" {
		return sp.Default // 全停用了，等于这一项不卖，默认值留着没有影响
	}
	return first
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// uniqueStrings 去重保序：多个周期各报一次「带宽单价需手填」，运营看到的是同一句话重复几遍。
func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
