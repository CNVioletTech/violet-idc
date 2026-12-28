// Package report 管理端财务报表（概览卡 / 月度趋势 / MRR）。
// 手写路由，见 internal/app/common_routes.go 注册（AdminJWT）。
// 口径说明：
//   - 现金流入 = payments.status=1(成功) 按 paid_at 归月，含订单支付与充值；
//   - 订单收入 = orders.status=1(已支付) 按 paid_at 归月的 paid_amount；
//     本平台充值不开订单，type='recharge' 的只有从老系统迁来的充值单，不算（之后用这笔余额买东西的单已经算了）；
//   - 账单收入 = invoices.status=1(已支付) 按 paid_at 归月的 paid_amount；
//   - MRR = 活跃周期实例的 current_price 折算为月度（quarterly/3, semi_annually/6, annually/12）。
//   - 逾期应付 = invoices.status=2(逾期) 的 (total_amount - paid_amount)，与待收(status=0)分开统计；
//   - 逐日收款 = payments.status=1 按 paid_at 归日，区间为最近 days 天（含今天）且逐日补零；
//   - 支付方式构成 = payments.status=1 且 paid_at 落在同一区间，按 payment_method 分组（对外字段名 method）。
package report

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// queryDays 解析 days 参数：非法/缺省 → 30，下限 1，上限 90。
func queryDays(c *app.RequestContext) int {
	n, err := strconv.Atoi(string(c.Query("days")))
	if err != nil || n <= 0 {
		return 30
	}
	if n > 90 {
		return 90
	}
	return n
}

func q1(ctx context.Context, sql string, args ...any) string {
	var v *string
	if globals.DB == nil || globals.DB.Pool == nil {
		return "0"
	}
	if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil || v == nil {
		return "0"
	}
	return *v
}

// Summary GET /v1/admin/reports/summary 概览卡
func Summary(ctx context.Context, c *app.RequestContext) {
	out := map[string]any{
		// 本月/上月现金流入（支付成功金额）
		"month_income": q1(ctx, `SELECT COALESCE(SUM(amount::numeric),0)::text FROM payments
			WHERE status = 1 AND paid_at >= date_trunc('month', now())`),
		"last_month_income": q1(ctx, `SELECT COALESCE(SUM(amount::numeric),0)::text FROM payments
			WHERE status = 1 AND paid_at >= date_trunc('month', now()) - interval '1 month'
			  AND paid_at < date_trunc('month', now())`),
		// 本月充值（预收）
		"month_recharge": q1(ctx, `SELECT COALESCE(SUM(amount::numeric),0)::text FROM payments
			WHERE status = 1 AND type = 'recharge' AND paid_at >= date_trunc('month', now())`),
		// 客户
		"total_tenants": q1(ctx, `SELECT COUNT(*)::text FROM tenants WHERE deleted_at IS NULL`),
		"month_new_tenants": q1(ctx, `SELECT COUNT(*)::text FROM tenants
			WHERE deleted_at IS NULL AND created_at >= date_trunc('month', now())`),
		// 实例
		"active_instances": q1(ctx, `SELECT COUNT(*)::text FROM service_instances
			WHERE status = 1 AND deleted_at IS NULL`),
		// 待收（未支付账单金额）
		"pending_invoice_amount": q1(ctx, `SELECT COALESCE(SUM(total_amount::numeric - paid_amount::numeric),0)::text
			FROM invoices WHERE status = 0`),
		// 本月续费订单数
		"month_renew_orders": q1(ctx, `SELECT COUNT(*)::text FROM orders
			WHERE status = 1 AND type = 'renew' AND paid_at >= date_trunc('month', now())`),
		// 待收账单张数（与 pending_invoice_amount 同口径）
		"pending_invoice_count": q1(ctx, `SELECT COUNT(*)::text FROM invoices WHERE status = 0`),
		// 逾期账单应付合计 / 张数
		"overdue_invoice_amount": q1(ctx, `SELECT COALESCE(SUM(total_amount::numeric - paid_amount::numeric),0)::text
			FROM invoices WHERE status = 2`),
		"overdue_invoice_count": q1(ctx, `SELECT COUNT(*)::text FROM invoices WHERE status = 2`),
		// 待审退款笔数
		"refund_pending_count": q1(ctx, `SELECT COUNT(*)::text FROM refunds WHERE status = 0`),
		// 本月成功支付笔数
		"month_payment_count": q1(ctx, `SELECT COUNT(*)::text FROM payments
			WHERE status = 1 AND paid_at >= date_trunc('month', now())`),
	}
	utils.Ok(ctx, c, code.Success, out)
}

