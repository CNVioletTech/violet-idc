package zjmfcompat

// 老财务协议面：魔方财务 3.x 站、以及把供应商类型选成「finance（魔方财务）」的魔方 v10 站，
// 用这一套接口从本平台进货。协议见 docs/interop-zjmf-protocol.md §8.2（v10 finance 分支逐条核过）
// 与 plugins/provisioner/mofang_finance.go（作为客户端在用户真实 3.7.6 站上跑通过）。
//
// 与 v10 面共用：登录身份（用户名 + API secret）、JWT、主机 id = 首购订单 id、订单 extra.zjmf、回推轮询。
// 不同点：登录路径 /zjmf_api_login 且 jwt 在顶层；周期用 WHMCS 风格键（monthly/semiannually/...）；
// 结算后是「账单」（invoiceid，这里 = 订单 id），支付叫 apply_credit，成功码 1001；
// 回推是 md5 签名的表单 POST {下游}/api/host/sync，不用 RSA。

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	statusFinPaid = 1001 // 老财务：支付/结算完成
	// 下游会拿它与本地货币比对（3.x 后台「导入商品」缺了就弹「上游货币代码为空」）；本平台目前只有 CNY
	financeCurrency = "CNY"
)

// financeCycleToLocal WHMCS 风格周期键（老财务）→ 本平台周期名；也认中文。
func financeCycleToLocal(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "monthly", "month":
		return "monthly"
	case "quarterly", "quarter":
		return "quarterly"
	case "semiannually", "semi_annually", "semi-annually", "halfyear":
		return "semi_annually"
	case "annually", "yearly", "year":
		return "annually"
	case "biennially":
		return "biennially"
	case "triennially":
		return "triennially"
	case "hourly", "hour":
		return "hourly"
	}
	return cycleFromZH(k)
}

func localCycleToFinance(c string) string {
	if c == "semi_annually" {
		return "semiannually"
	}
	return c
}

func finOK(c *app.RequestContext, extra map[string]any) {
	body := map[string]any{"status": 200, "msg": "ok"}
	for k, v := range extra {
		body[k] = v
	}
	dropServiceBody(c)
	c.JSON(200, body)
}

func finStatus(c *app.RequestContext, status int, msg string, extra map[string]any) {
	body := map[string]any{"status": status, "msg": msg}
	for k, v := range extra {
		body[k] = v
	}
	dropServiceBody(c)
	c.JSON(200, body)
}

// FinanceLogin POST /zjmf/zjmf_api_login → {status:200, jwt}（jwt 在顶层）
func FinanceLogin(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	id, ok := authenticate(ctx, str(f, "username"), str(f, "password"))
	if !ok {
		fail(c, "api_account_or_password_error")
		return
	}
	tok, err := issueJWT(id)
	if err != nil {
		fail(c, "token_issue_failed")
		return
	}
	finOK(c, map[string]any{"jwt": tok, "data": map[string]any{"jwt": tok}})
}

// ---- 商品 ----

// financeProductItem 字段照真 3.7.6 的 /api/product/list（2026-09-01 实抓）：
// id/type/gid/name/description/pay_method/pay_type/api_type/stock_control/qty/product_price/setup_fee/billingcycle/billingcycle_zh/price/cycle
func financeProductItem(p *productRow) map[string]any {
	item := productItem(p)
	item["pay_type"] = "recurring_prepayment"
	item["pay_method"] = "prepayment"
	item["type"] = "common"
	item["api_type"] = "normal"
	item["module"] = financeModule()
	item["stock_control"] = 0
	item["qty"] = 0
	item["tax"] = 0
	item["setup_fee"] = "0.00"
	item["ontrial"] = 0
	if len(p.Plans) > 0 {
		item["billingcycle"] = localCycleToFinance(p.Plans[0].Cycle)
		item["billingcycle_zh"] = cycleZH[p.Plans[0].Cycle]
		item["product_price"] = p.Plans[0].Price
	}
	return item
}

// FinanceCartAll GET /zjmf/cart/all → data.products[{id:分组, name, products:[{id,type,name,description}]}]（3.x 下游加供应商时会拉一次）
func FinanceCartAll(ctx context.Context, c *app.RequestContext) {
	groups := []map[string]any{}
	index := map[int64]int{}
	count := 0
	for _, p := range listProducts(ctx) {
		if len(p.Plans) == 0 {
			continue
		}
		gi, ok := index[p.CategoryID]
		if !ok {
			gi = len(groups)
			index[p.CategoryID] = gi
			name := p.CategoryName
			if name == "" {
				name = "默认分组"
			}
			groups = append(groups, map[string]any{"id": p.CategoryID, "name": name, "products": []map[string]any{}})
		}
		items := groups[gi]["products"].([]map[string]any)
		groups[gi]["products"] = append(items, map[string]any{"id": p.ID, "type": "common", "name": p.Name, "description": p.Description})
		count++
	}
	// currency 必须有：3.x 后台「导入商品」用它和本地货币比对，缺了就弹「上游货币代码为空」
	ok(c, map[string]any{"products": groups, "count": count, "currency": financeCurrency})
}

