package zjmfcompat

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/structpb"
)

// billingTypePrepaid 本平台预付费类型（CreateOrderReq/CalculatePriceReq.billing_type）。
const billingTypePrepaid int32 = 1

type productRow struct {
	ID           int64
	Name         string
	Description  string
	MinQty       int32
	MaxQty       int32
	CategoryID   int64
	CategoryName string
	Plans        []planRow
}

type planRow struct {
	ID      int64
	Cycle   string // 本平台周期名 monthly/quarterly/...
	Price   string
	Renewal string
}

func (p *productRow) firstCycle() string {
	if len(p.Plans) == 0 {
		return ""
	}
	return p.Plans[0].Cycle
}

const productCols = `p.id, p.name, COALESCE(p.description, ''), COALESCE(p.min_purchase_quantity, 1), COALESCE(p.max_purchase_quantity, 0), COALESCE(p.category_id, 0), COALESCE(c.name, '')`
const productFrom = ` FROM products p LEFT JOIN product_categories c ON c.id = p.category_id `

func loadProduct(ctx context.Context, id int64) *productRow {
	p := &productRow{}
	err := globals.DB.Pool.QueryRow(ctx, `SELECT `+productCols+productFrom+`WHERE p.id = $1 AND p.status = 1 AND p.deleted_at IS NULL`, id).
		Scan(&p.ID, &p.Name, &p.Description, &p.MinQty, &p.MaxQty, &p.CategoryID, &p.CategoryName)
	if err != nil {
		return nil
	}
	p.Plans = loadPlans(ctx, id)
	return p
}

// listProducts 给下游列的商品：上架、所在分类买家看得见（2.6.0.0 跟进 #14：分类被删 / 停用 / 上级停用的
// 商品下游下单本来就会被拦回「商品不可购买」，不再列给下游去代理）。按编号取详情（loadProduct）照旧，
// 已经代理过的商品同步信息不受影响。
func listProducts(ctx context.Context) []*productRow {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT `+productCols+productFrom+`
		WHERE p.status = 1 AND p.deleted_at IS NULL AND COALESCE(p.code, '') NOT LIKE 'mig-%-unknown'
		  AND `+repo.BuyerVisibleProductCond("p.category_id")+`
		ORDER BY p.sort_order, p.id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*productRow
	for rows.Next() {
		p := &productRow{}
		if rows.Scan(&p.ID, &p.Name, &p.Description, &p.MinQty, &p.MaxQty, &p.CategoryID, &p.CategoryName) == nil {
			out = append(out, p)
		}
	}
	for _, p := range out {
		p.Plans = loadPlans(ctx, p.ID)
	}
	return out
}

