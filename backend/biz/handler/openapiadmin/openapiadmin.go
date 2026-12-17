// Package openapiadmin 管理端的开放供货 API 视图。
//
// 密钥是代理商自助创建的，平台侧此前对这条链路完全没有可见性：
// 有哪些下游在对接、各自调多少、成交多少、谁在撞限流，一概不知，
// 出了问题只能去翻数据库。
package openapiadmin

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/service/reseller_settle"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ListKeys GET /v1/admin/open-api/keys
// 每把密钥一行：属于谁、风控配了什么、近 24h 调用量、当日下单额。
func ListKeys(ctx context.Context, c *app.RequestContext) {
	// 加分页：密钥表会随代理商数量线性增长，而这条 SQL 每行都挂了两个
	// LATERAL 子查询（24h 调用量、当日下单额）—— 全量扫一遍的代价不是
	// "多返回几行"，是把 api_call_logs 按行数再算一遍。
	pageQ, _ := strconv.Atoi(c.Query("page"))
	limitQ, _ := strconv.Atoi(c.Query("limit"))
	page, limit := postgres.ClampPage(int32(pageQ), int32(limitQ))

	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM api_keys`).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 统计密钥数失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT k.id, k.key_id, k.name, k.tenant_id, COALESCE(t.name, ''), k.status,
		       k.rate_limit, COALESCE(k.product_scope::text, '[]'),
		       k.max_order_amount::text, k.daily_amount_limit::text,
		       COALESCE(to_char(k.last_used_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       to_char(k.created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(c.calls_24h, 0), COALESCE(c.errors_24h, 0),
		       COALESCE(o.today_amount, 0)::text, COALESCE(o.today_orders, 0)
		FROM api_keys k
		LEFT JOIN tenants t ON t.id = k.tenant_id
		LEFT JOIN LATERAL (
		    SELECT COUNT(*) calls_24h,
		           COUNT(*) FILTER (WHERE status_code >= 400) errors_24h
		    FROM api_call_logs l
		    WHERE l.api_key_id = k.id AND l.created_at >= NOW() - INTERVAL '24 hours'
		) c ON true
		LEFT JOIN LATERAL (
		    SELECT SUM(payable_amount) today_amount, COUNT(*) today_orders
		    FROM orders
		    WHERE (extra->>'api_key_id')::bigint = k.id
		      AND created_at >= date_trunc('day', NOW()) AND deleted_at IS NULL
		) o ON true
		ORDER BY k.id DESC
		LIMIT $1 OFFSET $2`, limit, (page-1)*limit)
	if err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 查询密钥总览失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()

	list := []map[string]any{}
	for rows.Next() {
		var (
			id, tenantID                     int64
			keyCode, name, tenantName        string
			status, rateLimit                int32
			scopeRaw, maxOrder, dailyCap     string
			lastUsed, createdAt              string
			calls24h, errors24h, todayOrders int64
			todayAmount                      string
		)
		if err := rows.Scan(&id, &keyCode, &name, &tenantID, &tenantName, &status,
			&rateLimit, &scopeRaw, &maxOrder, &dailyCap, &lastUsed, &createdAt,
			&calls24h, &errors24h, &todayAmount, &todayOrders); err != nil {
			continue
		}
		var scope []int64
		_ = sonic.Unmarshal([]byte(scopeRaw), &scope)
		list = append(list, map[string]any{
			"id": id, "key_id": keyCode, "name": name,
			"tenant_id": tenantID, "tenant_name": tenantName, "status": status,
			"rate_limit": rateLimit, "product_scope": scope,
			"max_order_amount": maxOrder, "daily_amount_limit": dailyCap,
			"last_used_at": lastUsed, "created_at": createdAt,
			"calls_24h": calls24h, "errors_24h": errors24h,
			"today_amount": todayAmount, "today_orders": todayOrders,
		})
	}
	// 游标中途出错时 rows.Next 只是返回 false：不查 rows.Err 就会把
	// "截断了一半的结果"当成完整列表交给运营，看上去像是密钥被删了。
	if err := rows.Err(); err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 读取密钥总览失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// UpdateKeyControls PUT /v1/admin/open-api/keys/:id