// FinanceProInfo GET /zjmf/api/product/proinfo → data.info[] + currency
//
// 3.x 后台「导入商品」拉的库存/版本信息。本平台不做库存管控，stock_control=0、qty 给 0（不限）。
func FinanceProInfo(ctx context.Context, c *app.RequestContext) {
	want := wantedPIDs(c)
	info := []map[string]any{}
	for _, p := range financeProducts(ctx, want) {
		info = append(info, map[string]any{
			"id": p.ID, "name": p.Name, "location_version": 1, "stock_control": 0, "qty": 0,
		})
	}
	ok(c, map[string]any{"info": info, "currency": financeCurrency})
}

// wantedPIDs 表单里的 pids[0]=8&pids[1]=9…；空 = 全部。
func wantedPIDs(c *app.RequestContext) map[int64]bool {
	f := form(c)
	out := map[int64]bool{}
	add := func(v any) {
		if n, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64); n > 0 {
			out[n] = true
		}
	}
	switch v := f["pids"].(type) {
	case map[string]any:
		for _, item := range v {
			add(item)
		}
	case []any:
		for _, item := range v {
			add(item)
		}
	case string:
		for _, item := range strings.Split(v, ",") {
			add(item)
		}
	}
	if id := str(f, "id"); id != "" {
		add(id)
	}
	return out
}

