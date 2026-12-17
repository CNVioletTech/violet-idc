// Package referral 推广返佣接口：用户端推广信息/佣金明细 + 管理端佣金管理与配置。
// 手写路由，见 internal/app/common_routes.go 注册。
package referral

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// My GET /v1/referral/my 我的推广码 + 统计
//
// 推广返佣关着（referral.enabled=false，2.6.3.0 起从没用过返佣的站默认关，主人 Q78）时不给推广码：
// enabled=false、code 为空，统计照常（以前开过、记过的佣金还看得到）。客户中心的入口也跟着藏起来。
func My(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		utils.Error(ctx, c, code.ReferralUserIdentityMissing)
		return
	}
	enabled := referral_service.Enabled(ctx)
	myCode := ""
	if enabled {
		myCode = referral_service.EncodeCode(userID)
	}
	var invited int64
	out := map[string]any{
		"enabled":        enabled,
		"code":           myCode,
		"invited_count":  int64(0),
		"total_amount":   "0.00",
		"pending_amount": "0.00",
		"settled_amount": "0.00",
	}
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM referrals WHERE referrer_user_id = $1`, userID).Scan(&invited); err == nil {
		out["invited_count"] = invited
	}
	var total, pending, settled string
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(amount) FILTER (WHERE status IN (1,2)), 0)::text,
			COALESCE(SUM(amount) FILTER (WHERE status = 1), 0)::text,
			COALESCE(SUM(amount) FILTER (WHERE status = 2), 0)::text
		FROM referral_commissions WHERE referrer_user_id = $1`, userID).Scan(&total, &pending, &settled)
	if total != "" {
		out["total_amount"], out["pending_amount"], out["settled_amount"] = total, pending, settled
	}
	utils.Ok(ctx, c, code.ReferralSuccess, out)
}

type commRow struct {
	Id             int64  `json:"id"`
	CommissionNo   string `json:"commission_no"`
	ReferrerUserId int64  `json:"referrer_user_id"`
	ReferrerName   string `json:"referrer_name,omitempty"`
	RefereeTenant  string `json:"referee_tenant,omitempty"`
	OrderId        int64  `json:"order_id"`
	OrderAmount    string `json:"order_amount"`
	Rate           string `json:"rate"`
	Amount         string `json:"amount"`
	Status         int16  `json:"status"`
	Remark         string `json:"remark"`
	SettledAt      string `json:"settled_at"`
	CreatedAt      string `json:"created_at"`
}