// loadPlans 该产品可下单的周期（只保留下单接口认识的周期，按优先级去重）。
func loadPlans(ctx context.Context, productID int64) []planRow {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, COALESCE(billing_cycle, ''), base_price::text, COALESCE(renewal_price, base_price)::text
		  FROM pricing_plans WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL
		 ORDER BY priority DESC, id`, productID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []planRow
	for rows.Next() {
		var r planRow
		if rows.Scan(&r.ID, &r.Cycle, &r.Price, &r.Renewal) != nil {
			continue
		}
		if r.Cycle == "semiannually" {
			r.Cycle = "semi_annually"
		}
		if cycleCode(r.Cycle) == 0 || seen[r.Cycle] {
			continue
		}
		seen[r.Cycle] = true
		out = append(out, r)
	}
	return out
}

// quote 用本平台定价服务算价（自动套代理商折扣）。算不出来时 why 是原因，final、base 为空：
// 不能拿价目表的基础价顶上——下游把它当成本卖出去，随后来下单又会被拒。
func quote(ctx context.Context, c *app.RequestContext, p *productRow, cycle string, specs map[string]any, qty int) (final, base, why string) {
	return quoteWith(ctx, c, p, cycle, specs, qty, pricing_service.Get().CalculatePrice)
}

// purchaseQuote 选购试算（下游在订购页选配置时问价）：没带的收费规格按默认值补上，与随后下单的价一致；
// 下单会拒的（选到没配价的数量）这里也算不出来，why 里写明是哪一项。
func purchaseQuote(ctx context.Context, c *app.RequestContext, p *productRow, cycle string, specs map[string]any, qty int) (final, base, why string) {
	return quoteWith(ctx, c, p, cycle, specs, qty, pricing_service.Get().PurchaseQuote)
}

// stoppedSpec 选了已停用的规格时返回原因：下单会拒，问价时就要说，下游是先收了客户的钱才来下单的。
func stoppedSpec(ctx context.Context, p *productRow, specs map[string]any) string {
	ctx = errdetail.With(ctx)
	rc := service_instance_service.RefuseDisabledSpecs(ctx, p.ID, specs)
	if rc == code.Success {
		return ""
	}
	if why := errdetail.Get(ctx); why != "" {
		return why
	}
	return codeMessage(ctx, rc)
}

func quoteWith(ctx context.Context, c *app.RequestContext, p *productRow, cycle string, specs map[string]any, qty int,
	calc func(context.Context, *app.RequestContext, *pricing.CalculatePriceReq) (*pricing.CalculatePriceResp, int)) (final, base, why string) {
	if qty <= 0 {
		qty = 1
	}
	st, err := structpb.NewStruct(specs)
	if err != nil {
		st, _ = structpb.NewStruct(map[string]any{})
	}
	cyc := cycleCode(cycle)
	q := int32(qty)
	ctx = errdetail.With(ctx)
	resp, rc := calc(ctx, c, &pricing.CalculatePriceReq{
		ProductId: p.ID, Specs: st, BillingType: billingTypePrepaid, BillingCycle: &cyc, Quantity: &q,
	})
	if rc != code.PricingSuccess || resp == nil {
		why = errdetail.Get(ctx)
		if why == "" {
			why = codeMessage(ctx, rc)
		}
		if why == "" {
			why = "price_unavailable"
		}
		hlog.CtxWarnf(ctx, "zjmfcompat: quote product=%d cycle=%s rc=%d: %s", p.ID, cycle, rc, why)
		return "", "", why
	}
	// CalculatePrice 返回的是 qty 份的总价；魔方要单价
	return divQty(resp.FinalPrice, qty), divQty(resp.OriginalPrice, qty), ""
}

func divQty(total string, qty int) string {
	d := money.Parse(total)
	if qty > 1 {
		d = d.Div(decimal.NewFromInt(int64(qty)))
	}
	return money.Format(d)
}

// customCycles 魔方 custom_cycles：id 就用本平台周期名，续费/下单时原样传回。
// 这套配置在哪个周期算不出价（下单也会被拒），那个周期就不列。
//
// tpls 只有订购页传：那里用的是默认配置，还不是客户选的。默认配置里有没配价的，换成这个周期头一个配了价的取值再算——
// 下游一打开页面就取第一个周期，一个都不列的话客户看不到价，也选不了别的配置。
func customCycles(ctx context.Context, c *app.RequestContext, p *productRow, specs map[string]any, tpls ...*specTemplate) []map[string]any {
	out := make([]map[string]any, 0, len(p.Plans))
	for _, pl := range p.Plans {
		final, _, why := purchaseQuote(ctx, c, p, pl.Cycle, specs, 1)
		if why != "" && len(tpls) > 0 {
			final, _, why = purchaseQuote(ctx, c, p, pl.Cycle, pricedDefaults(ctx, pl.ID, specs, tpls), 1)
		}
		if why != "" {
			continue
		}
		unit, n := cycleUnit(pl.Cycle)
		out = append(out, map[string]any{
			"id": pl.Cycle, "name": cycleZH[pl.Cycle], "cycle_time": n, "cycle_unit": unit, "cycle_amount": final,
		})
	}
	return out
}

// pricedDefaults 默认配置里落在没配价那一段的，换成方案里头一个配了价的取值；别的不动。
func pricedDefaults(ctx context.Context, planID int64, specs map[string]any, tpls []*specTemplate) map[string]any {
	type span struct {
		start decimal.Decimal
		end   decimal.NullDecimal
	}
	spans := map[string][]span{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT pi.spec_code, pt.tier_start, pt.tier_end FROM pricing_items pi JOIN pricing_tiers pt ON pt.pricing_item_id = pi.id
		WHERE pi.plan_id = $1 AND pi.price_type = 'tiered' AND COALESCE(pi.unit_price, 0) = 0 ORDER BY pt.tier_start`, planID)
	if err != nil {
		return specs
	}
	defer rows.Close()
	for rows.Next() {
		var spec string
		var s span
		if rows.Scan(&spec, &s.start, &s.end) == nil {
			spans[spec] = append(spans[spec], s)
		}
	}
	out := make(map[string]any, len(specs))
	for k, v := range specs {
		out[k] = v
	}
	for _, t := range tpls {
		ss := spans[t.Code]
		priced := func(v string) bool {
			q := money.Parse(v)
			for _, s := range ss {
				if !q.LessThan(s.start) && (!s.end.Valid || q.LessThan(s.end.Decimal)) {
					return true
				}
			}
			return false
		}
		cur := str(specs, t.Code)
		if q := money.Parse(cur); len(ss) == 0 || !q.IsPositive() || q.LessThan(ss[0].start) || priced(cur) {
			continue // 没按段计价的、不加的、前几个免费的、本来就有价的
		}
		if len(t.Options) == 0 {
			if out[t.Code] = ss[0].start.String(); priced(t.Min) {
				out[t.Code] = t.Min
			}
			continue
		}
		for _, o := range t.Options {
			if priced(o.Value) {
				out[t.Code] = o.Value
				break
			}
		}
	}
	return out
}