// financeProducts 上架且可下单的商品，按 pids 过滤（空 = 全部）。
func financeProducts(ctx context.Context, want map[int64]bool) []*productRow {
	var out []*productRow
	if len(want) == 1 {
		for id := range want {
			if p := loadProduct(ctx, id); p != nil && len(p.Plans) > 0 {
				out = append(out, p)
			}
		}
		return out
	}
	for _, p := range listProducts(ctx) {
		if len(p.Plans) == 0 || (len(want) > 0 && !want[p.ID]) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// financePricingRow 老财务的 product_pricings 行：每个周期一列，-1.00 = 该周期不可用。
// financeCycleCols 老财务价格表的周期列（-1.00 = 该周期不可用）。
var financeCycleCols = []string{"onetime", "hour", "day", "ontrial", "monthly", "quarterly", "semiannually",
	"annually", "biennially", "triennially", "fourly", "fively", "sixly", "sevenly", "eightly", "ninely", "tenly"}

func financePricingRow(p *productRow) map[string]any {
	row := map[string]any{"id": p.ID, "type": "product", "currency": 1, "relid": p.ID}
	for _, col := range financeCycleCols {
		row[col] = "-1.00"
	}
	for _, col := range []string{"osetupfee", "hsetupfee", "dsetupfee", "ontrialfee", "msetupfee", "qsetupfee",
		"ssetupfee", "asetupfee", "bsetupfee", "tsetupfee", "foursetupfee", "fivesetupfee", "sixsetupfee",
		"sevensetupfee", "eightsetupfee", "ninesetupfee", "tensetupfee"} {
		row[col] = "0.00"
	}
	for _, pl := range p.Plans {
		col := localCycleToFinance(pl.Cycle)
		if col == "hourly" {
			col = "hour"
		}
		if _, known := row[col]; known {
			row[col] = money.Normalize(pl.Price)
		}
	}
	return row
}

// FinanceProDetail GET /zjmf/api/product/prodetail?pids[0]=…
//
// 3.x 后台「导入商品」拿它建本地商品副本：data.detail 是**以商品 id 为键**的对象，
// 值是一整行商品记录（真站 112 个字段）。这里给出下游会用到的那些，其余留默认值。
func FinanceProDetail(ctx context.Context, c *app.RequestContext) {
	detail := map[string]any{}
	for _, p := range financeProducts(ctx, wantedPIDs(c)) {
		cycle, price := "", "0.00"
		if len(p.Plans) > 0 {
			cycle, price = localCycleToFinance(p.Plans[0].Cycle), p.Plans[0].Price
		}
		row := map[string]any{
			"id": p.ID, "type": "common", "gid": p.CategoryID, "name": p.Name, "description": p.Description,
			"host":      `{"show":"1","modify":0,"prefix":"","rule":{"upper":"0","lower":"1","num":"1","len_num":"10"}}`,
			"password":  `{"show":"1","modify":0,"rule":{"len_num":"12","upper":"1","lower":"1","num":"1","special":"0"}}`,
			"is_domain": 0, "hidden": 0, "show_domain_options": 0, "welcome_email": 0,
			"stock_control": 0, "qty": 0, "prorata_billing": 0, "prorata_date": 0, "prorata_charge_next_month": 0,
			"pay_type":    `{"pay_type":"recurring","pay_hour_cycle":"720","pay_day_cycle":"30","pay_ontrial_status":0}`,
			"pay_method":  "prepayment",
			"allow_qty":   1,
			"auto_setup":  "payment",
			"server_type": "", "server_group": 0,
			"recurring_cycles": 0, "auto_terminate_days": 0, "auto_terminate_email": 0,
			"billing_cycle_upgrade": "", "upgrade_email": 0, "down_configoption_refund": 0,
			"overages_enabled": "", "overages_disk_limit": 0, "overages_bw_limit": 0,
			"overages_disk_price": "0.0000", "overages_bw_price": "0.0000",
			"tax": 0, "affiliateonetime": 0, "affiliate_pay_type": "default", "affiliate_pay_amount": "0.00",
			"order": 0, "retired": 0, "is_featured": 0, "create_time": 0, "update_time": 0,
			"auto_create_config_options": 0, "groupid": 0, "api_type": "normal", "location_version": 1,
			"upstream_version": 0, "upstream_price_type": "percent", "upstream_price_value": "100.00",
			"zjmf_api_id": 0, "upstream_pid": 0, "is_truename": 0, "p_uid": 0, "rate": "1.00", "clientscount": 0,
			"cancel_control": 1, "upstream_qty": 0, "upstream_stock_control": 0, "upstream_auto_setup": "",
			"upstream_ontrial_status": 0, "upstream_price": price, "upstream_cycle": cycle,
			"customfields": []any{}, "advanced": []any{}, "config_links": []any{},
			"config_groups":    financeConfigGroups(ctx, p),
			"product_pricings": []map[string]any{financePricingRow(p)},
		}
		for i := 1; i <= 24; i++ {
			row["config_option"+strconv.Itoa(i)] = ""
		}
		detail[strconv.FormatInt(p.ID, 10)] = row
	}
	ok(c, map[string]any{"detail": detail, "currency": financeCurrency})
}

// FinanceOnTrialMax GET /zjmf/cart/ontrialmax?pid= → data.product（试用额度，本平台没有试用 → 空数组）
func FinanceOnTrialMax(ctx context.Context, c *app.RequestContext) {
	finOK(c, map[string]any{"data": map[string]any{"product": []any{}}, "is_aff": "0"})
}

// FinanceStockControl GET /zjmf/cart/stock_control?pid= → data.product{qty, stock_control, hidden}
//
// 商品详情页会拉它判断库存；本平台不做库存管控 → stock_control=0。
func FinanceStockControl(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	pid := num(f, "pid")
	if pid == 0 {
		pid = num(f, "id")
	}
	hidden := 1
	if pid > 0 && loadProduct(ctx, pid) != nil {
		hidden = 0
	}
	finOK(c, map[string]any{"data": map[string]any{"product": map[string]any{"qty": 0, "stock_control": 0, "hidden": hidden}}, "is_aff": "0"})
}

// FinanceUserInfo GET /zjmf/user_info → 顶层 user{...}（字段名照真 3.7.6 实抓，敏感字段留空）
func FinanceUserInfo(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	var balance, email, phone, created string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, id.TenantID).Scan(&balance)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(email, ''), COALESCE(phone, ''), to_char(created_at, 'YYYY-MM-DD HH24:MI:SS') FROM users WHERE id = $1`, id.UserID).Scan(&email, &phone, &created)
	var createdUnix int64
	if t, err := time.Parse("2006-01-02 15:04:05", created); err == nil {
		createdUnix = t.Unix()
	}
	c.JSON(200, map[string]any{
		"status": 200, "msg": "ok",
		"allow_resource_api": true, "allow_second_verify": 0, "certifi_open": "0",
		"user": map[string]any{
			"id": id.UserID, "username": id.Username, "usertype": 1, "companyname": "", "groupid": 0,
			"email": email, "phonenumber": phone, "country": "中国", "language": "zh-cn",
			"currency": 1, "credit": money.Normalize(balance), "is_open_credit_limit": 0, "api_open": 1,
			"status": 1, "second_verify": 0, "is_password": 1, "create_time": createdUnix,
			"certifi": map[string]any{"name": "", "status": 1, "auth_fail": "", "type": ""},
		},
		"customs": []any{}, "gateways": []any{}, "developer": []any{},
		"client_group": map[string]any{"group_name": "代理商", "group_colour": "#0D1A3A"},
	})
}

// FinanceCartCredit GET /zjmf/cart/credit → data.credit + currency
func FinanceCartCredit(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	var balance string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, id.TenantID).Scan(&balance); err != nil {
		balance = "0"
	}
	body := map[string]any{"status": 200, "msg": "ok", "is_aff": "0",
		"data": map[string]any{"credit": money.Normalize(balance), "currency": map[string]any{"id": 1, "code": "CNY", "prefix": "¥", "suffix": "元"}}}
	c.JSON(200, body)
}

// FinanceProductList GET /zjmf/api/product/list（无鉴权）
func FinanceProductList(ctx context.Context, c *app.RequestContext) {
	list := []map[string]any{}
	for _, p := range listProducts(ctx) {
		if len(p.Plans) == 0 {
			continue
		}
		item := financeProductItem(p)
		if applyPriceBasis(ctx, c, p, item) != "" {
			continue
		}
		list = append(list, item)
	}
	ok(c, map[string]any{"list": list, "count": len(list), "currency_code": financeCurrency, "currency": financeCurrency})
}

// FinanceProductDetail GET /zjmf/api/product/:id
func FinanceProductDetail(ctx context.Context, c *app.RequestContext) {
	// /api/product/proinfo 与 /api/product/{id} 同一层，hertz 路由不允许静态段与 :id 并存，这里分派
	switch c.Param("id") {
	case "proinfo": // 与 /api/product/{id} 同一层，hertz 不允许静态段与 :id 并存，这里分派
		FinanceProInfo(ctx, c)
		return
	case "prodetail":
		FinanceProDetail(ctx, c)
		return
	}
	p := loadProduct(ctx, productIDParam(c))
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	item := financeProductItem(p)
	if why := applyPriceBasis(ctx, c, p, item); why != "" {
		fail(c, why)
		return
	}
	fields := productCustomFields(ctx, p.ID)
	item["customfields"] = fields
	ok(c, map[string]any{"product": item, "customfields": fields, "currency": financeCurrency, "currency_code": financeCurrency})
}

// FinanceProductResource GET /zjmf/api/product/:id/resource
func FinanceProductResource(ctx context.Context, c *app.RequestContext) {
	if loadProduct(ctx, productIDParam(c)) == nil {
		fail(c, "product_not_found")
		return
	}
	ok(c, map[string]any{"module": financeModule(), "version": moduleVer(), "url": moduleZipURL(c)})
}

// 老财务的配置项字段名必须**和它自己的表列完全一致**：下游导入时会拿返回的键直接插库，
// 多一个它没有的键就报 fields not exists（实测多给了个 key 就炸）。下面两套形状分别照
// 真 3.7.6 的 /api/product/prodetail（config_groups，入库用）与 /cart/set_config（订购页渲染用）。
//
// option_type：1 下拉 / 2 单选 / 3 是否 / 4 数量（与 shd_config_options 一致）。
// 我们的规格模板有选项的 → 下拉；纯数值的（CPU/内存/带宽这类）→ 数量型，带上下限与单位。
func specOptionType(t *specTemplate) int {
	if len(t.Options) > 0 {
		return 1
	}
	return 4
}

// configGroupOption prodetail.config_groups[].options[]：下游按这些键建本地配置项，字段不能多。
func configGroupOption(groupID int64, idx int, t *specTemplate, cycles []string) map[string]any {
	subs := []map[string]any{}
	sub := func(id int64, name string, qtyMin, qtyMax float64, sortOrder int) map[string]any {
		return map[string]any{
			"id": id, "config_id": t.ID, "qty_minimum": qtyMin, "qty_maximum": qtyMax,
			"option_name": name, "sort_order": sortOrder, "hidden": 0, "upstream_id": 0,
			"linkage_pid": 0, "linkage_top_pid": 0, "linkage_level": "0", "copy_id": 0,
			"pricings": []map[string]any{configPricingRow(id, cycles)},
		}
	}
	if len(t.Options) > 0 {
		for i, o := range t.Options {
			subs = append(subs, sub(t.ID*1000+int64(i)+1, o.Label, 0, 0, i))
		}
	} else {
		subs = append(subs, sub(t.ID*1000+1, t.Name, numOrZero(t.Min), numOrZero(t.Max), 0))
	}
	return map[string]any{
		"id": t.ID, "gid": groupID, "option_name": t.Name, "option_type": specOptionType(t),
		"qty_minimum": numOrZero(t.Min), "qty_maximum": numOrZero(t.Max),
		"order": idx, "hidden": 0, "upgrade": 0, "upstream_id": 0, "auto": 0,
		"is_discount": 1, "notes": "", "is_rebate": 0, "qty_stage": 0, "unit": t.Unit,
		"senior": 0, "linkage_pid": 0, "linkage_top_pid": 0, "linkage_level": "0", "copy_id": 0,
		"sub": subs,
	}
}

// configPricingRow 配置项价格行：本平台的配置项不单独计价（价格由算价接口整体给出），
// 商品支持的周期给 0.00，其余 -1.00（老财务用 -1 表示该周期不可用）。
func configPricingRow(relID int64, cycles []string) map[string]any {
	row := map[string]any{"id": relID, "type": "configoptions", "currency": 1, "relid": relID}
	for _, col := range financeCycleCols {
		row[col] = "-1.00"
	}
	for _, c := range cycles {
		if _, known := row[c]; known {
			row[c] = "0.00"
		}
	}
	return row
}

// setConfigOption cart/set_config.option[]：订购页渲染用（不入库）。
func setConfigOption(productID int64, t *specTemplate) map[string]any {
	subs := []map[string]any{}
	if len(t.Options) > 0 {
		for i, o := range t.Options {
			subs = append(subs, map[string]any{
				"id": t.ID*1000 + int64(i) + 1, "option_name": o.Label,
				"pricing": "0.00", "show_pricing": o.Label + " ¥0.00元",
			})
		}
	} else {
		subs = append(subs, map[string]any{
			"id": t.ID*1000 + 1, "option_name": t.Name,
			"qty_minimum": numOrZero(t.Min), "qty_maximum": numOrZero(t.Max),
			"pricing": "0.00", "show_pricing": " ¥0.00元",
		})
	}
	return map[string]any{
		"id": t.ID, "pid": productID, "option_name": t.Name, "option_type": specOptionType(t),
		"notes": "", "qty_minimum": numOrZero(t.Min), "qty_maximum": numOrZero(t.Max),
		"upgrade": 0, "is_discount": 1, "qty_stage": 0, "unit": t.Unit,
		"linkage_pid": 0, "linkage_top_pid": 0, "sub": subs,
	}
}

func numOrZero(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// financeCycleList product.cycle[]：各周期价格（真站字段名）。算不出价的周期不列。
func financeCycleList(ctx context.Context, c *app.RequestContext, p *productRow) []map[string]any {
	out := make([]map[string]any, 0, len(p.Plans))
	for _, pl := range p.Plans {
		final, _, why := quote(ctx, c, p, pl.Cycle, map[string]any{}, 1)
		if why != "" {
			continue
		}
		out = append(out, map[string]any{
			"product_price": final, "setup_fee": "0.00",
			"billingcycle": localCycleToFinance(pl.Cycle), "billingcycle_zh": cycleZH[pl.Cycle],
		})
	}
	return out
}

// FinanceSetConfig GET|POST /zjmf/cart/set_config {pid, billingcycle}
//
// 老财务前台订购页的数据源：product（含主机名/密码规则与各周期价）、option（配置项）、
// custom_fields、servers、currency。字段名与层级照真 3.7.6 实抓对齐。
func FinanceSetConfig(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	pid := num(f, "pid")
	if pid == 0 {
		pid = num(f, "id")
	}
	p := loadProduct(ctx, pid)
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	options := []map[string]any{}
	for _, t := range loadSpecs(ctx, p.ID) {
		options = append(options, setConfigOption(p.ID, t))
	}
	allowQty := 0
	if p.MaxQty == 0 || p.MaxQty > 1 {
		allowQty = 1
	}
	finOK(c, map[string]any{
		"servers":            []map[string]any{{"id": 1, "name": "Smart", "noc": ""}},
		"currency":           []map[string]any{{"id": 1, "code": financeCurrency, "prefix": "¥", "suffix": "元"}},
		"dafault_currencyid": 1,
		"product": map[string]any{
			"id": p.ID, "name": p.Name, "description": p.Description,
			// modify:0 = 下游不能改：主机名与密码由本平台生成（下游传来的会被忽略）
			"host":      map[string]any{"show": "0", "modify": 0, "prefix": "", "rule": map[string]any{"upper": "0", "lower": "1", "num": "1", "len_num": "10"}, "host": ""},
			"password":  map[string]any{"show": "0", "modify": 0, "rule": map[string]any{"len_num": "12", "upper": "1", "lower": "1", "num": "1", "special": "0"}, "password": ""},
			"allow_qty": allowQty, "stock_control": 0, "qty": 0,
			"cycle": financeCycleList(ctx, c, p),
		},
		"option": options, "custom_fields": productCustomFields(ctx, p.ID), "allow_qty": allowQty,
		"developer_app": []any{}, "hosts": []any{}, "links": []any{}, "is_aff": "0",
	})
}

// FinanceGetTotal POST /zjmf/cart/get_total {pid, billingcycle, qty, configoption, customfield}
//
// v10 finance 分支读 products.sale_total / sale_signal_price / signal_price / product_sale_setup_fee /
// product_sale_price / billingcycle_zh / duration / child[]，其余删掉。
func FinanceGetTotal(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	p := loadProduct(ctx, num(f, "pid"))
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	cycle := financeCycleToLocal(str(f, "billingcycle"))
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
	specs := map[string]any{}
	for k, v := range sub(f, "configoption") {
		specs[k] = v
	}
	if why := stoppedSpec(ctx, p, specs); why != "" {
		fail(c, why)
		return
	}
	final, _, why := purchaseQuote(ctx, c, p, cycle, specs, qty)
	if why != "" {
		fail(c, why)
		return
	}
	child := []map[string]any{}
	for _, t := range loadSpecs(ctx, p.ID) {
		if v := str(specs, t.Code); v != "" {
			name := v
			for _, o := range t.Options {
				if o.Value == v {
					name = o.Label
				}
			}
			child = append(child, map[string]any{"option_name": t.Name, "suboption_name": name, "suboption_sale_price_total": "0.00"})
		}
	}
	finOK(c, map[string]any{
		"products": map[string]any{
			"sale_total": money.MulInt(final, int64(qty)), "sale_signal_price": final, "signal_price": final,
			"product_sale_setup_fee": "0.00", "product_sale_price": final,
			"billingcycle": localCycleToFinance(cycle), "billingcycle_zh": cycleZH[cycle], "duration": cycleDuration(cycle),
			"child": child, "type": map[string]any{"type": ""}, "qty": qty,
		},
		"currency": map[string]any{"code": "CNY", "prefix": "￥", "suffix": ""},
		"is_aff":   0,
	})
}

// ---- 开通 ----

// FinanceCartClear POST /zjmf/cart/clear {downstream_url, downstream_token, downstream_id}
//
// 幂等探针：同一台下游主机再来 → 未付：200 + hostid + invoiceid（下游直接付）；已付：400「订单已开通」+ hostid + domainstatus。
func FinanceCartClear(ctx context.Context, c *app.RequestContext) {
	oid, status, found, ok := beginCart(ctx, c, "finance")
	switch {
	case !ok:
	case found && status == orderUnpaid:
		finOK(c, map[string]any{"hostid": oid, "invoiceid": oid})
	case found:
		h, _ := resolveHost(ctx, ident(c).TenantID, oid)
		ds := "Pending"
		if h != nil {
			ds = h.mfStatus()
		}
		finStatus(c, 400, "订单已开通,请勿重新开通", map[string]any{"hostid": oid, "domainstatus": ds})
	default:
		finOK(c, nil)
	}
}

// FinanceAddToShop POST /zjmf/cart/add_to_shop {pid, billingcycle, host, password, currencyid, qty, configoption[], customfield[]}
func FinanceAddToShop(ctx context.Context, c *app.RequestContext) {
	id := ident(c)
	f := form(c)
	pid := num(f, "pid")
	p := loadProduct(ctx, pid)
	if p == nil {
		rejectCart(ctx, id.APIKeyID)
		fail(c, "product_not_found")
		return
	}
	cycle := financeCycleToLocal(str(f, "billingcycle"))
	if cycle == "" {
		cycle = p.firstCycle()
	}
	if cycleCode(cycle) == 0 {
		rejectCart(ctx, id.APIKeyID)
		fail(c, "cycle_not_supported")
		return
	}
	qty := int(num(f, "qty"))
	if qty <= 0 {
		qty = 1
	}
	cfg := map[string]any{"cycle": cycle}
	sdf := sub(f, "customfield")
	for k, v := range sub(f, "configoption") {
		switch k {
		case "host", "password": // v10 finance 分支把主机名塞在 configoption 里，不是规格
			sdf[k] = v
		default:
			cfg[k] = v
		}
	}
	if host := str(f, "host"); host != "" {
		sdf["host"] = host // 下游想要的主机名，只记录（本平台实例名由自己生成）
	}
	delete(sdf, "password")
	item := &cartItem{ProductID: pid, Qty: qty, ConfigOptions: cfg, SelfDefinedField: sdf}
	n, err := addToCart(ctx, id.APIKeyID, item)
	if err != nil {
		fail(c, err.Error())
		return
	}
	i, _ := strconv.ParseInt(n, 10, 64)
	finOK(c, map[string]any{"data": map[string]any{"i": i}}) // 购物车位置：较新的下游结算时用 pos[] 带回来
}

// FinanceSettle POST /zjmf/cart/settle {downstream_*}
//
// 有金额 → {status:200, data:{hostid:[订单 id], invoiceid:订单 id}}；0 元 → 直接付掉，{status:1001, data:{hostid:[...]}}
func FinanceSettle(ctx context.Context, c *app.RequestContext) {
	resp := settleCart(ctx, c, "finance")
	if resp == nil {
		return
	}
	if money.Cmp(resp.PayableAmount, "0") <= 0 {
		if _, prc := order_service.Get().PayOrder(ctx, c, &order.PayOrderReq{Id: resp.OrderId, PayMethod: "balance"}); prc == code.OrderSuccess {
			finStatus(c, statusFinPaid, "ok", map[string]any{"data": map[string]any{"hostid": []int64{resp.OrderId}, "invoiceid": resp.OrderId}})
			return
		}
	}
	finOK(c, map[string]any{"data": map[string]any{"hostid": []int64{resp.OrderId}, "invoiceid": resp.OrderId, "amount": resp.PayableAmount}})
}

// FinanceApplyCredit POST /zjmf/apply_credit {invoiceid, use_credit, enough, downstream_*}
//
// use_credit=1：用余额付这张账单（=订单），成功回 1001 + data.hostid；
// use_credit=0：下游放弃（余额不够），把没付的订单取消掉，回 200。
func FinanceApplyCredit(ctx context.Context, c *app.RequestContext) {
	applyCredit(ctx, c, form(c), "use_credit")
}

// FinanceApplyCreditLimit POST /zjmf/apply_credit_limit {invoiceid, use_credit_limit}
//
// 本平台余额账户自带信用额度（asset_accounts.credit_limit），余额支付已经算过；这里再试一次同样的支付。
func FinanceApplyCreditLimit(ctx context.Context, c *app.RequestContext) {
	applyCredit(ctx, c, form(c), "use_credit_limit")
}

func applyCredit(ctx context.Context, c *app.RequestContext, f map[string]any, useKey string) {
	id := ident(c)
	oid := num(f, "invoiceid")
	if oid <= 0 {
		finStatus(c, statusFinPaid, "ok", nil) // 免费单没有账单号
		return
	}
	var status int16
	var typ string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT status, type FROM orders WHERE id = $1 AND tenant_id = $2`, oid, id.TenantID).Scan(&status, &typ); err != nil {
		fail(c, "invoice_not_found")
		return
	}
	hostIDs := []int64{}
	if typ == "new" {
		hostIDs = append(hostIDs, oid)
	}
	paid := func() {
		finStatus(c, statusFinPaid, "ok", map[string]any{"data": map[string]any{"hostid": hostIDs, "invoiceid": oid}})
	}
	if num(f, useKey) == 0 {
		// 下游放弃支付：未付订单取消，避免一直挂着占额度
		if status == orderUnpaid {
			reason := "下游放弃支付（余额不足）"
			_, _ = order_service.Get().CancelOrder(ctx, c, &order.CancelOrderReq{Id: oid, Reason: &reason})
		}
		finOK(c, nil)
		return
	}
	switch status {
	case orderPaid:
		paid()
		return
	case orderCancelled, orderRefunded, orderClosed:
		fail(c, "order_cancelled")
		return
	}
	if refuseSpend(ctx, c) {
		return
	}
	resp, rc := order_service.Get().PayOrder(ctx, c, &order.PayOrderReq{Id: oid, PayMethod: "balance"})
	if rc != code.OrderSuccess || resp == nil || resp.PayStatus != "paid" {
		hlog.CtxWarnf(ctx, "zjmfcompat: finance apply_credit order=%d tenant=%d rc=%d", oid, id.TenantID, rc)
		if rc != code.OrderSuccess {
			failCode(ctx, c, rc)
		} else {
			fail(c, "pay_pending")
		}
		return
	}
	paid()
}