func listCommissions(ctx context.Context, where string, args []any, page, limit int) ([]commRow, int64) {
	list := []commRow{}
	var count int64
	if globals.DB == nil || globals.DB.Pool == nil {
		return list, 0
	}
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM referral_commissions rc WHERE `+where, args...).Scan(&count)
	offset := (page - 1) * limit
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT rc.id, rc.commission_no, rc.referrer_user_id,
			COALESCE(u.username, ''), COALESCE(t.name, ''),
			rc.order_id, rc.order_amount::text, rc.rate::text, rc.amount::text,
			rc.status, rc.remark,
			COALESCE(to_char(rc.settled_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
			to_char(rc.created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM referral_commissions rc
		LEFT JOIN users u ON u.id = rc.referrer_user_id
		LEFT JOIN tenants t ON t.id = rc.referee_tenant_id
		WHERE `+where+` ORDER BY rc.id DESC LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa(offset), args...)
	if err != nil {
		return list, count
	}
	defer rows.Close()
	for rows.Next() {
		var r commRow
		if rows.Scan(&r.Id, &r.CommissionNo, &r.ReferrerUserId, &r.ReferrerName, &r.RefereeTenant,
			&r.OrderId, &r.OrderAmount, &r.Rate, &r.Amount, &r.Status, &r.Remark, &r.SettledAt, &r.CreatedAt) == nil {
			list = append(list, r)
		}
	}
	return list, count
}

func pageArgs(c *app.RequestContext) (int, int) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}

// MyCommissions GET /v1/referral/commissions 我的佣金明细
func MyCommissions(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		utils.Error(ctx, c, code.ReferralUserIdentityMissing)
		return
	}
	page, limit := pageArgs(c)
	where := "rc.referrer_user_id = $1"
	args := []any{userID}
	if st := c.Query("status"); len(st) > 0 {
		where += " AND rc.status = $2"
		v, _ := strconv.Atoi(string(st))
		args = append(args, v)
	}
	list, count := listCommissions(ctx, where, args, page, limit)
	utils.Ok(ctx, c, code.ReferralSuccess, map[string]any{"list": list, "count": count})
}

// AdminList GET /v1/admin/referral/commissions 管理端佣金列表
func AdminList(ctx context.Context, c *app.RequestContext) {
	page, limit := pageArgs(c)
	where := "1=1"
	args := []any{}
	i := 1
	if st := c.Query("status"); len(st) > 0 {
		v, _ := strconv.Atoi(string(st))
		where += " AND rc.status = $" + strconv.Itoa(i)
		args = append(args, v)
		i++
	}
	if no := c.Query("commission_no"); len(no) > 0 {
		where += " AND rc.commission_no ILIKE $" + strconv.Itoa(i)
		args = append(args, "%"+string(no)+"%")
		i++
	}
	list, count := listCommissions(ctx, where, args, page, limit)
	utils.Ok(ctx, c, code.ReferralSuccess, map[string]any{"list": list, "count": count})
}

// AdminRevoke POST /v1/admin/referral/commissions/:id/revoke 手工冲回
func AdminRevoke(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var orderID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT order_id FROM referral_commissions WHERE id = $1 AND status IN (1,2)`, id).Scan(&orderID); err != nil {
		utils.Error(ctx, c, code.ReferralCommissionNotFound)
		return
	}
	referral_service.ReverseByOrder(ctx, orderID, "管理员手工冲回")
	utils.Ok(ctx, c, code.ReferralSuccess, nil)
}

// AdminSettleNow POST /v1/admin/referral/settle-now 立即结算到期佣金（正常由每日 cron 执行）
func AdminSettleNow(ctx context.Context, c *app.RequestContext) {
	referral_service.SettleDue(ctx)
	utils.Ok(ctx, c, code.ReferralSuccess, nil)
}

// AdminGetConfig GET /v1/admin/referral/config
func AdminGetConfig(ctx context.Context, c *app.RequestContext) {
	out := map[string]string{"rate": "0.10", "settle_delay_days": "7", "enabled": "true"}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT key, value FROM config WHERE key IN ('referral.rate','referral.settle_delay_days','referral.enabled')`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil {
				switch k {
				case "referral.rate":
					out["rate"] = v
				case "referral.settle_delay_days":
					out["settle_delay_days"] = v
				case "referral.enabled":
					out["enabled"] = v
				}
			}
		}
	}
	utils.Ok(ctx, c, code.ReferralSuccess, out)
}

// AdminSetConfig PUT /v1/admin/referral/config
func AdminSetConfig(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Rate            *string `json:"rate"`
		SettleDelayDays *string `json:"settle_delay_days"`
		Enabled         *string `json:"enabled"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	upsert := func(key, val string) {
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO config (key, value, title, description, config_group, user_visible, type)
			VALUES ($1, $2, '推广返佣', '推广返佣配置', 'referral', false, 'string')
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, key, val); err != nil {
			hlog.CtxWarnf(ctx, "referral config upsert %s failed: %v", key, err)
		}
	}
	if b.Rate != nil {
		upsert("referral.rate", *b.Rate)
	}
	if b.SettleDelayDays != nil {
		upsert("referral.settle_delay_days", *b.SettleDelayDays)
	}
	if b.Enabled != nil {
		upsert("referral.enabled", *b.Enabled)
	}
	utils.Ok(ctx, c, code.ReferralSuccess, nil)
}