// Daily GET /v1/admin/reports/daily?days=30 逐日收款
//
// 用 generate_series 生成日期轴再 LEFT JOIN payments，保证区间内每天都有一行，
// 前端直接画折线即可，不需要自己补零。
func Daily(ctx context.Context, c *app.RequestContext) {
	days := queryDays(c)
	type row struct {
		Date   string `json:"date"`
		Amount string `json:"amount"`
	}
	list := []row{}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH days AS (
			SELECT generate_series(CURRENT_DATE - ($1::int - 1), CURRENT_DATE, '1 day')::date AS d
		)
		SELECT to_char(days.d, 'YYYY-MM-DD') AS date,
			COALESCE(SUM(p.amount::numeric), 0)::text AS amount
		FROM days
		LEFT JOIN payments p ON p.status = 1 AND p.paid_at::date = days.d
		GROUP BY days.d
		ORDER BY days.d`, days)
	if err != nil {
		hlog.CtxErrorf(ctx, "report daily: %v", err)
		utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
		return
	}
	defer rows.Close()
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.Date, &r.Amount); err == nil {
			list = append(list, r)
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// PayMethods GET /v1/admin/reports/pay-methods?days=30 支付方式构成
//
// 区间与 Daily 保持一致（最近 days 天，含今天）。库里列名是 payment_method，
// 对外字段名沿用契约里的 method。
func PayMethods(ctx context.Context, c *app.RequestContext) {
	days := queryDays(c)
	type row struct {
		Method string `json:"method"`
		Amount string `json:"amount"`
		Count  int64  `json:"count"`
	}
	list := []row{}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT COALESCE(payment_method, '') AS method,
			COALESCE(SUM(amount::numeric), 0)::text AS amount,
			COUNT(*) AS count
		FROM payments
		WHERE status = 1
		  AND paid_at::date BETWEEN CURRENT_DATE - ($1::int - 1) AND CURRENT_DATE
		GROUP BY 1
		ORDER BY SUM(amount::numeric) DESC`, days)
	if err != nil {
		hlog.CtxErrorf(ctx, "report pay-methods: %v", err)
		utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
		return
	}
	defer rows.Close()
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.Method, &r.Amount, &r.Count); err == nil {
			list = append(list, r)
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// Trend GET /v1/admin/reports/trend?months=12 月度趋势
func Trend(ctx context.Context, c *app.RequestContext) {
	months := c.Query("months")
	n := 12
	switch string(months) {
	case "6":
		n = 6
	case "24":
		n = 24
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []any{}})
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH months AS (
			SELECT date_trunc('month', now()) - (interval '1 month' * g) AS m
			FROM generate_series(0, $1 - 1) AS g
		)
		SELECT to_char(m.m, 'YYYY-MM') AS month,
			COALESCE((SELECT SUM(p.amount::numeric) FROM payments p
				WHERE p.status = 1 AND date_trunc('month', p.paid_at) = m.m), 0)::text AS payment_income,
			COALESCE((SELECT SUM(o.paid_amount::numeric) FROM orders o
				WHERE o.status = 1 AND o.type <> 'recharge' AND date_trunc('month', o.paid_at) = m.m), 0)::text AS order_income,
			COALESCE((SELECT SUM(i.paid_amount::numeric) FROM invoices i
				WHERE i.status = 1 AND date_trunc('month', i.paid_at) = m.m), 0)::text AS invoice_income,
			COALESCE((SELECT COUNT(*) FROM tenants t
				WHERE t.deleted_at IS NULL AND date_trunc('month', t.created_at) = m.m), 0) AS new_tenants,
			COALESCE((SELECT COUNT(*) FROM orders o2
				WHERE o2.status = 1 AND o2.type <> 'recharge' AND date_trunc('month', o2.paid_at) = m.m), 0) AS paid_orders
		FROM months m ORDER BY m.m`, n)
	if err != nil {
		hlog.CtxErrorf(ctx, "report trend: %v", err)
		utils.Ok(ctx, c, code.Success, map[string]any{"list": []any{}})
		return
	}
	defer rows.Close()
	type row struct {
		Month         string `json:"month"`
		PaymentIncome string `json:"payment_income"`
		OrderIncome   string `json:"order_income"`
		InvoiceIncome string `json:"invoice_income"`
		NewTenants    int64  `json:"new_tenants"`
		PaidOrders    int64  `json:"paid_orders"`
	}
	list := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.Month, &r.PaymentIncome, &r.OrderIncome, &r.InvoiceIncome, &r.NewTenants, &r.PaidOrders); err == nil {
			list = append(list, r)
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// Mrr GET /v1/admin/reports/mrr 当前 MRR（活跃周期实例月度折算）
func Mrr(ctx context.Context, c *app.RequestContext) {
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"mrr": "0", "by_cycle": []any{}})
		return
	}
	mrr := q1(ctx, `
		SELECT COALESCE(SUM(current_price::numeric / CASE COALESCE(billing_cycle,'monthly')
			WHEN 'quarterly' THEN 3
			WHEN 'semi_annually' THEN 6
			WHEN 'annually' THEN 12
			WHEN 'yearly' THEN 12
			ELSE 1 END), 0)::numeric(18,2)::text
		FROM service_instances
		WHERE status = 1 AND deleted_at IS NULL AND billing_cycle IS NOT NULL`)

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT COALESCE(billing_cycle,'monthly'), COUNT(*),
			COALESCE(SUM(current_price::numeric),0)::numeric(18,2)::text
		FROM service_instances
		WHERE status = 1 AND deleted_at IS NULL
		GROUP BY 1 ORDER BY 2 DESC`)
	type cyc struct {
		Cycle  string `json:"cycle"`
		Count  int64  `json:"count"`
		Amount string `json:"amount"`
	}
	byCycle := []cyc{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r cyc
			if err := rows.Scan(&r.Cycle, &r.Count, &r.Amount); err == nil {
				byCycle = append(byCycle, r)
			}
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"mrr": mrr, "by_cycle": byCycle})
}
