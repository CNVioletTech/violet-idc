package zone_policy

import (
	"context"
	"errors"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// productRealNamePolicy 读 product_compliance.realname_policy。
//
// 没有这一行 / 表还没建（关了自动迁移的环境升级后可能还没建）→ inherit；其它读失败也按 inherit 处理并记日志，
// 与可用区设置读失败同一个取舍（zonePolicies）：读失败就拦，会让所有订单都下不了。
func productRealNamePolicy(ctx context.Context, productID int64) string {
	if globals.DB == nil || globals.DB.Pool == nil {
		return entity.ZonePolicyInherit
	}
	var p string
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT realname_policy FROM product_compliance WHERE product_id = $1`, productID).Scan(&p)
	if err != nil {
		var pe *pgconn.PgError
		if !errors.Is(err, pgx.ErrNoRows) && !(errors.As(err, &pe) && pe.Code == "42P01") {
			hlog.CtxWarnf(ctx, "zone_policy: 读商品 %d 的实名要求失败，按跟随处理: %v", productID, err)
		}
		return entity.ZonePolicyInherit
	}
	if !ValidProductRealNamePolicy(p) {
		return entity.ZonePolicyInherit
	}
	return p
}