// ---- 生命周期 ----

// FinanceProvision POST /zjmf/provision/default {id, func, is_api, …}
//
// func：suspend / unsuspend（带 reason）是下游计费侧的停机、恢复；on / off / reboot / hard_off / hard_reboot /
// status / crack_pass{password} / reinstall{os} / vnc 是客户自己管机器，见 machine.go。
func FinanceProvision(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	h := mustHost(ctx, c, num(f, "id"))
	if h == nil || !requireInstance(c, h) {
		return
	}
	reason := str(f, "reason")
	switch strings.ToLower(str(f, "func")) {
	case "suspend":
		note := reason
		if note == "" {
			note = "下游暂停"
		}
		if rc := suspendHost(ctx, c, h, note, reason); rc != code.Success {
			failCode(ctx, c, rc)
			return
		}
	case "unsuspend":
		if rc := unsuspendHost(ctx, c, h); rc != code.Success {
			failUnsuspend(ctx, c, rc)
			return
		}
	default:
		res, known := operate(ctx, c, h, str(f, "func"), f)
		if !known {
			fail(c, "func_not_supported")
			return
		}
		// 老财务页面不认「操作中」，会显示成故障：重装时机器本来就是关着的，按关机说，说明里写清楚
		if res.Data["status"] == "operating" {
			res.Data["status"] = "off"
		}
		sendOp(c, res)
		return
	}
	finOK(c, nil)
}

