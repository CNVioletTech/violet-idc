// Package currencycfg 管理端币种与汇率维护接口。
// 手写路由，见 internal/app/common_routes.go 注册。
//
// 记账本位币恒为 CNY：CNY 不需要也不允许录汇率，它的汇率恒为 1。
// 汇率按「1 单位外币 = N CNY」录入，每次调整插一行新记录而不是原地改——
// 订单锁的是下单当时的汇率，历史行必须留着才解释得清旧单的折算结果。
package currencycfg

import (
	"context"
	"fmt"
	"github.com/shopspring/decimal"
	"strconv"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

type currencyRow struct {
	Id       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Symbol   string `json:"symbol"`
	Decimals int16  `json:"decimals"`
	Enabled  bool   `json:"enabled"`
	Sort     int32  `json:"sort"`
	Rate     string `json:"rate"`    // 当前生效汇率（CNY 恒为 1；未录过为空串）
	RateAt   string `json:"rate_at"` // 该汇率的生效时间
	IsBase   bool   `json:"is_base"` // 是否记账本位币
}

// ListCurrencies GET /v1/admin/currencies
// 币种字典 + 每个币种当前生效的汇率，一次给全，前端不用再拼。
func ListCurrencies(ctx context.Context, c *app.RequestContext) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT c.id, c.code, c.name, c.symbol, c.decimals, c.enabled, c.sort,
		       COALESCE(r.rate::text, ''), COALESCE(to_char(r.effective_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM currencies c
		LEFT JOIN LATERAL (
		    SELECT rate, effective_at FROM exchange_rates e
		    WHERE e.code = c.code AND e.effective_at <= NOW()
		    ORDER BY e.effective_at DESC, e.id DESC LIMIT 1
		) r ON true
		ORDER BY c.sort, c.code`)
	if err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 查询币种失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()

	list := []currencyRow{}
	for rows.Next() {
		var r currencyRow
		if err := rows.Scan(&r.Id, &r.Code, &r.Name, &r.Symbol, &r.Decimals,
			&r.Enabled, &r.Sort, &r.Rate, &r.RateAt); err != nil {
			hlog.CtxErrorf(ctx, "[CURRENCY] 扫描币种失败: %v", err)
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
		r.IsBase = currency.IsBase(r.Code)
		if r.IsBase {
			r.Rate = "1"
		}
		list = append(list, r)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"list": list, "count": len(list), "base": currency.Base(),
	})
}

type currencyBody struct {
	Code     *string `json:"code"`
	Name     *string `json:"name"`
	Symbol   *string `json:"symbol"`
	Decimals *int16  `json:"decimals"`
	Enabled  *bool   `json:"enabled"`
	Sort     *int32  `json:"sort"`
}

// SaveCurrency POST /v1/admin/currencies
// 按 code 幂等 upsert，运营重复提交同一个币种不会造出第二行。
func SaveCurrency(ctx context.Context, c *app.RequestContext) {
	var b currencyBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Code == nil || *b.Code == "" || b.Name == nil || *b.Name == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	cur := currency.Normalize(*b.Code)
	decimals := int16(2)
	if b.Decimals != nil && *b.Decimals >= 0 && *b.Decimals <= 8 {
		decimals = *b.Decimals
	}
	symbol, sort, enabled := "", int32(0), true
	if b.Symbol != nil {
		symbol = *b.Symbol
	}
	if b.Sort != nil {
		sort = *b.Sort
	}
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	// 本位币不允许停用：停掉之后所有 CNY 标价的方案都下不了单。
	if currency.IsBase(cur) {
		enabled = true
	}

	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO currencies (code, name, symbol, decimals, enabled, sort, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW())
		ON CONFLICT (code) DO UPDATE SET
		  name = EXCLUDED.name, symbol = EXCLUDED.symbol, decimals = EXCLUDED.decimals,
		  enabled = EXCLUDED.enabled, sort = EXCLUDED.sort, updated_at = NOW()`,
		cur, *b.Name, symbol, decimals, enabled, sort); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 保存币种失败 code=%s: %v", cur, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	currency.Invalidate()
	utils.Ok(ctx, c, code.Success, nil)
}

type rateBody struct {
	Code   *string `json:"code"`
	Rate   *string `json:"rate"`
	Remark *string `json:"remark"`
}

// SaveRate POST /v1/admin/exchange-rates
// 录入一条新汇率，立即生效。
func SaveRate(ctx context.Context, c *app.RequestContext) {
	var b rateBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Code == nil || b.Rate == nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	cur := currency.Normalize(*b.Code)
	// 本位币汇率恒为 1，录进去也不会被读到，直接拒绝免得运营以为改生效了
	if currency.IsBase(cur) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if !money.IsPositive(*b.Rate) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	remark := ""
	if b.Remark != nil {
		remark = *b.Remark
	}

	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO exchange_rates (code, rate, source, effective_at, remark, operator_id, created_at)
		VALUES ($1, $2::numeric, 'manual', NOW(), $3, $4, NOW())`,
		cur, *b.Rate, remark, utils.CurrentAdminID(c)); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 录入汇率失败 code=%s: %v", cur, err)
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	currency.Invalidate()
	utils.Ok(ctx, c, code.Success, nil)
}

// ListRateHistory GET /v1/admin/exchange-rates?code=USD&limit=50
// 汇率是订单折算的依据，改动必须可追溯——这里就是那份追溯记录。
func ListRateHistory(ctx context.Context, c *app.RequestContext) {
	cur := currency.Normalize(c.Query("code"))
	limit := 50
	if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 && v <= 200 {
		limit = v
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, code, rate::text, source, remark, operator_id,
		       to_char(effective_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM exchange_rates WHERE code = $1
		ORDER BY effective_at DESC, id DESC LIMIT $2`, cur, limit)
	if err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 查询汇率历史失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()

	type histRow struct {
		Id          int64  `json:"id"`
		Code        string `json:"code"`
		Rate        string `json:"rate"`
		Source      string `json:"source"`
		Remark      string `json:"remark"`
		OperatorId  int64  `json:"operator_id"`
		EffectiveAt string `json:"effective_at"`
	}
	list := []histRow{}
	for rows.Next() {
		var h histRow
		if err := rows.Scan(&h.Id, &h.Code, &h.Rate, &h.Source, &h.Remark,
			&h.OperatorId, &h.EffectiveAt); err != nil {
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
		list = append(list, h)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// 出厂币种。只补键不覆盖运营改过的名称/符号/启停——
// 和 sitecms.EnsureConfigDefaults 一个道理：表空着的话汇率页什么都填不了。
// 只有 CNY 默认启用，其余币种运营录了汇率再自行启用。
var defaultCurrencies = []struct {
	Code     string
	Name     string
	Symbol   string
	Decimals int16
	Enabled  bool
	Sort     int32
}{
	{"CNY", "人民币", "¥", 2, true, 10},
	{"USD", "美元", "$", 2, false, 20},
	{"HKD", "港币", "HK$", 2, false, 30},
	{"EUR", "欧元", "€", 2, false, 40},
	{"GBP", "英镑", "£", 2, false, 50},
	{"JPY", "日元", "¥", 0, false, 60}, // JPY 无小数位
	{"SGD", "新加坡元", "S$", 2, false, 70},
	{"TWD", "新台币", "NT$", 2, false, 80},
}

// EnsureCurrencyDefaults 启动时补齐出厂币种。
func EnsureCurrencyDefaults(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	for _, d := range defaultCurrencies {
		if _, err := db.Exec(ctx, `
			INSERT INTO currencies (code, name, symbol, decimals, enabled, sort, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW())
			ON CONFLICT (code) DO NOTHING`,
			d.Code, d.Name, d.Symbol, d.Decimals, d.Enabled, d.Sort); err != nil {
			hlog.CtxWarnf(ctx, "[CURRENCY] 出厂币种补齐失败 code=%s: %v", d.Code, err)
		}
	}
	currency.Invalidate()
}

// ---------- 本位币 ----------

const baseConfigKey = "currency.base"

// LoadBaseFromConfig 启动时把库里保存的本位币灌进 pkg/currency；没配过就是 CNY。
func LoadBaseFromConfig(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	var v string
	if err := db.QueryRow(ctx, `SELECT COALESCE(value,'') FROM config WHERE key = $1 AND deleted_at IS NULL`, baseConfigKey).Scan(&v); err == nil && strings.TrimSpace(v) != "" {
		currency.SetBaseCode(v)
	}
}

// BasePreview GET /v1/admin/currencies/base/preview?code=USD
// 换本位币前先看一眼：现在有没有账务数据、建议的折算汇率、会动到多少账户。
func BasePreview(ctx context.Context, c *app.RequestContext) {
	target := currency.Normalize(string(c.Query("code")))
	cur := currency.Base()
	accounts, orders, err := moneyCounts(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币预检统计失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	pendingOrders, unpaidInvoices, instances, err := convertScopeCounts(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币预检统计失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	// 建议汇率：1 旧本位币 = ? 新本位币。库里有「1 新 = n 旧」就取倒数
	suggested := ""
	if target != cur {
		if r, err := currency.Rate(ctx, globals.DB.Pool, target); err == nil && r.IsPositive() {
			suggested = decimal.NewFromInt(1).Div(r).StringFixed(8)
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"current": cur, "target": target, "has_money": accounts > 0 || orders > 0,
		"accounts_with_balance": accounts, "orders": orders, "suggested_rate": suggested,
		"pending_orders": pendingOrders, "unpaid_invoices": unpaidInvoices, "active_instances": instances,
	})
}

// moneyCounts 有余额的账户数、订单数——"库里有没有账务数据"的判据。
//
// 这几条 count 的错误**不能吞**：换本位币是不可逆的资金操作，"没有账务数据就不需要折算汇率"
// 这条守卫建立在它们之上。查询失败时计数保持 0，等于告诉调用方"库是空的"，
// 折算汇率随后默认成 1，全站余额与待付金额会被原数字换个币种重新解释。
func moneyCounts(ctx context.Context) (accounts, orders int64, err error) {
	if err = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM asset_accounts WHERE balance <> 0 OR frozen_amount <> 0`).Scan(&accounts); err != nil {
		return 0, 0, fmt.Errorf("count asset_accounts: %w", err)
	}
	if err = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&orders); err != nil {
		return 0, 0, fmt.Errorf("count orders: %w", err)
	}
	return accounts, orders, nil
}

// convertScopeCounts 换币时除余额之外还要折算的三类"裸数字"金额各有多少条。
func convertScopeCounts(ctx context.Context) (pendingOrders, unpaidInvoices, instances int64, err error) {
	if err = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE status = 0`).Scan(&pendingOrders); err != nil {
		return 0, 0, 0, fmt.Errorf("count pending orders: %w", err)
	}
	if err = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM invoices WHERE status IN (1, 3)`).Scan(&unpaidInvoices); err != nil {
		return 0, 0, 0, fmt.Errorf("count unpaid invoices: %w", err)
	}
	if err = globals.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM service_instances WHERE status <> 4 AND current_price <> 0`).Scan(&instances); err != nil {
		return 0, 0, 0, fmt.Errorf("count instances: %w", err)
	}
	return pendingOrders, unpaidInvoices, instances, nil
}

// SetBaseCurrency POST /v1/admin/currencies/base  {"code":"USD","convert_rate":"0.14"}
//
// 换记账本位币。做的事：
//  1. 各资产账户余额（含冻结、累计充值/消费、代理授信）按 convert_rate 折成新币，
//     账户币种改成新本位币——客户的钱是多少就还是多少，只是换了个单位；
//     每个有余额的账户写一条 adjust 流水（finance-ledger §1：改余额必须留流水，对账链不能断）；
//     1b. 还没结清、以后会按本位币去扣钱的数字一并折算：待支付订单的应付/已付、
//     未付/逾期账单的金额、在用实例的续费价——不折的话 700 元/月的实例换成美元后下次扣 700 美元；
//  2. 汇率表整体重表达：原来「1 X = n 旧」变成「1 X = n×r 新」，并给旧本位币
//     补一条「1 旧 = r 新」，老本位币标价的计价方案照常可用；
//  3. 记下新本位币；进程内切换、缓存失效。
//
// **不动历史订单、账单、流水里的数字**：那些是当时按旧币记的事实，改了对不上
// 票据。没有任何账务数据时不需要 convert_rate。
func SetBaseCurrency(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Code        string `json:"code"`
		ConvertRate string `json:"convert_rate"`
	}
	if err := c.BindJSON(&b); err != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	target := currency.Normalize(b.Code)
	old := currency.Base()
	if target == old {
		utils.Ok(ctx, c, code.Success, map[string]any{"base": old, "changed": false})
		return
	}
	var enabled bool
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT enabled FROM currencies WHERE code = $1`, target).Scan(&enabled); err != nil {
		c.JSON(200, utils.ApiResult{Code: code.InvalidRequest, Message: "币种不存在：" + target})
		return
	}
	if !enabled {
		c.JSON(200, utils.ApiResult{Code: code.InvalidRequest, Message: "请先启用该币种再设为本位币"})
		return
	}
	accounts, orders, err := moneyCounts(ctx)
	if err != nil {
		// 统计失败就当作"有账务数据"处理：宁可让运营多填一个汇率，也不能在错误的前提上做不可逆操作
		hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币前统计失败，按有账务数据处理: %v", err)
		accounts = 1
	}
	rate := money.Parse(b.ConvertRate)
	if (accounts > 0 || orders > 0) && !rate.IsPositive() {
		c.JSON(200, utils.ApiResult{Code: code.InvalidRequest, Message: "已有账务数据，必须填写折算汇率（1 " + old + " = ? " + target + "）"})
		return
	}
	if !rate.IsPositive() {
		rate = decimal.NewFromInt(1)
	}

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	r := rate.String()
	remark := "换本位币 " + old + "→" + target + " 折算"
	// 先按 §1 规约留流水：balance_before/after 就是折算前后的数，amount = 差额（adjust 有符号）
	if _, err := tx.Exec(ctx, `INSERT INTO asset_transactions
			(account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
		SELECT id, 'adjust', round(balance * $1::numeric, 4) - balance, balance, round(balance * $1::numeric, 4),
		       'currency_switch', NULL, $2, $3, NOW()
		FROM asset_accounts WHERE balance <> 0`, r, remark, utils.CurrentAdminID(c)); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币写余额流水失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE asset_accounts SET
			balance = balance * $1::numeric, frozen_amount = frozen_amount * $1::numeric,
			total_recharged = total_recharged * $1::numeric, total_consumed = total_consumed * $1::numeric,
			credit_limit = credit_limit * $1::numeric, currency = $2, updated_at = NOW()`, r, target); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币折算账户失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE tenants SET credit_limit = credit_limit * $1::numeric WHERE credit_limit IS NOT NULL AND credit_limit <> 0`, r); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币折算授信失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	// 1b. 未结清的本位币金额：待支付订单（含组合支付已抵扣的 paid_amount 与管理员调整额
	// adjustment_amount——不一起乘就破坏 payable = total - discount + adjustment 的恒等式；结算币汇率
	// 「1 结算币 = N 本位币」同步重表达，结算币恰好是新本位币时汇率归 1）、
	// 未付/逾期账单、在用实例的续费价。已支付/已作废的历史单据不动。
	for _, q := range []string{
		`UPDATE orders SET total_amount = total_amount * $1::numeric, discount_amount = discount_amount * $1::numeric,
			adjustment_amount = adjustment_amount * $1::numeric,
			payable_amount = payable_amount * $1::numeric, paid_amount = paid_amount * $1::numeric,
			exchange_rate = CASE WHEN upper(COALESCE(currency, '')) = $2 THEN 1 ELSE exchange_rate * $1::numeric END,
			updated_at = NOW()
		 WHERE status = 0`,
		`UPDATE invoices SET total_amount = total_amount * $1::numeric, paid_amount = paid_amount * $1::numeric,
			adjustment_amount = adjustment_amount * $1::numeric, tax_amount = tax_amount * $1::numeric,
			currency = $2, updated_at = NOW()
		 WHERE status IN (1, 3)`,
		`UPDATE service_instances SET current_price = current_price * $1::numeric, updated_at = NOW()
		 WHERE status <> 4 AND current_price <> 0`,
	} {
		if _, err := tx.Exec(ctx, q, r, target); err != nil {
			hlog.CtxErrorf(ctx, "[CURRENCY] 换本位币折算未结清金额失败: %v", err)
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
	}
	// 汇率整体重表达
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (code) code, rate::text FROM exchange_rates
		WHERE effective_at <= NOW() ORDER BY code, effective_at DESC, id DESC`)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	type cr struct{ code, rate string }
	var current []cr
	for rows.Next() {
		var x cr
		if rows.Scan(&x.code, &x.rate) == nil {
			current = append(current, x)
		}
	}
	rows.Close()
	for _, x := range current {
		cc := currency.Normalize(x.code)
		if cc == target || cc == old {
			continue
		}
		nr := money.Parse(x.rate).Mul(rate).StringFixed(8)
		if _, err := tx.Exec(ctx, `INSERT INTO exchange_rates (code, rate, source, effective_at, remark, created_at)
			VALUES ($1, $2::numeric, 'manual', NOW(), $3, NOW())`, cc, nr, remark); err != nil {
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
	}
	// 旧本位币：1 旧 = r 新
	if _, err := tx.Exec(ctx, `INSERT INTO exchange_rates (code, rate, source, effective_at, remark, created_at)
		VALUES ($1, $2::numeric, 'manual', NOW(), $3, NOW())`, old, rate.StringFixed(8), remark); err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO config (key, value, title, description, user_visible, config_group, type, created_at, updated_at)
		VALUES ($1, $2, '记账本位币', '所有余额、账单按它计', false, 'finance', 'string', NOW(), NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, baseConfigKey, target); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 保存本位币失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	currency.SetBaseCode(target)
	hlog.CtxWarnf(ctx, "[CURRENCY] 本位币已从 %s 换成 %s（折算汇率 1 %s = %s %s，%d 个账户）", old, target, old, r, target, accounts)
	utils.Ok(ctx, c, code.Success, map[string]any{"base": target, "changed": true, "convert_rate": r, "accounts": accounts})
}