func cycleUnit(cycle string) (string, int) {
	switch cycle {
	case "hourly":
		return "hour", 1
	case "daily":
		return "day", 1
	case "monthly":
		return "month", 1
	case "quarterly":
		return "month", 3
	case "semi_annually":
		return "month", 6
	case "annually":
		return "year", 1
	case "biennially":
		return "year", 2
	case "triennially":
		return "year", 3
	}
	return "month", 1
}

// productItem 列表 / 详情共用的产品描述。
func productItem(p *productRow) map[string]any {
	price, cycle := "0", ""
	if len(p.Plans) > 0 {
		price, cycle = p.Plans[0].Price, p.Plans[0].Cycle
	}
	allowQty := 0
	if p.MaxQty == 0 || p.MaxQty > 1 {
		allowQty = 1
	}
	return map[string]any{
		"id": p.ID, "name": p.Name, "description": p.Description,
		"pay_type": "recurring_prepayment", "price": price, "cycle": cycleZH[cycle], "cycle_key": cycle,
		"auto_setup": 1, "cancel_control": 1, "allow_qty": allowQty, "qty_min": p.MinQty, "qty_max": p.MaxQty,
		"module": moduleName(), "res_module": moduleName(), "product_group_name": p.CategoryName, "gid": p.CategoryID,
		// 下面几个是给 10.7.x 看的「本商品可被代理」标记。10.7.2 加了「代理模式」
		// （only_api 接口代理 / sync 同步商品）并会私有校验商品是否支持，源码未公开，
		// 这里按魔方自己商品表里的同名字段一并给上，语义都是「可代理、走接口」。
		"type": "common", "agentable": 1, "hidden": 0, "api_type": "normal",
		"mode": "only_api", "support_mode": []string{"only_api", "sync"}, "upstream_version": 0,
	}
}

// applyPriceBasis 下游要 price_basis=agent（成本价/代理价）时，把 price 换成该代理商实际付的价。
// 不带身份（裸调目录）或要 standard 时保持标价。算不出来返回原因：不能把标价当成代理价报出去。
func applyPriceBasis(ctx context.Context, c *app.RequestContext, p *productRow, item map[string]any) (why string) {
	if ident(c) == nil || len(p.Plans) == 0 {
		return ""
	}
	if basis := str(form(c), "price_basis"); basis != "" && basis != "agent" {
		return ""
	}
	for i, pl := range p.Plans {
		final, _, no := quote(ctx, c, p, pl.Cycle, map[string]any{}, 1)
		if no != "" { // 这个周期算不出，报下一个周期的
			if why == "" {
				why = no
			}
			continue
		}
		item["price"] = final
		if _, has := item["product_price"]; has {
			item["product_price"] = final
		}
		if i > 0 {
			item["cycle"], item["cycle_key"] = cycleZH[pl.Cycle], pl.Cycle
			if _, has := item["billingcycle"]; has {
				item["billingcycle"], item["billingcycle_zh"] = localCycleToFinance(pl.Cycle), cycleZH[pl.Cycle]
			}
		}
		return ""
	}
	return why
}

