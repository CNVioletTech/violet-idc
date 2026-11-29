package auth_service

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ContactlessStats 关掉「账号密码登录」之前要知道的数字。
type ContactlessStats struct {
	// Count 没绑手机号也没绑邮箱、也没有第三方登录绑定的正常账号数：
	// 关掉密码登录后它们没有任何办法再登进来。
	Count int64 `json:"count"`
	// OAuthOnly 同样没绑手机号 / 邮箱、但绑了第三方登录的账号数。
	// 它们还能走第三方登录，不计入 Count，单列出来给管理员心里有数。
	OAuthOnly int64 `json:"oauth_only"`
}

// CountContactlessUsers 统计关闭密码登录后会被锁在门外的账号。
//
// 「正常账号」= 未注销且没被管理员禁用 / 锁定（status 3 / 4，与 middleware.BlockedLoginStatus 同一口径）。
// 空串和 NULL 都算没绑：历史数据里两种都有。
func CountContactlessUsers(ctx context.Context) (*ContactlessStats, int) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, code.DBQueryFailed
	}
	var st ContactlessStats
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE NOT has_oauth),
		       COUNT(*) FILTER (WHERE has_oauth)
		  FROM (
			SELECT EXISTS (SELECT 1 FROM user_oauth o WHERE o.user_id = u.id) AS has_oauth
			  FROM users u
			 WHERE u.deleted_at IS NULL
			   AND u.status NOT IN (3, 4)
			   AND COALESCE(u.phone, '') = ''
			   AND COALESCE(u.email, '') = ''
		  ) t`).Scan(&st.Count, &st.OAuthOnly)
	if err != nil {
		hlog.CtxErrorf(ctx, "auth: count contactless users: %v", err)
		return nil, code.DBQueryFailed
	}
	return &st, code.Success
}
