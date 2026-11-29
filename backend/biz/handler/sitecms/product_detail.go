// 官网商品详情（匿名可读）。
//
// 官网上点一个商品要能直接看到它的规格、周期、价格，不能先逼人登录——
// 那是用户最容易流失的一步。但 /api/v1/products/:id 是完整商品表，里面混着
// 内部和测试商品，不能匿名开放。这里只放开**官网白名单里的商品**：
// 白名单就是运营在后台勾选的"愿意公开展示"的集合，不在里面的一律 404，
// 和不存在的商品无差别。
//
// 试算同理：/pricing/calculate 要登录，这里提供只对白名单商品生效的匿名试算，
// 内部直接复用计价服务，匿名时不带身份折扣，所以官网价永远 ≥ 登录后价格。

package sitecms

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"google.golang.org/protobuf/types/known/structpb"
)

type siteSpecOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type siteSpec struct {
	Code         string           `json:"code"`
	Name         string           `json:"name"`
	InputType    string           `json:"input_type"`
	Unit         string           `json:"unit"`
	Required     bool             `json:"required"`
	MinValue     string           `json:"min_value"`
	MaxValue     string           `json:"max_value"`
	Step         string           `json:"step"`
	DefaultValue string           `json:"default_value"`
	Options      []siteSpecOption `json:"options"`
	When         map[string]any   `json:"when,omitempty"`
}

type sitePlan struct {
	Id          int64  `json:"id"`
	Name        string `json:"name"`
	Cycle       string `json:"cycle"`       // monthly / annually ...
	CycleCode   int32  `json:"cycle_code"`  // 下单/试算接口用的枚举
	CycleLabel  string `json:"cycle_label"` // 月 / 年
	Price       string `json:"price"`
	BillingType int32  `json:"billing_type"`
}

type siteProductDetail struct {
	Product homeProductItem `json:"product"`
	Specs   []siteSpec      `json:"specs"`
	Plans   []sitePlan      `json:"plans"`
}

// whitelistedProductIDs 官网上展示着的全部商品 id。分类没显式勾商品时
// 按分类自动取的、没配分类时按一级分类自动取的、「最新产品」里的，都算公开的——
// 它们已经在官网上展示了。
func whitelistedProductIDs(ctx context.Context) map[int64]bool {
	out := map[int64]bool{}
	hp := cachedHomeProducts(ctx)
	if hp == nil {
		return out
	}
	for _, c := range hp.Categories {
		for _, p := range c.Products {
			out[p.Id] = true
		}
	}
	if hp.Hot != nil {
		for _, p := range hp.Hot.Products {
			out[p.Id] = true
		}
	}
	for _, p := range hp.Featured {
		out[p.Id] = true
	}
	for _, p := range hp.Latest {
		out[p.Id] = true
	}
	return out
}

func sitePublicProductID(ctx context.Context, c *app.RequestContext) (int64, bool) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return 0, false
	}
	return id, whitelistedProductIDs(ctx)[id]
}

