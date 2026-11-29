package asset_service

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
)

// rechargeMinKey 最低充值金额（config 表，后台「系统配置 → 财务」可改）。
// 留空或 0 = 不限制；充值金额由用户自己填，页面上的快选金额只是参考。
const rechargeMinKey = "finance.recharge_min_amount"

// EnsureRechargeConfig 把最低充值金额这条配置补进 config 表（已存在不动，保运营改过的值）。
// 在线更新只换二进制、不会重跑 seed，所以放启动时做，老站升上来后台才看得到这一项。
func EnsureRechargeConfig(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, title, description, user_visible, config_group, type, sort_order, created_at, updated_at)
		VALUES ($1, '', '最低充值金额(元)', '用户单笔充值的最低金额，如 10；留空或 0 = 不限制', false, '财务', 'text', 0, NOW(), NOW())
		ON CONFLICT (key) DO NOTHING`, rechargeMinKey); err != nil {
		hlog.CtxWarnf(ctx, "EnsureRechargeConfig: %v", err)
	}
}

// RechargeMinAmount 当前生效的最低充值金额；未配置/非法/非正数都视为不限制（返回 0）。
func RechargeMinAmount(ctx context.Context) decimal.Decimal {
	if globals.DB == nil || globals.DB.Pool == nil {
		return decimal.Zero
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT value FROM config WHERE key = $1`, rechargeMinKey).Scan(&v); err != nil {
		return decimal.Zero
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return decimal.Zero
	}
	d, err := money.ParseStrict(v)
	if err != nil || !d.IsPositive() {
		return decimal.Zero
	}
	return d
}