// FinanceHostCancel POST /zjmf/host/cancel {id, type, reason}
func FinanceHostCancel(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	h := mustHost(ctx, c, num(f, "id"))
	if h == nil {
		return
	}
	if h.InstanceID == 0 {
		fail(c, "host_not_active")
		return
	}
	if h.Status == 4 {
		fail(c, "主机已退订")
		return
	}
	reason := str(f, "reason")
	if reason == "" {
		reason = "下游退订"
	}
	if rc := terminateHost(ctx, c, h, reason); rc != code.Success {
		failCode(ctx, c, rc)
		return
	}
	finOK(c, map[string]any{"hostid": h.OrderID})
}

// FinanceHostRenew POST /zjmf/host/renew {billingcycles, hostid} → data.invoiceid（随后 apply_credit）
func FinanceHostRenew(ctx context.Context, c *app.RequestContext) {
	f := form(c)
	h := mustHost(ctx, c, num(f, "hostid"))
	if h == nil || !requireInstance(c, h) || refuseSpend(ctx, c) {
		return
	}
	cycle := financeCycleToLocal(str(f, "billingcycles"))
	if cycle == "" {
		cycle = normCycle(h.BillingCycle)
	}
	cyc := cycleCode(cycle)
	if cyc == 0 {
		fail(c, "cycle_not_supported")
		return
	}
	periods := int32(1)
	resp, rc := service_instance_service.Get().RenewServiceInstance(ctx, c, &service_instance.RenewServiceInstanceReq{Id: h.InstanceID, BillingCycle: cyc, Periods: &periods})
	if (rc != code.ServiceInstanceSuccess && rc != code.Success) || resp == nil {
		failCode(ctx, c, rc)
		return
	}
	if resp.OrderId == 0 {
		finStatus(c, statusFinPaid, "ok", map[string]any{"data": map[string]any{"invoiceid": 0, "hostid": h.OrderID}})
		return
	}
	finOK(c, map[string]any{"data": map[string]any{"invoiceid": resp.OrderId, "amount": resp.PayableAmount, "hostid": h.OrderID}})
}

