package product_service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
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
}

// SyncUpstreamSpecs 「从上游同步规格」：把转售商品在上游的可选配置项拉下来，
// 建成本地规格模板，并把 spec_map（本地规格 code → 上游配置项键）写回商品开通参数。
//
// 不做这一步的话，转售商品在购买页是**没有配置可选**的：规格只存在于上游，本地商品
// 只有一份写死在 provision_params 里的配置，客户选不了，运营也看不到卖的到底是什么。
//
// 同步是**覆盖式**的：先软删该商品现有的规格模板再重建，避免上游改档位后本地留下
// 已经不存在的选项。已下单实例的规格快照存在实例上，不受影响。
//
// 档位价一并写：渠道能读上游全貌（zjmf / 老财务）时，顺手把每个档位在每个周期下的
// 上游价按方案周期写成计价项（成本价，不加价）。内测客户踩的坑正是这里——同步完规格
// 购买页能选 2 核到 32 核，但计价方案下一条计价项都没有，选 16 核价格纹丝不动，
// 等于把 16 核按 2 核的价卖。运营手工配过的计价项不覆盖。
//
// 「跟随上游」商品的规格和价格是一体的：只换规格不重算价，新规格会落不进旧档位（老财务数量型
// 配置项从「子项 id」改成「数量」后，旧的按 id 分档的阶梯一个都命中不了，等于白送），
// 所以对它直接走「同步上游」整套重建（规格 + 价格 + 规则）。
func SyncUpstreamSpecs(ctx context.Context, productID int64) (*SyncUpstreamSpecsResult, error) {
	return syncUpstreamSpecs(ctx, productID, true)
}

// syncUpstreamSpecsKeepPrices 批量「更新已导入」对自定价商品用：只同步规格和组合规则，档位价一个不写
// （预览里写的是「价格是运营自己定的，不动」；运营在计价页改过的档位价还带着 source=upstream，
// 走 SyncUpstreamSpecs 会被按上游成本价重写）。
//
// 上游新增了带价的档位 / 规格时不改价，新档位就落进低一档的阶梯按低价卖（新规格没有计价项等于白送）：
// 这种情况整个不做（规格、价格都不动），报清楚是哪几档，让运营对这个商品单独「从上游同步规格」。
func syncUpstreamSpecsKeepPrices(ctx context.Context, productID int64) (*SyncUpstreamSpecsResult, error) {
	return syncUpstreamSpecs(ctx, productID, false)
}