// ProductList GET /zjmf/api/v1/product
func ProductList(ctx context.Context, c *app.RequestContext) {
	list := []map[string]any{}
	for _, p := range listProducts(ctx) {
		if len(p.Plans) == 0 {
			continue // 没有可下单周期的产品下游也用不了
		}
		item := productItem(p)
		if applyPriceBasis(ctx, c, p, item) != "" {
			continue // 算不出价的下游也下不了单，原因在日志里
		}
		list = append(list, item)
	}
	ok(c, map[string]any{"list": list, "count": len(list), "currency_code": "CNY"})
}

func productIDParam(c *app.RequestContext) int64 {
	n, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return n
}

// ProductDetail GET /zjmf/api/v1/product/:id
func ProductDetail(ctx context.Context, c *app.RequestContext) {
	p := loadProduct(ctx, productIDParam(c))
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	item := productItem(p)
	if why := applyPriceBasis(ctx, c, p, item); why != "" {
		fail(c, why)
		return
	}
	ok(c, map[string]any{"product": item, "self_defined_field": productCustomFields(ctx, p.ID)})
}

// ProductResource GET /zjmf/api/v1/product/:id/resource
//
// 告诉下游用它自带的「通用产品」模块（idcsmart_common）承接。10.7.x 的判定顺序
// （UpstreamLogic::upstreamProductDownloadResource）：
//
//  1. data.url 为空 → 直接 400「该商品不支持以接口代理」——所以 url 必须非空
//  2. 下游本地有该模块且我们报的版本不高于它 → 返回成功，**不会下载**
//  3. 否则（本地没有 / 我们报得更高）才去下载 url
//
// 我们并不分发魔方的模块，所以版本报得足够低（默认 2.1.0，10.4.6 自带同版本、
// 10.7.x 自带 4.x），走的永远是第 2 步；url 只是用来通过第 1 步的判定。
func ProductResource(ctx context.Context, c *app.RequestContext) {
	if loadProduct(ctx, productIDParam(c)) == nil {
		fail(c, "product_not_found")
		return
	}
	ok(c, map[string]any{
		"module": moduleName(), "version": moduleVer(), "url": moduleZipURL(c),
		// 声明本商品两种代理模式都支持
		"mode": "only_api", "support_mode": []string{"only_api", "sync"}, "agentable": 1,
	})
}

// UpgradeProduct GET /zjmf/api/v1/product/:id/upgrade_product
//
// 「本商品可升降级到哪些商品」。本平台的升降级是**同一商品内改规格**（UpgradeServiceInstance
// 走 specs），没有跨商品的升级链，所以回空列表——下游对空列表的处理就是「没有可升级商品」。
func UpgradeProduct(ctx context.Context, c *app.RequestContext) {
	if loadProduct(ctx, productIDParam(c)) == nil {
		fail(c, "product_not_found")
		return
	}
	ok(c, map[string]any{"list": []any{}})
}

// PluginResource GET /zjmf/api/v1/product/:id/plugin_resource
//
// 10.7.x 在 resource 之后还会拉一次「商品需要的插件」。本平台不分发魔方插件，回空即可
// （下游对空 data 的处理就是直接成功）。
func PluginResource(ctx context.Context, c *app.RequestContext) {
	ok(c, map[string]any{"plugin": []any{}})
}

// ---- 配置项（下游 idcsmart_common 模块的 reserver 接口）----

type specTemplate struct {
	ID        int64
	Name      string
	Code      string
	InputType string
	Unit      string
	Min, Max  string
	Default   string
	Options   []specOption
}

type specOption struct {
	Label string
	Value string
}