// PublicProductDetail GET /api/v1/site/products/:id
func PublicProductDetail(ctx context.Context, c *app.RequestContext) {
	id, ok := sitePublicProductID(ctx, c)
	if !ok {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	items := productsByIDs(ctx, []int64{id})
	if len(items) == 0 {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	d := &siteProductDetail{Product: items[0], Specs: []siteSpec{}, Plans: []sitePlan{}}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, code, name, input_type, COALESCE(unit,''), COALESCE(required,true),
		       COALESCE(min_value::text,''), COALESCE(max_value::text,''), COALESCE(step::text,''),
		       COALESCE(default_value,''), depends_on
		FROM spec_templates
		WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL
		ORDER BY sort_order ASC, id ASC`, id)
	if err == nil {
		type row struct {
			id int64
			s  siteSpec
		}
		var specs []row
		for rows.Next() {
			var r row
			if rows.Scan(&r.id, &r.s.Code, &r.s.Name, &r.s.InputType, &r.s.Unit, &r.s.Required,
				&r.s.MinValue, &r.s.MaxValue, &r.s.Step, &r.s.DefaultValue, &r.s.When) == nil {
				r.s.MinValue, r.s.MaxValue, r.s.Step = trimPrice(r.s.MinValue), trimPrice(r.s.MaxValue), trimPrice(r.s.Step)
				r.s.Options = []siteSpecOption{}
				specs = append(specs, r)
			}
		}
		rows.Close()
		for i := range specs {
			orows, err := globals.DB.Pool.Query(ctx, `
				SELECT label, value FROM spec_options
				WHERE template_id = $1 AND status = 1
				ORDER BY sort_order ASC, id ASC`, specs[i].id)
			if err != nil {
				continue
			}
			for orows.Next() {
				var o siteSpecOption
				if orows.Scan(&o.Label, &o.Value) == nil {
					specs[i].s.Options = append(specs[i].s.Options, o)
				}
			}
			orows.Close()
			d.Specs = append(d.Specs, specs[i].s)
		}
	}

	prows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, name, COALESCE(billing_cycle,''), base_price::text, COALESCE(billing_type,'')
		FROM pricing_plans
		WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL
		ORDER BY base_price ASC, id ASC`, id)
	if err == nil {
		for prows.Next() {
			var p sitePlan
			var price, bt string
			if prows.Scan(&p.Id, &p.Name, &p.Cycle, &price, &bt) == nil {
				p.Price = trimPrice(price)
				p.CycleLabel = cycleLabel(p.Cycle)
				p.CycleCode = siteCycleCode(p.Cycle)
				p.BillingType = siteBillingType(bt)
				d.Plans = append(d.Plans, p)
			}
		}
		prows.Close()
	}
	utils.Ok(ctx, c, code.Success, d)
}

type siteQuoteReq struct {
	Specs        map[string]any `json:"specs"`
	BillingCycle int32          `json:"billing_cycle"`
	Quantity     int32          `json:"quantity"`
}

// PublicProductQuote POST /api/v1/site/products/:id/quote  匿名试算（仅白名单商品）
func PublicProductQuote(ctx context.Context, c *app.RequestContext) {
	id, ok := sitePublicProductID(ctx, c)
	if !ok {
		c.AbortWithStatus(consts.StatusNotFound)
		return
	}
	var req siteQuoteReq
	if len(c.Request.Body()) > 0 {
		if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	if req.Quantity <= 0 {
		req.Quantity = 1
	}
	if req.Quantity > 99 {
		req.Quantity = 99
	}
	if req.Specs == nil {
		req.Specs = map[string]any{}
	}
	specs, err := structpb.NewStruct(req.Specs)
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 计费类型按商品启用方案来；官网只卖预付，没有方案就按预付试算（服务层会报方案未启用）。
	//
	// 排序必须和 ResolvePlan 同口径（priority DESC, id ASC）：这里原本取 base_price
	// 最低的那张方案的 billing_type，而下单侧 ResolvePlan 取的是 priority 最高的那张 ——
	// 商品同时挂 postpaid 小时方案（便宜）和 prepaid 月付方案（priority 高）时，
	// 试算按 postpaid 报价，下单落 prepaid，官网页面上的价和成交价对不上。
	billingType := int32(1)
	var bt string
	if globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(billing_type,'') FROM pricing_plans
		WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL ORDER BY priority DESC, id ASC LIMIT 1`, id).Scan(&bt) == nil {
		if v := siteBillingType(bt); v > 0 {
			billingType = v
		}
	}
	cycle := req.BillingCycle
	qty := req.Quantity
	resp, ret := pricing_service.Get().CalculatePrice(ctx, c, &pricing.CalculatePriceReq{
		ProductId: id, Specs: specs, BillingType: billingType, BillingCycle: &cycle, Quantity: &qty,
	})
	utils.Ok(ctx, c, ret, resp)
}

// siteCycleCode 官网展示用的周期编号，口径与下单侧完全一致。
//
// 这里原本自带一份映射，把 biennially/triennially 编成 5/6，而下单侧的 5 是
// hourly —— 官网详情页给按两年付的方案渲染出 cycle_code=5 的下单按钮，
// 点进去下单就变成了「按小时付费」。整型编号只认 pricing_service 那一张表
// （CycleCodeLoose 顺带认 "月"/"year" 这类模板里手填的写法）；
// biennially/triennially 没有整型编号，回 0，前端据此不渲染下单入口。
func siteCycleCode(s string) int32 {
	return pricing_service.CycleCodeLoose(s)
}

func siteBillingType(s string) int32 {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "prepaid", "1":
		return 1
	case "postpaid", "2":
		return 2
	case "one_time", "3":
		return 3
	}
	return 0
}