// FinanceRenewPage GET /zjmf/host/renewpage?hostid= → data.cycle[{billingcycle, amount, duration}]
func FinanceRenewPage(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, num(form(c), "hostid"))
	if h == nil || !requireInstance(c, h) {
		return
	}
	p := loadProduct(ctx, h.ProductID)
	if p == nil {
		fail(c, "product_not_found")
		return
	}
	specs := instanceSpecs(ctx, h.InstanceID)
	cycles := make([]map[string]any, 0, len(p.Plans))
	noPrice := ""
	for _, pl := range p.Plans {
		final, _, why := quote(ctx, c, p, pl.Cycle, specs, 1)
		if why != "" { // 同 HostRenewPage：机器自己这个周期按现价续
			if noPrice = why; pl.Cycle != normCycle(h.BillingCycle) {
				continue
			}
			final = renewPrice(ctx, h, pl)
		}
		cycles = append(cycles, map[string]any{
			"billingcycle": localCycleToFinance(pl.Cycle), "billingcycle_zh": cycleZH[pl.Cycle], "name": cycleZH[pl.Cycle],
			"amount": final, "duration": cycleDuration(pl.Cycle),
		})
	}
	if len(cycles) == 0 && noPrice != "" {
		fail(c, noPrice)
		return
	}
	ok(c, map[string]any{"cycle": cycles, "hostid": h.OrderID, "nextduedate": unix(h.ExpiresAt)})
}