func loadSpecs(ctx context.Context, productID int64) []*specTemplate {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, name, COALESCE(code, ''), COALESCE(input_type, ''), COALESCE(unit, ''), COALESCE(min_value::text, ''), COALESCE(max_value::text, ''), COALESCE(default_value::text, '')
		  FROM spec_templates WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL ORDER BY sort_order, id`, productID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*specTemplate
	byID := map[int64]*specTemplate{}
	var ids []int64
	for rows.Next() {
		t := &specTemplate{}
		if rows.Scan(&t.ID, &t.Name, &t.Code, &t.InputType, &t.Unit, &t.Min, &t.Max, &t.Default) != nil {
			continue
		}
		if t.Code == "" {
			t.Code = "spec_" + strconv.FormatInt(t.ID, 10)
		}
		out = append(out, t)
		byID[t.ID] = t
		ids = append(ids, t.ID)
	}
	if len(ids) == 0 {
		return out
	}
	orows, err := globals.DB.Pool.Query(ctx, `SELECT template_id, COALESCE(label, ''), COALESCE(value::text, '') FROM spec_options
		WHERE template_id = ANY($1) AND status = 1 ORDER BY sort_order, id`, ids)
	if err != nil {
		return out
	}
	defer orows.Close()
	for orows.Next() {
		var tid int64
		var o specOption
		if orows.Scan(&tid, &o.Label, &o.Value) == nil {
			if t := byID[tid]; t != nil {
				if o.Label == "" {
					o.Label = o.Value
				}
				t.Options = append(t.Options, o)
			}
		}
	}
	return out
}

func configOptionsPayload(ctx context.Context, c *app.RequestContext, p *productRow) map[string]any {
	specs := loadSpecs(ctx, p.ID)
	opts := make([]map[string]any, 0, len(specs))
	defaults := map[string]any{}
	for _, t := range specs {
		item := map[string]any{"id": t.Code, "option_name": t.Name, "option_type": "dropdown", "subs": []map[string]any{}}
		subs := make([]map[string]any, 0, len(t.Options))
		if len(t.Options) > 0 {
			for _, o := range t.Options {
				subs = append(subs, map[string]any{"id": o.Value, "option_name": o.Label, "qty_min": 0, "qty_max": 0})
			}
			if t.Default != "" {
				defaults[t.Code] = t.Default
			} else {
				defaults[t.Code] = t.Options[0].Value
			}
		} else {
			// 数值型规格：一条可填数量的子项
			item["option_type"] = "quantity"
			subs = append(subs, map[string]any{"id": t.Code, "option_name": t.Name, "qty_min": t.Min, "qty_max": t.Max, "unit": t.Unit})
			if t.Default != "" {
				defaults[t.Code] = t.Default
			}
		}
		item["subs"] = subs
		opts = append(opts, item)
	}
	allowQty := 0
	if p.MaxQty == 0 || p.MaxQty > 1 {
		allowQty = 1
	}
	return map[string]any{
		"common_product": map[string]any{"allow_qty": allowQty, "order_page_description": p.Description, "qty_min": p.MinQty, "qty_max": p.MaxQty},
		"configoptions":  opts,
		"cycles":         []any{},
		"custom_cycles":  customCycles(ctx, c, p, defaults, specs...),
	}
}

// ConfigOption GET /zjmf/console/v1/reidcsmart_common/product/:id/configoption
func ConfigOption(ctx context.Context, c *app.RequestContext) {
	p := loadProduct(ctx, productIDParam(c))
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	ok(c, configOptionsPayload(ctx, c, p))
}

// specsFromConfig 把下游传来的 config_options 变成本平台 specs（去掉 cycle/qty 这类控制字段）。
func specsFromConfig(cfg map[string]any) (specs map[string]any, cycle string) {
	specs = map[string]any{}
	for k, v := range cfg {
		switch k {
		case "cycle", "qty", "billing_cycle", "host", "password", "promo_code", "event_promotion":
			continue // 控制字段 / 下游自己的东西，不是规格
		}
		specs[k] = v
	}
	cycle = str(cfg, "cycle")
	if cycle == "" {
		cycle = str(cfg, "billing_cycle")
	}
	if z := cycleFromZH(cycle); z != "" {
		cycle = z
	}
	return specs, strings.TrimSpace(cycle)
}

// Calculate POST /zjmf/console/v1/reidcsmart_common/product/:id/configoption/calculate
func Calculate(ctx context.Context, c *app.RequestContext) {
	p := loadProduct(ctx, productIDParam(c))
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	f := form(c)
	cfg := sub(f, "config_options")
	specs, cycle := specsFromConfig(cfg)
	if cycle == "" {
		cycle = p.firstCycle()
	}
	if cycleCode(cycle) == 0 {
		fail(c, "cycle_not_supported")
		return
	}
	qty := int(num(f, "qty"))
	if qty <= 0 {
		qty = 1
	}
	if why := stoppedSpec(ctx, p, specs); why != "" {
		fail(c, why)
		return
	}
	final, base, why := purchaseQuote(ctx, c, p, cycle, specs, qty)
	if why != "" {
		fail(c, why)
		return
	}
	ok(c, map[string]any{
		"price":         final,
		"price_total":   money.MulInt(final, int64(qty)),
		"renew_price":   final,
		"base_price":    base,
		"duration":      cycleDuration(cycle),
		"billing_cycle": cycleZH[cycle],
		"cycle":         cycle,
		"description":   p.Description,
		"preview":       []any{}, // 下游会无条件 foreach，必须是数组
		"discount":      "0.00",
		"order_item":    []any{},
		"custom_cycles": customCycles(ctx, c, p, specs),
		"cycles":        []any{},
	})
}

// moduleZipURL 模块包地址：仅用于让下游的「有没有包」判定通过（见 ProductResource 注释）。
// 正常流程走不到下载；真去下载时这个地址会 404，下游会明确报「资源下载失败」，
// 那种情况本来就得由对方自己安装通用产品(reserver)模块。
func moduleZipURL(c *app.RequestContext) string {
	scheme := strings.ToLower(strings.TrimSpace(string(c.GetHeader("X-Forwarded-Proto"))))
	if scheme == "" {
		scheme = strings.ToLower(string(c.URI().Scheme()))
		if scheme == "" {
			scheme = "http"
		}
	}
	host := string(c.Host())
	if fh := strings.TrimSpace(string(c.GetHeader("X-Forwarded-Host"))); fh != "" {
		host = fh
	}
	return scheme + "://" + host + "/zjmf/reserver/" + moduleName() + ".zip"
}

// productCustomFields 商品的自定义字段（下游订购页要客户填，下单时按字段 id 传回来）。
//
// 目前只有从魔方迁移过来的商品带这些定义（存在 products.extra.custom_fields），
// 本平台自建商品暂时没有这个概念，回空数组即可。
func productCustomFields(ctx context.Context, productID int64) []map[string]any {
	out := []map[string]any{}
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(extra->'custom_fields', '[]'::jsonb)::text FROM products WHERE id = $1`, productID).Scan(&raw); err != nil {
		return out
	}
	var list []map[string]any
	if sonic.Unmarshal([]byte(raw), &list) != nil {
		return out
	}
	for _, f := range list {
		id := anyInt(f["SrcID"])
		if id == 0 {
			id = anyInt(f["id"])
		}
		name := str(f, "Name")
		if name == "" {
			name = str(f, "name")
		}
		if id == 0 || name == "" {
			continue
		}
		typ := str(f, "Type")
		if typ == "" {
			typ = str(f, "type")
		}
		if typ == "" {
			typ = "text"
		}
		required := 0
		if b, _ := f["Required"].(bool); b {
			required = 1
		}
		desc := str(f, "Description")
		if desc == "" {
			desc = str(f, "description")
		}
		opts := str(f, "Options")
		if opts == "" {
			opts = str(f, "field_option")
		}
		out = append(out, map[string]any{
			"id": id, "field_name": name, "field_type": typ, "description": desc,
			"regexpr": "", "field_option": opts, "is_required": required, "show_client_host_list": 0,
		})
	}
	return out
}

func anyInt(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	}
	return 0
}
