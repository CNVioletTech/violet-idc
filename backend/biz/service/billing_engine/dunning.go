package billing_engine

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// dunningSettings 催收流程参数。宽限期/保留期/滞纳金运营可在「系统配置」里调，
// config 表（key/value）优先，未配置回退环境变量默认（BillingConfig）。
// 配置键（seed 会种默认行）：
//
//	billing.grace_days      欠费宽限期(天)，空=用环境变量
//	billing.retain_days     停机保留期(天)，空=用环境变量
//	billing.late_fee_mode   滞纳金模式 none/fixed/percent（默认 none 不收）
//	billing.late_fee_value  滞纳金值：fixed=元；percent=账单金额百分比(如 5 表示 5%)
type dunningSettings struct {
	GraceDays    int
	RetainDays   int
	LateFeeMode  string
	LateFeeValue string
}

// configValue 读 config 表单键（无表/无行返回空串）。
func configValue(ctx context.Context, key string) string {
	if globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT value FROM config WHERE key = $1`, key).Scan(&v); err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

// loadDunningSettings 合并 config 表与环境变量默认。
func loadDunningSettings(ctx context.Context, cfg *config.BillingConfig) dunningSettings {
	s := dunningSettings{
		GraceDays:   cfg.GraceDays,
		RetainDays:  cfg.RetainDays,
		LateFeeMode: "none",
	}
	if v := configValue(ctx, "billing.grace_days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			s.GraceDays = n
		}
	}
	if v := configValue(ctx, "billing.retain_days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			s.RetainDays = n
		}
	}
	if v := configValue(ctx, "billing.late_fee_mode"); v == "fixed" || v == "percent" {
		s.LateFeeMode = v
		s.LateFeeValue = configValue(ctx, "billing.late_fee_value")
	}
	return s
}

// lateFeeFor 计算一张账单的滞纳金（mode=none 或值非法返回零）。
func (s dunningSettings) lateFeeFor(totalAmount string) decimal.Decimal {
	v := money.Parse(s.LateFeeValue)
	if !v.IsPositive() {
		return decimal.Zero
	}
	switch s.LateFeeMode {
	case "fixed":
		return v.Round(2)
	case "percent":
		return money.Parse(totalAmount).Mul(v).Div(decimal.NewFromInt(100)).Round(2)
	}
	return decimal.Zero
}

// applyLateFee 给逾期账单一次性加收滞纳金（幂等：extra.late_fee 已存在则跳过）。
// 只计入 adjustment_amount：应付口径是 total_amount + adjustment_amount - paid_amount
// （billing_aggregate_repo.PayInvoice），两处都加等于把滞纳金收两遍。
// 金额与时间记进 extra 便于对账与展示。
func applyLateFee(ctx context.Context, s dunningSettings, invoiceID int64, totalAmount string) {
	if s.LateFeeMode == "none" {
		return
	}
	fee := s.lateFeeFor(totalAmount)
	if !fee.IsPositive() {
		return
	}
	feeStr := money.Format(fee)
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE invoices
		SET adjustment_amount = adjustment_amount + $2::numeric,
		    extra = COALESCE(extra, '{}'::jsonb) ||
		            jsonb_build_object('late_fee', $2::text,
		                               'late_fee_at', to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SSOF')),
		    updated_at = NOW()
		WHERE id = $1 AND status = 2
		  AND NOT (COALESCE(extra, '{}'::jsonb) ? 'late_fee')`, invoiceID, feeStr)
	if err != nil {
		hlog.CtxErrorf(ctx, "dunning: apply late fee to invoice %d failed: %v", invoiceID, err)
		return
	}
	if tag.RowsAffected() > 0 {
		hlog.CtxWarnf(ctx, "dunning: invoice %d late fee %s applied (%s)", invoiceID, feeStr, s.LateFeeMode)
	}
}
