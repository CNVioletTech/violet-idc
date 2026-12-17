package crm

import (
	"context"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
)

type refereeRow struct {
	UserId     int64  `json:"user_id"`
	Username   string `json:"username"`
	TenantId   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	BoundAt    string `json:"bound_at"`
}

// Referral GET /api/v1/admin/tenants/:id/referral
//
// 该客户在推广体系里的两个身份：作为被推荐人（谁推荐了他）、作为推广人
// （他推荐了谁、佣金合计/待结/已结）。数据都在 referrals / referral_commissions，
// 之前只有全局返佣列表和用户端「我的推广」，管理员看单个客户时无从关联。
func Referral(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	var userID int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT user_id FROM tenants WHERE id = $1`, tid).Scan(&userID)

	out := map[string]any{
		"referrer":         nil,
		"invited_count":    int64(0),
		"total_amount":     "0.00",
		"pending_amount":   "0.00",
		"settled_amount":   "0.00",
		"revoked_amount":   "0.00",
		"referees":         []refereeRow{},
		"commission_count": int64(0),
	}
	// 谁推荐了他
	var rUserID, rTenantID int64
	var rUsername, rTenantName, boundAt string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT r.referrer_user_id, COALESCE(u.username, ''), COALESCE(t.id, 0), COALESCE(t.name, ''),
		       to_char(r.created_at, '`+timeFmt+`')
		  FROM referrals r
		  LEFT JOIN users u ON u.id = r.referrer_user_id
		  LEFT JOIN tenants t ON t.user_id = r.referrer_user_id AND t.deleted_at IS NULL
		 WHERE r.referee_user_id = $1`, userID).Scan(&rUserID, &rUsername, &rTenantID, &rTenantName, &boundAt); err == nil {
		out["referrer"] = refereeRow{UserId: rUserID, Username: rUsername, TenantId: rTenantID, TenantName: rTenantName, BoundAt: boundAt}
	}
	// 他推荐了谁
	referees := []refereeRow{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT r.referee_user_id, COALESCE(u.username, ''), COALESCE(t.id, 0), COALESCE(t.name, ''),
		       to_char(r.created_at, '`+timeFmt+`')
		  FROM referrals r
		  LEFT JOIN users u ON u.id = r.referee_user_id
		  LEFT JOIN tenants t ON t.user_id = r.referee_user_id AND t.deleted_at IS NULL
		 WHERE r.referrer_user_id = $1 ORDER BY r.id DESC LIMIT 200`, userID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r refereeRow
			if rows.Scan(&r.UserId, &r.Username, &r.TenantId, &r.TenantName, &r.BoundAt) == nil {
				referees = append(referees, r)
			}
		}
	}
	out["referees"] = referees
	out["invited_count"] = int64(len(referees))
	// 佣金：1待结算 2已结算 3已冲回
	var total, pending, settled, revoked string
	var n int64
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount) FILTER (WHERE status IN (1,2)), 0)::text,
		       COALESCE(SUM(amount) FILTER (WHERE status = 1), 0)::text,
		       COALESCE(SUM(amount) FILTER (WHERE status = 2), 0)::text,
		       COALESCE(SUM(amount) FILTER (WHERE status = 3), 0)::text,
		       COUNT(*)
		  FROM referral_commissions WHERE referrer_user_id = $1`, userID).Scan(&total, &pending, &settled, &revoked, &n)
	out["total_amount"] = money.Normalize(total)
	out["pending_amount"] = money.Normalize(pending)
	out["settled_amount"] = money.Normalize(settled)
	out["revoked_amount"] = money.Normalize(revoked)
	out["commission_count"] = n
	utils.Ok(ctx, c, code.CrmSuccess, out)
}
