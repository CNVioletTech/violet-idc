package crm

import (
	"context"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Summary GET /api/v1/admin/tenants/:id/summary
//
// 租户详情「客户摘要」页一次取齐：账号信息、CRM 字段、财务概览、工单四态计数、
// 按商品分类的实例计数、最近一条跟进记录。之前这些数据要么散在全局列表里、
// 要么（财务汇总）只有用户端 /tenants/dashboard 能看，管理员对着一个客户
// 无从知道他总共付过多少钱、有多少没付、哪些快到期。
func Summary(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	out := map[string]any{
		"account":  accountBlock(ctx, tid),
		"crm":      crmBlock(ctx, tid),
		"finance":  financeBlock(ctx, tid),
		"tickets":  ticketBlock(ctx, tid),
		"products": productBlock(ctx, tid),
		"notes":    latestNotes(ctx, tid, 3),
	}
	utils.Ok(ctx, c, code.CrmSuccess, out)
}

// accountBlock 登录账号侧的信息（users 表）：最后登录、注册时长等页面头部要展示的。
func accountBlock(ctx context.Context, tid int64) map[string]any {
	out := map[string]any{}
	var (
		userID                                      int64
		username, nickname, phone, email, lastIP    *string
		status                                      int16
		lastLoginAt, lockedUntil, createdAt, locale string
		regDays                                     int
		level                                       int16
		totalSpent                                  string
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.nickname, u.phone, u.email, u.last_login_ip, u.status,
		       COALESCE(to_char(u.last_login_at, '`+timeFmt+`'), ''),
		       COALESCE(to_char(u.locked_until, '`+timeFmt+`'), ''),
		       to_char(t.created_at, '`+timeFmt+`'),
		       GREATEST(0, EXTRACT(DAY FROM NOW() - t.created_at))::int,
		       t.locale, t.level, t.total_spent::text
		  FROM tenants t JOIN users u ON u.id = t.user_id
		 WHERE t.id = $1`, tid).Scan(
		&userID, &username, &nickname, &phone, &email, &lastIP, &status,
		&lastLoginAt, &lockedUntil, &createdAt, &regDays, &locale, &level, &totalSpent)
	if err != nil {
		hlog.CtxWarnf(ctx, "crm summary: account block failed tenant=%d: %v", tid, err)
		return out
	}
	out["user_id"] = userID
	out["username"] = nz(username)
	out["nickname"] = nz(nickname)
	out["phone"] = nz(phone)
	out["email"] = nz(email)
	out["status"] = status
	out["last_login_ip"] = nz(lastIP)
	out["last_login_at"] = lastLoginAt
	out["locked_until"] = lockedUntil
	out["registered_at"] = createdAt
	out["registered_days"] = regDays
	out["locale"] = locale
	out["level"] = level
	out["total_spent"] = money.Normalize(totalSpent)
	return out
}

// crmBlock 销售归属 / 分组 / 来源 / 营销与通知开关（tenants 新增列）。
func crmBlock(ctx context.Context, tid int64) map[string]any {
	out := map[string]any{
		"sales_admin_id": int64(0), "sales_admin_name": "",
		"group_id": int64(0), "group_name": "", "group_color": "",
		"source": "", "marketing_opt_in": int16(1), "notify_muted": int16(0),
		"is_internal": int16(0),
		// 渠道码来源（channel_bindings）：没绑为空
		"channel_code": "", "channel_name": "", "channel_bound_at": "",
	}
	var (
		salesID, groupID             int64
		salesName, groupName, gcolor *string
		source                       string
		optIn, muted, internal       int16
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT t.sales_admin_id, COALESCE(a.nickname, a.username),
		       t.group_id, g.name, g.color,
		       t.source, t.marketing_opt_in, t.notify_muted, t.is_internal
		  FROM tenants t
		  LEFT JOIN admins a ON a.id = t.sales_admin_id
		  LEFT JOIN customer_groups g ON g.id = t.group_id
		 WHERE t.id = $1`, tid).Scan(&salesID, &salesName, &groupID, &groupName, &gcolor, &source, &optIn, &muted, &internal)
	if err != nil {
		hlog.CtxWarnf(ctx, "crm summary: crm block failed tenant=%d: %v", tid, err)
		return out
	}
	out["sales_admin_id"] = salesID
	out["sales_admin_name"] = nz(salesName)
	out["group_id"] = groupID
	out["group_name"] = nz(groupName)
	out["group_color"] = nz(gcolor)
	out["source"] = source
	out["marketing_opt_in"] = optIn
	out["notify_muted"] = muted
	out["is_internal"] = internal
	var chCode, chName, chAt string
	if globals.DB.Pool.QueryRow(ctx, `
		SELECT b.code, COALESCE(c.name, ''),
		       to_char(b.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI')
		  FROM channel_bindings b LEFT JOIN channel_codes c ON c.id = b.channel_code_id
		 WHERE b.tenant_id = $1`, tid).Scan(&chCode, &chName, &chAt) == nil {
		out["channel_code"], out["channel_name"], out["channel_bound_at"] = chCode, chName, chAt
	}
	return out
}

// financeBlock 财务概览。口径：
//   - total_income   真实收款：payments 成功且非余额/信用支付（余额支付的钱在充值时已经算过一次）
//   - total_expense  平台付出：transaction_records 里 refund/withdraw 的负数之和取绝对值
//   - unpaid         待支付账单（status=0）的数量与应付合计
//   - expiring       7 天内到期的运行中实例数量与其当前周期价格合计（= 需要续费的钱）
//   - expired        已过期（status=3）实例数量与周期价格合计
//   - balance        全部启用资产账户余额合计
func financeBlock(ctx context.Context, tid int64) map[string]any {
	out := map[string]any{
		"total_income": "0.00", "income_count": int64(0),
		"total_expense": "0.00", "expense_count": int64(0),
		"unpaid_amount": "0.00", "unpaid_count": int64(0),
		"expiring_amount": "0.00", "expiring_count": int64(0),
		"expired_amount": "0.00", "expired_count": int64(0),
		"balance": "0.00", "frozen": "0.00",
		"month_consumption": "0.00",
	}
	var s1, s2, s3, s4, s5, s6, s7, s8 string
	var n1, n2, n3, n4, n5 int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount),0)::text, COUNT(*)
		  FROM payments WHERE tenant_id = $1 AND status = 1
		   AND payment_method NOT IN ('balance','credit')`, tid).Scan(&s1, &n1)
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(-SUM(amount),0)::text, COUNT(*)
		  FROM transaction_records WHERE tenant_id = $1 AND amount < 0
		   AND type IN ('refund','withdraw')`, tid).Scan(&s2, &n2)
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(total_amount::numeric + adjustment_amount::numeric - paid_amount::numeric),0)::text, COUNT(*)
		  FROM invoices WHERE tenant_id = $1 AND status = 0`, tid).Scan(&s3, &n3)
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(current_price),0)::text, COUNT(*)
		  FROM service_instances WHERE tenant_id = $1 AND deleted_at IS NULL AND status = 1
		   AND expires_at IS NOT NULL AND expires_at <= NOW() + INTERVAL '7 days'`, tid).Scan(&s4, &n4)
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(current_price),0)::text, COUNT(*)
		  FROM service_instances WHERE tenant_id = $1 AND deleted_at IS NULL AND status = 3`, tid).Scan(&s5, &n5)
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(balance),0)::text, COALESCE(SUM(frozen_amount),0)::text
		  FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, tid).Scan(&s6, &s7)
	s8 = repo.TenantMonthConsumption(ctx, tid) // 与客户首页「本月消费」同一口径
	out["total_income"], out["income_count"] = money.Normalize(s1), n1
	out["total_expense"], out["expense_count"] = money.Normalize(s2), n2
	out["unpaid_amount"], out["unpaid_count"] = money.Normalize(s3), n3
	out["expiring_amount"], out["expiring_count"] = money.Normalize(s4), n4
	out["expired_amount"], out["expired_count"] = money.Normalize(s5), n5
	out["balance"], out["frozen"] = money.Normalize(s6), money.Normalize(s7)
	out["month_consumption"] = money.Normalize(s8)
	return out
}

// ticketBlock 工单四态计数（1待处理 2处理中 3已回复 4已关闭）。
func ticketBlock(ctx context.Context, tid int64) map[string]any {
	var total, pending, processing, replied, closed int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE status = 1),
		       COUNT(*) FILTER (WHERE status = 2),
		       COUNT(*) FILTER (WHERE status = 3),
		       COUNT(*) FILTER (WHERE status = 4)
		  FROM tickets WHERE tenant_id = $1 AND deleted_at IS NULL`, tid).
		Scan(&total, &pending, &processing, &replied, &closed)
	return map[string]any{
		"total": total, "pending": pending, "processing": processing,
		"replied": replied, "closed": closed,
	}
}