func syncUpstreamSpecs(ctx context.Context, productID int64, writePrices bool) (*SyncUpstreamSpecsResult, error) {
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
	noPrice := "" // 档位价没生成的原因（fp == nil 时）
	if cat, ok := pp.(plugin.ProductCatalogSource); ok {
		up, err := fetchUpstream(ctx, cat, product.ResourceTypeId, params, false)
		switch {
		case err != nil:
			// 全貌读不到（渠道对这类商品不支持档位价之类）不拦规格同步，退回只拉配置项
			noPrice = "上游档位价未能读取：" + err.Error()
			res.Warnings = append(res.Warnings, "上游档位价未能读取，只同步了规格："+err.Error())
		case upstreamPriceIncomplete(up) != nil:
			// 缺价的档位写进去就是那一档免费，宁可整个不写
			noPrice = upstreamPriceIncomplete(up).Error()
			res.Warnings = append(res.Warnings, "上游报价不全，档位价未生成，请稍后再同步一次："+noPrice)
			specs = up.Specs
		default:
			specs = up.Specs
			conv, _, cerr := upstreamConverter(ctx, up.Currency)
			if cerr != nil {
				noPrice = cerr.Error()
				res.Warnings = append(res.Warnings, "档位价未生成："+cerr.Error())
			} else {
				prices := absoluteUpstreamPrices(up)
				if fromFollow {
					prices = up
					if writePrices && hasUpstreamRefs(up) {
						res.Warnings = append(res.Warnings, followTurnedCustomNote)
					}
				}
				fp = BuildFollowPlan(prices, Markup{Type: "fixed", Value: "0", Rounding: "cent"}, conv)
				res.Warnings = append(res.Warnings, fp.Warnings...)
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
	if !writePrices && fp != nil {
		added, err := newPricedOptions(ctx, tx, productID, fp)
		if err != nil {
			return nil, err
		}
		if len(added) > 0 {
			return nil, fmt.Errorf("上游新增了带价的档位（%s），自定价商品的价格由你定，批量更新不改价，新档位没价会按低一档卖，"+
				"所以这个商品这次没更新：请对它单独点「从上游同步规格」（会加上新档位，并把上次同步生成的档位价按上游成本价重写），再到计价页调价",
				strings.Join(added, "、"))
		}
	}
	toQty, err := recordLegacySpecValues(ctx, tx, productID, specs)
	if err != nil {
		return nil, err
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
	var skipped map[int64]string
	if !writePrices {
		noPrice = "批量「更新已导入」不改自定价商品的价格"
	}
	if fp != nil && writePrices {
		n, warns, sk, err := writeCustomSpecPricing(ctx, tx, productID, fp, toQty)
		if err != nil {
			return nil, err
		}
		res.Priced, skipped = n, sk
		res.Warnings = append(res.Warnings, warns...)
	}
	// 上次的档位价是旧口径时（规格刚从下拉改成数量 / 上次是旧版插件同步的），这次必须全部重写：
	// 留着的话按子项 id 分档的阶梯一档都命不中，数量型配置按 0 元卖，上游照扣。重写不了就整个不做。
	if len(toQty) > 0 || versionLess(specSyncVersion(productExtra(product)), customResyncRequiredSince[name]) {
		if err := checkNoStaleUpstreamPricing(ctx, tx, productID, fp != nil && writePrices, noPrice, skipped); err != nil {
			return nil, err
		}
	}
	res.Warnings = uniqueStrings(res.Warnings)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	res.Specs = len(specs)
	hlog.CtxInfof(ctx, "sync upstream specs: product %d 同步 %d 项规格，写入 %d 个档位计价项", productID, len(specs), res.Priced)
	return res, nil
}

// newPricedOptions 上游带价、本地商品现在还没有的规格 / 档位（「CPU 4核」「数据盘（新规格）」）。
// 只看下拉类档位和整个新规格；按量规格的范围变化不在这里管。
func newPricedOptions(ctx context.Context, tx pgx.Tx, productID int64, fp *FollowPlan) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT st.code, COALESCE(so.value, '') FROM spec_templates st
		LEFT JOIN spec_options so ON so.template_id = st.id
		WHERE st.product_id = $1 AND st.deleted_at IS NULL`, productID)
	if err != nil {
		return nil, err
	}
	have := map[string]map[string]bool{}
	for rows.Next() {
		var code, value string
		if err := rows.Scan(&code, &value); err != nil {
			rows.Close()
			return nil, err
		}
		if have[code] == nil {
			have[code] = map[string]bool{}
		}
		if value != "" {
			have[code][value] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []string
	for _, sp := range fp.Specs {
		if !sp.Priced {
			continue
		}
		cur, ok := have[sp.Code]
		if !ok {
			out = append(out, fmt.Sprintf("「%s」（新规格）", sp.Name))
			continue
		}
		if sp.Tiered || sp.PerUnit {
			continue
		}
		for _, o := range sp.Options {
			if len(o.Prices) > 0 && !cur[o.Value] {
				out = append(out, fmt.Sprintf("「%s」%s", sp.Name, o.Label))
			}
		}
	}
	return out, nil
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

// writeCustomSpecPricing 自定价商品：把上游档位价写进商品**已有**的计价方案。
//
// 方案按周期对上（月付方案收上游月付档位价）；方案币种不是本位币时按汇率折成方案币种，
// 否则美元方案里会躺着人民币数字。上次自动生成的（metadata.source=upstream）先清掉再写，
// 运营手工加的计价项（没有 source 标记）保留且同名规格不再自动写——手改的价是有意的。
// toQty 是这次从下拉改成数量的规格：它们的手工计价项多半还按旧选项值分档，提醒运营去改。
// skipped 是没写成的方案（方案 id → 原因：缺汇率、周期上游没有），它们上次自动生成的计价项原样留着。
func writeCustomSpecPricing(ctx context.Context, tx pgx.Tx, productID int64, fp *FollowPlan, toQty map[string]bool) (total int, warns []string, skipped map[int64]string, err error) {
	rows, err := tx.Query(ctx, `SELECT id, name, COALESCE(billing_cycle,''), COALESCE(currency,'')
		FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL AND status = 1`, productID)
	if err != nil {
		return 0, nil, nil, err
	}
	type planRow struct {
		id       int64
		name     string
		cycle    string
		currency string
	}
	var plans []planRow
	for rows.Next() {
		var r planRow
		if err := rows.Scan(&r.id, &r.name, &r.cycle, &r.currency); err != nil {
			rows.Close()
			return 0, nil, nil, err
		}
		// billing_cycle 为空的方案是隐式月付（计价引擎同一口径）
		if r.cycle == "" {
			r.cycle = localCycleKeys[1]
		}
		plans = append(plans, r)
	}
	rows.Close()
	if len(plans) == 0 {
		return 0, []string{"商品还没有启用的计价方案，档位价未生成；建好方案后再同步一次即可"}, nil, nil
	}

	skipped = map[int64]string{}
	for _, pl := range plans {
		skipped[pl.id] = "上游没有这个计费周期的价"
	}
	for _, cy := range fp.Cycles {
		cycKey := localCycleKeys[cy.Cycle]
		for _, pl := range plans {
			if pl.cycle != cycKey {
				continue
			}
			var scale func(string) string
			if pl.currency != "" && !currency.IsBase(pl.currency) {
				rate, err := currency.Rate(ctx, globals.DB.Pool, pl.currency)
				if err != nil || !rate.IsPositive() {
					warns = append(warns, fmt.Sprintf("方案「%s」按 %s 定价但没有可用汇率，档位价未生成", pl.name, pl.currency))
					skipped[pl.id] = pl.currency + " 没有可用汇率"
					continue
				}
				// 1 方案币 = rate 本位币 → 方案币金额 = 本位币金额 / rate
				scale = func(s string) string { return money.Format4(money.Parse(s).Div(rate)) }
			}
			delete(skipped, pl.id)
			if _, err := tx.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id = $1 AND metadata->>'source' = 'upstream'`, pl.id); err != nil {
				return total, warns, skipped, err
			}
			manual := map[string]bool{}
			mrows, err := tx.Query(ctx, `SELECT spec_code FROM pricing_items WHERE plan_id = $1`, pl.id)
			if err != nil {
				return total, warns, skipped, err
			}
			for mrows.Next() {
				var code string
				if mrows.Scan(&code) == nil {
					manual[code] = true
				}
			}
			mrows.Close()
			for _, sp := range fp.Specs {
				if toQty[sp.Code] && manual[sp.Code] {
					warns = append(warns, fmt.Sprintf("「%s」改成了按数量计价，方案「%s」里有手工配的同名计价项，没有自动覆盖：它多半还按旧的选项值分档，请到计价页改成按数量的阶梯",
						sp.Name, pl.name))
				}
			}
			n, err := insertFollowItems(ctx, tx, pl.id, cy.Cycle, fp.Specs, manual, scale)
			if err != nil {
				return total, warns, skipped, err
			}
			total += n
		}
	}
	return total, warns, skipped, nil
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
// priced=false 是这次一档都没写（报价不全等，原因在 noPrice）；否则只看 skipped 里的方案。
func checkNoStaleUpstreamPricing(ctx context.Context, tx pgx.Tx, productID int64, priced bool, noPrice string, skipped map[int64]string) error {
	if priced && len(skipped) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT pp.id, pp.name FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		 WHERE pp.product_id = $1 AND pp.deleted_at IS NULL AND pp.status = 1 AND pi.metadata->>'source' = 'upstream'
		 ORDER BY pp.id`, productID)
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
func writeUpstreamSpecs(ctx context.Context, tx pgx.Tx, productID int64, specs []plugin.ProductSpec) (map[string]any, error) {
	specMap := map[string]any{}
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
				status = 1, deleted_at = NULL, updated_at = NOW()
			RETURNING id`,
			productID, sp.Name, sp.Code, inputType, sp.Unit, minV, maxV, nullIfEmpty(sp.Default), i, stepV, dependsOn).Scan(&tplID); err != nil {
			return nil, err
		}
		// 选项以上游为准整体重建：复活的模板下可能还挂着上一轮的旧选项。
		// 运营在规格页给选项设的价格系数（计价引擎拿它给 Windows 授权费之类加价）按取值带过去，不重置成 1
		factors := map[string]string{}
		frows, err := tx.Query(ctx, `SELECT value, COALESCE(price_factor::text, '') FROM spec_options WHERE template_id = $1`, tplID)
		if err != nil {
			return nil, err
		}
		for frows.Next() {
			var v, f string
			if err := frows.Scan(&v, &f); err != nil {
				frows.Close()
				return nil, err
			}
			factors[v] = f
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
			if _, err := tx.Exec(ctx, `
				INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status, created_at, updated_at)
				VALUES ($1, $2, $3, $5::numeric, $4, 1, NOW(), NOW())`, tplID, opt.Label, opt.Value, j, factor); err != nil {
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
