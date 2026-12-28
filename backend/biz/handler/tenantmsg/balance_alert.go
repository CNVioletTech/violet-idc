package tenantmsg

import (
	"context"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/shopspring/decimal"
)

// balanceAlertMax 阈值上限：tenants.balance_alert_threshold 是 numeric(12,2)。
var balanceAlertMax = decimal.RequireFromString("9999999999.99")

// normalizeBalanceAlert 校验客户填的预警阈值，返回两位小数的规范写法。
// 空串与 0 都表示「不单独设置」（回到平台默认）；负数、非数字、超过两位小数、超上限都拒绝。
func normalizeBalanceAlert(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "0.00", true
	}
	d, err := money.ParseStrict(raw)
	if err != nil || d.IsNegative() || d.GreaterThan(balanceAlertMax) || !d.Equal(d.Round(2)) {
		return "", false
	}
	return d.StringFixed(2), true
}

// platformBalanceAlert 平台默认阈值（LOW_BALANCE_THRESHOLD），关闭时为 0.00。
func platformBalanceAlert() string {
	if globals.Cfg == nil {
		return "0.00"
	}
	if d := money.Parse(globals.Cfg.Billing.LowBalanceThreshold); d.IsPositive() {
		return d.StringFixed(2)
	}
	return "0.00"
}

func balanceAlertView(own string) map[string]any {
	ownD := money.Parse(own)
	platform := platformBalanceAlert()
	effective := platform
	if ownD.IsPositive() {
		effective = ownD.StringFixed(2)
	}
	return map[string]any{
		"threshold":        ownD.StringFixed(2), // 自己设的；0.00 = 没设
		"platform_default": platform,            // 平台默认；0.00 = 平台没开
		"effective":        effective,           // 实际生效的；0.00 = 不提醒
		"custom":           ownD.IsPositive(),
	}
}

// GetBalanceAlert GET /v1/asset-accounts/balance-alert
// 余额预警阈值：名下有在用机器、总可用余额低于它时按「消息接收设置」提醒一次；充值回到线上以后再重新算。
func GetBalanceAlert(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var own string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(balance_alert_threshold, 0)::text FROM tenants WHERE id = $1`, tid).Scan(&own); err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, balanceAlertView(own))
}

// SetBalanceAlert PUT /v1/asset-accounts/balance-alert  body: {"threshold":"100"}
// 传 0 或空串 = 取消自己的设置，回到平台默认。
// 路径挂在 /asset-accounts 下：财务子账号可改（见 middleware.financeWritePrefixes），只读子账号不可改。
func SetBalanceAlert(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var b struct {
		Threshold sonicNumber `json:"threshold"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	val, ok := normalizeBalanceAlert(string(b.Threshold))
	if !ok {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE tenants SET balance_alert_threshold = $2::numeric, updated_at = NOW() WHERE id = $1`, tid, val); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, balanceAlertView(val))
}

// sonicNumber 同时接受 JSON 字符串（"100.50"）和数字（100.5）。
type sonicNumber string

func (n *sonicNumber) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "null" {
		*n = ""
		return nil
	}
	*n = sonicNumber(strings.Trim(s, `"`))
	return nil
}
