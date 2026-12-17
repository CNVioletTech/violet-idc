package route_policy

import (
	"context"
	"errors"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// isApprovedReseller 已审核的代理商（resellers.status = 2，与会员折扣、开放 API 鉴权同一口径）。
// 读库失败按「不是」处理并记日志：「仅代理商」的线路因此买不了（宁可拦错，不放错），
// 「仅会员」的线路照常——那是绝大多数客户。
func isApprovedReseller(ctx context.Context, tenantID int64) bool {
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var one int
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT 1 FROM resellers WHERE tenant_id = $1 AND status = 2 LIMIT 1`, tenantID).Scan(&one)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			hlog.CtxWarnf(ctx, "route_policy: 查租户 %d 是否代理商失败，按不是处理: %v", tenantID, err)
		}
		return false
	}
	return true
}