// FinanceHostHeader GET /zjmf/host/header?host_id= → data.host_data{domainstatus, dedicatedip, assignedips[], domain, nextduedate,
// username, password, port, os} + 机器页面要的按钮、配置、系统列表（financeMachine）
func FinanceHostHeader(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, num(form(c), "host_id"))
	if h == nil {
		return
	}
	si := machineOf(ctx, c, h)
	var ipd map[string]any
	if si != nil { // 已删的机器不给 IP，和 V10 的机器页面一样
		ipd = hostIPData(ctx, h)
	}
	user, pw, port, osName := machineLogin(ctx, si)
	assigned := []string{}
	if s := str(ipd, "assign_ip"); s != "" {
		assigned = strings.Split(s, ",")
	}
	cycle := normCycle(h.BillingCycle)
	name := h.ProductName
	if name == "" {
		name = productName(ctx, h.ProductID)
	}
	data := financeMachine(ctx, h, si)
	data["host_data"] = map[string]any{
		"id": h.OrderID, "domain": h.Name, "domainstatus": h.mfStatus(),
		"dedicatedip": str(ipd, "dedicate_ip"), "assignedips": assigned,
		"nextduedate": unix(h.ExpiresAt), "regdate": unix(h.PurchasedAt),
		"billingcycle": localCycleToFinance(cycle), "billingcycle_zh": cycleZH[cycle],
		"productname": name, "amount": h.CurrentPrice, "username": user, "password": pw, "port": port, "os": osName,
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	ok(c, data)
}

// financeModule 老财务下游承接用的 reserver 模块名，可用 APP_INTEROP_FINANCE_MODULE 覆盖。
func financeModule() string {
	if v := strings.TrimSpace(os.Getenv("APP_INTEROP_FINANCE_MODULE")); v != "" {
		return v
	}
	return "mf_finance_common"
}

// financeConfigGroups prodetail 里的配置项分组（下游导入时复制成本地配置项）。
func financeConfigGroups(ctx context.Context, p *productRow) []map[string]any {
	specs := loadSpecs(ctx, p.ID)
	if len(specs) == 0 {
		return []map[string]any{}
	}
	cycles := make([]string, 0, len(p.Plans))
	for _, pl := range p.Plans {
		cycles = append(cycles, localCycleToFinance(pl.Cycle))
	}
	options := make([]map[string]any, 0, len(specs))
	for i, t := range specs {
		options = append(options, configGroupOption(p.ID, i, t, cycles))
	}
	return []map[string]any{{
		"id": p.ID, "name": p.Name + " 配置", "description": "", "options": options,
	}}
}
