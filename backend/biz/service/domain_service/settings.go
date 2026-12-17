package domain_service

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 设置键（domain_settings.key）。
const (
	settingGeneral       = "general"
	settingConsentPrefix = "consent:"
)

// Markup 加价规则。
type Markup struct {
	Type  string `json:"type"`  // percent（按成本百分比）/ fixed（成本加固定金额）
	Value string `json:"value"` // percent 填百分数（20 = 加 20%）；fixed 填元
}

// Settings 域名业务设置（后台「域名设置」）。
type Settings struct {
	// DefaultMarkup 默认加价规则：后缀没单独设规则、也没手填价格时用它。
	DefaultMarkup Markup `json:"default_markup"`
	// AutoRenewDaysBefore 到期前多少天尝试自动续费（扣余额）。
	AutoRenewDaysBefore int `json:"auto_renew_days_before"`
	// ReminderDays 到期提醒的几个档位（天），如 [30, 7, 1]。
	ReminderDays []int `json:"reminder_days"`
	// GraceDays 过期后可直接续费的天数；过了进入赎回期。以上游同步为准，这里是本地推算的兜底。
	GraceDays int `json:"grace_days"`
	// RedemptionDays 赎回期天数；过了视为已删除。
	RedemptionDays int `json:"redemption_days"`
	// GuestCaptcha 访客查询要人机验证（默认 true）。
	GuestCaptcha bool `json:"guest_captcha"`
	// UserQueryLimit 登录用户 10 分钟内免验证的查询次数，超过要人机验证。
	UserQueryLimit int `json:"user_query_limit"`
}

// DefaultSettings 出厂设置。
func DefaultSettings() Settings {
	return Settings{
		DefaultMarkup:       Markup{Type: "percent", Value: "0"},
		AutoRenewDaysBefore: 15,
		ReminderDays:        []int{30, 7, 1},
		GraceDays:           30,
		RedemptionDays:      30,
		GuestCaptcha:        true,
		UserQueryLimit:      60,
	}
}

// LoadSettings 读设置（缺的项补默认值）。
func LoadSettings(ctx context.Context) Settings {
	s := DefaultSettings()
	if !dbReady() {
		return s
	}
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT value::text FROM domain_settings WHERE key = $1`, settingGeneral).Scan(&raw); err != nil {
		return s
	}
	var got Settings
	got.GuestCaptcha = true
	if err := sonic.UnmarshalString(raw, &got); err != nil {
		hlog.CtxWarnf(ctx, "domain: settings 解析失败，用默认值: %v", err)
		return s
	}
	if got.DefaultMarkup.Type != "" {
		s.DefaultMarkup = got.DefaultMarkup
	}
	if got.AutoRenewDaysBefore > 0 {
		s.AutoRenewDaysBefore = got.AutoRenewDaysBefore
	}
	if len(got.ReminderDays) > 0 {
		s.ReminderDays = got.ReminderDays
	}
	if got.GraceDays > 0 {
		s.GraceDays = got.GraceDays
	}
	if got.RedemptionDays > 0 {
		s.RedemptionDays = got.RedemptionDays
	}
	if got.UserQueryLimit > 0 {
		s.UserQueryLimit = got.UserQueryLimit
	}
	s.GuestCaptcha = got.GuestCaptcha
	return s
}

// validMarkup 校验加价规则。空类型表示「不设」（后缀级规则用）。
func validMarkup(m Markup, allowEmpty bool) bool {
	switch strings.TrimSpace(m.Type) {
	case "":
		return allowEmpty
	case "percent", "fixed":
		d, err := money.ParseStrict(strings.TrimSpace(m.Value))
		if err != nil || d.IsNegative() {
			return false
		}
		if m.Type == "percent" && d.GreaterThan(money.Parse("1000")) {
			return false
		}
		return true
	}
	return false
}

// SaveSettings 保存设置。
func SaveSettings(ctx context.Context, s Settings, adminID int64) *Err {
	if !validMarkup(s.DefaultMarkup, false) {
		return failf(code.DomainPriceInvalid, "默认加价规则不合法")
	}
	if s.AutoRenewDaysBefore < 1 || s.AutoRenewDaysBefore > 60 {
		return failf(code.DomainInvalidRequest, "自动续费提前天数应在 1–60 之间")
	}
	if len(s.ReminderDays) == 0 || len(s.ReminderDays) > 5 {
		return failf(code.DomainInvalidRequest, "到期提醒档位 1–5 个")
	}
	for _, d := range s.ReminderDays {
		if d < 1 || d > 90 {
			return failf(code.DomainInvalidRequest, "到期提醒天数应在 1–90 之间")
		}
	}
	if s.GraceDays < 0 || s.GraceDays > 90 || s.RedemptionDays < 0 || s.RedemptionDays > 90 {
		return failf(code.DomainInvalidRequest, "宽限期 / 赎回期应在 0–90 天之间")
	}
	if s.UserQueryLimit < 1 {
		s.UserQueryLimit = DefaultSettings().UserQueryLimit
	}
	s.DefaultMarkup.Value = money.Normalize(strings.TrimSpace(s.DefaultMarkup.Value))
	if err := putSetting(ctx, settingGeneral, s, adminID); err != nil {
		return failf(code.DomainSaveFailed, "%v", err)
	}
	invalidateSuffixCache()
	return nil
}

func putSetting(ctx context.Context, key string, v any, adminID int64) error {
	_, err := globals.DB.Pool.Exec(ctx, `INSERT INTO domain_settings (key, value, updated_by, updated_at)
		VALUES ($1, $2::jsonb, $3, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		key, jsonStr(v), adminID)
	return err
}

func getSetting(ctx context.Context, key string, out any) bool {
	if !dbReady() {
		return false
	}
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT value::text FROM domain_settings WHERE key = $1`, key).Scan(&raw); err != nil {
		return false
	}
	return sonic.UnmarshalString(raw, out) == nil
}

func itoa(n int) string { return strconv.Itoa(n) }