type productCount struct {
	CategoryId   int64  `json:"category_id"`
	CategoryName string `json:"category_name"`
	Active       int64  `json:"active"`
	Total        int64  `json:"total"`
}

// productBlock 按商品分类统计实例：运行中 / 全部（不含已终止与软删）。
// 魔方那格「0/25 魔方云」就是这个口径。
func productBlock(ctx context.Context, tid int64) []productCount {
	list := []productCount{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT COALESCE(pc.id, 0), COALESCE(pc.name, '未分类'),
		       COUNT(*) FILTER (WHERE si.status = 1), COUNT(*)
		  FROM service_instances si
		  JOIN products p ON p.id = si.product_id
		  LEFT JOIN product_categories pc ON pc.id = p.category_id
		 WHERE si.tenant_id = $1 AND si.deleted_at IS NULL AND si.status <> 4
		 GROUP BY pc.id, pc.name
		 ORDER BY COUNT(*) DESC, pc.id`, tid)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var pcnt productCount
		if rows.Scan(&pcnt.CategoryId, &pcnt.CategoryName, &pcnt.Active, &pcnt.Total) == nil {
			list = append(list, pcnt)
		}
	}
	return list
}

// TransactionSummary GET /api/v1/admin/tenants/:id/transaction-summary
//
// 「交易记录」页签顶部四张卡：总收入 / 总支出 / 结余 / 笔数，口径与 transaction_records
// 的平台现金视角一致（正=平台收钱，负=平台付钱），与列表里的着色对得上。
func TransactionSummary(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	var income, expense string
	var n, nIn, nOut int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount) FILTER (WHERE amount > 0), 0)::text,
		       COALESCE(-SUM(amount) FILTER (WHERE amount < 0), 0)::text,
		       COUNT(*), COUNT(*) FILTER (WHERE amount > 0), COUNT(*) FILTER (WHERE amount < 0)
		  FROM transaction_records WHERE tenant_id = $1`, tid).Scan(&income, &expense, &n, &nIn, &nOut)
	inc := money.Normalize(income)
	exp := money.Normalize(expense)
	net := money.Sub(inc, exp)
	utils.Ok(ctx, c, code.CrmSuccess, map[string]any{
		"total_income":  inc,
		"total_expense": exp,
		"net":           net,
		"count":         n,
		"income_count":  nIn,
		"expense_count": nOut,
	})
}