// 平台侧调整密钥风控：状态（停用跑飞的下游）+ 限流 + 商品白名单 + 额度。
func UpdateKeyControls(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	var b struct {
		Status           *int32   `json:"status"`
		RateLimit        *int32   `json:"rate_limit"`
		ProductScope     *[]int64 `json:"product_scope"`
		MaxOrderAmount   *string  `json:"max_order_amount"`
		DailyAmountLimit *string  `json:"daily_amount_limit"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	var scopeArg any
	if b.ProductScope != nil {
		raw, _ := sonic.Marshal(*b.ProductScope)
		scopeArg = string(raw)
	}
	// COALESCE 逐字段生效：只传了 status 就只改 status，其余保持原值。
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE api_keys SET
		  status             = COALESCE($2, status),
		  rate_limit         = COALESCE($3, rate_limit),
		  product_scope      = COALESCE($4::jsonb, product_scope),
		  max_order_amount   = COALESCE($5::numeric, max_order_amount),
		  daily_amount_limit = COALESCE($6::numeric, daily_amount_limit),
		  updated_at = NOW()
		WHERE id = $1`,
		id, b.Status, b.RateLimit, scopeArg,
		b.MaxOrderAmount, b.DailyAmountLimit); err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 更新密钥风控失败 id=%d: %v", id, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ListCallLogs GET /v1/admin/open-api/logs?key_id=&limit=
func ListCallLogs(ctx context.Context, c *app.RequestContext) {
	limit := 200
	if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	keyID, _ := strconv.ParseInt(c.Query("key_id"), 10, 64)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT l.id, l.api_key_id, l.key_code, l.tenant_id, l.method, l.path,
		       l.status_code, l.biz_code, l.duration_ms, l.client_ip,
		       to_char(l.created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM api_call_logs l
		WHERE ($1 = 0 OR l.api_key_id = $1)
		ORDER BY l.id DESC LIMIT $2`, keyID, limit)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			lid, akID, tenantID                    int64
			keyCode, method, path, clientIP, atStr string
			status, biz, dur                       int32
		)
		if err := rows.Scan(&lid, &akID, &keyCode, &tenantID, &method, &path,
			&status, &biz, &dur, &clientIP, &atStr); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": lid, "api_key_id": akID, "key_code": keyCode, "tenant_id": tenantID,
			"method": method, "path": path, "status_code": status, "biz_code": code.LoggedFailureCode(biz),
			"duration_ms": dur, "client_ip": clientIP, "created_at": atStr,
		})
	}
	if err := rows.Err(); err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 读取调用日志失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// ==================== 代理商结算 ====================

// SetSettleMode PUT /v1/admin/resellers/:id/settle
// 平台侧给代理商配结算模式与授信额度。
//
// 额度落在 tenants.credit_limit 上（那个列一直存在但从来没被执行过），
// 扣款路径读的就是它，改这里立即生效——不需要等下一个账期。
func SetSettleMode(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	var b struct {
		SettleMode  *string `json:"settle_mode"`
		CreditLimit *string `json:"credit_limit"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.SettleMode != nil && *b.SettleMode != "prepaid" && *b.SettleMode != "credit" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	var tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT tenant_id FROM resellers WHERE id = $1`, id).Scan(&tenantID); err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if b.SettleMode != nil {
		if _, err := globals.DB.Pool.Exec(ctx,
			`UPDATE resellers SET settle_mode = $2, updated_at = NOW() WHERE id = $1`,
			id, *b.SettleMode); err != nil {
			utils.Error(ctx, c, code.UpdateFailed)
			return
		}
	}
	if b.CreditLimit != nil {
		// 负额度会让"上限"变成永远拦截，直接拒绝而不是悄悄纠正
		if d, err := money.ParseStrict(*b.CreditLimit); err != nil || d.IsNegative() {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		if _, err := globals.DB.Pool.Exec(ctx,
			`UPDATE tenants SET credit_limit = $2::numeric, updated_at = NOW() WHERE id = $1`,
			tenantID, *b.CreditLimit); err != nil {
			utils.Error(ctx, c, code.UpdateFailed)
			return
		}
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ListStatements GET /v1/admin/reseller-statements?tenant_id=&status=
func ListStatements(ctx context.Context, c *app.RequestContext) {
	tenantID, _ := strconv.ParseInt(c.Query("tenant_id"), 10, 64)
	status, _ := strconv.Atoi(c.Query("status"))
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT s.id, s.statement_no, s.tenant_id, COALESCE(t.name, ''), s.period,
		       s.opening_balance::text, s.consumed_amount::text, s.recharged_amount::text,
		       s.closing_balance::text, s.payable_amount::text, s.order_count, s.status,
		       COALESCE(to_char(s.settled_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       to_char(s.created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM reseller_statements s
		LEFT JOIN tenants t ON t.id = s.tenant_id
		WHERE ($1 = 0 OR s.tenant_id = $1) AND ($2 = 0 OR s.status = $2)
		ORDER BY s.period DESC, s.id DESC LIMIT 200`, tenantID, int16(status))
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id, tid                                    int64
			no, tenantName, period                     string
			opening, consumed, recharged, closing, pay string
			orderCount                                 int32
			st                                         int16
			settledAt, createdAt                       string
		)
		if err := rows.Scan(&id, &no, &tid, &tenantName, &period, &opening, &consumed,
			&recharged, &closing, &pay, &orderCount, &st, &settledAt, &createdAt); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "statement_no": no, "tenant_id": tid, "tenant_name": tenantName,
			"period": period, "opening_balance": opening, "consumed_amount": consumed,
			"recharged_amount": recharged, "closing_balance": closing,
			"payable_amount": pay, "order_count": orderCount, "status": st,
			"settled_at": settledAt, "created_at": createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		hlog.CtxErrorf(ctx, "[SETTLE] 读取对账单列表失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// SettleStatement POST /v1/admin/reseller-statements/:id/settle
// 代理商付款到账后标记结清。不在这里改余额——还款走正常充值流程，
// 账单只是那笔充值的凭据，两者分开才对得上账。
func SettleStatement(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if err := reseller_settle.MarkSettled(ctx, id); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// GenerateStatements POST /v1/admin/reseller-statements/generate
// 手动补跑上月账单（定时任务失败或需要重算时用）。已结清的不会被覆盖。
func GenerateStatements(ctx context.Context, c *app.RequestContext) {
	var (
		n   int
		err error
	)
	// 带 period 就补跑指定账期，不带则按定时任务的口径跑上月
	if p := c.Query("period"); p != "" {
		n, err = reseller_settle.GenerateForMonth(ctx, p)
	} else {
		n, err = reseller_settle.GenerateForPeriod(ctx, time.Now())
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "[SETTLE] 手动生成对账单失败: %v", err)
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"generated": n})
}
