package mail_service

import (
	"context"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const settingGeneral = "general"

// DefaultNoRefundNotice 下单页「开通后不退款」提示的默认文案。
const DefaultNoRefundNotice = "企业邮箱开通后不支持退款，请确认版本、用户数和年限后再下单。开通失败的会自动退回余额。"

// Markup 加价规则。
type Markup struct {
	Type  string `json:"type"`  // percent（按成本百分比）/ fixed（每用户每年成本加固定金额）
	Value string `json:"value"` // percent 填百分数（20 = 加 20%）；fixed 填元
}

// Settings 企业邮箱业务设置（后台「企业邮箱 › 设置」）。
type Settings struct {
	// DefaultMarkup 默认加价规则：版本没单独设规则、也没手填价格时用它。
	DefaultMarkup Markup `json:"default_markup"`
	// MinUsers 最少购买用户数（默认 5）；与服务商、版本声明的取较大值。
	MinUsers int `json:"min_users"`
	// MaxUsers 一个邮箱最多用户数（默认 1000）；与服务商、版本声明的取较小值。
	MaxUsers int `json:"max_users"`
	// MaxYears 一次最多买 / 续几年（默认 5）。
	MaxYears int `json:"max_years"`
	// AutoRenewDaysBefore 到期前多少天尝试自动续费（扣余额）。
	AutoRenewDaysBefore int `json:"auto_renew_days_before"`
	// ReminderDays 到期提醒的几个档位（天），如 [30, 7, 1]。
	ReminderDays []int `json:"reminder_days"`
	// GraceDays 过期后保留多少天可以续费；过了本地标为已关闭（以上游同步为准，这里是兜底）。
	GraceDays int `json:"grace_days"`
	// NoRefundNotice 下单页「开通后不退款」提示文案。
	NoRefundNotice string `json:"no_refund_notice"`
}

// DefaultSettings 出厂设置。
func DefaultSettings() Settings {
	return Settings{
		DefaultMarkup:       Markup{Type: "percent", Value: "0"},
		MinUsers:            5,
		MaxUsers:            1000,
		MaxYears:            5,
		AutoRenewDaysBefore: 15,
		ReminderDays:        []int{30, 7, 1},
		GraceDays:           30,
		NoRefundNotice:      DefaultNoRefundNotice,
	}
}

// LoadSettings 读设置（缺的项补默认值）。
func LoadSettings(ctx context.Context) Settings {
	s := DefaultSettings()
	if !dbReady() {
		return s
	}
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT value::text FROM mail_settings WHERE key = $1`, settingGeneral).Scan(&raw); err != nil {
		return s
	}
	var got Settings
	if err := sonic.UnmarshalString(raw, &got); err != nil {
		hlog.CtxWarnf(ctx, "mail: settings 解析失败，用默认值: %v", err)
		return s
	}
	if got.DefaultMarkup.Type != "" {
		s.DefaultMarkup = got.DefaultMarkup
	}
	if got.MinUsers > 0 {
		s.MinUsers = got.MinUsers
	}
	if got.MaxUsers > 0 {
		s.MaxUsers = got.MaxUsers
	}
	if got.MaxYears > 0 {
		s.MaxYears = got.MaxYears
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
	if strings.TrimSpace(got.NoRefundNotice) != "" {
		s.NoRefundNotice = strings.TrimSpace(got.NoRefundNotice)
	}
	return s
}

// validMarkup 校验加价规则。空类型表示「不设」（版本级规则用）。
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
		return failf(code.MailPriceInvalid, "默认加价规则不合法")
	}
	if s.MinUsers < 1 || s.MinUsers > 1000 {
		return failf(code.MailInvalidRequest, "最少用户数应在 1–1000 之间")
	}
	if s.MaxUsers < s.MinUsers || s.MaxUsers > 100000 {
		return failf(code.MailInvalidRequest, "最多用户数应不少于最少用户数，且不超过 100000")
	}
	if s.MaxYears < 1 || s.MaxYears > 10 {
		return failf(code.MailInvalidRequest, "最多年限应在 1–10 之间")
	}
	if s.AutoRenewDaysBefore < 1 || s.AutoRenewDaysBefore > 60 {
		return failf(code.MailInvalidRequest, "自动续费提前天数应在 1–60 之间")
	}
	if len(s.ReminderDays) == 0 || len(s.ReminderDays) > 5 {
		return failf(code.MailInvalidRequest, "到期提醒档位 1–5 个")
	}
	for _, d := range s.ReminderDays {
		if d < 1 || d > 90 {
			return failf(code.MailInvalidRequest, "到期提醒天数应在 1–90 之间")
		}
	}
	if s.GraceDays < 1 || s.GraceDays > 180 {
		return failf(code.MailInvalidRequest, "过期保留天数应在 1–180 之间")
	}
	s.NoRefundNotice = strings.TrimSpace(s.NoRefundNotice)
	if s.NoRefundNotice == "" {
		s.NoRefundNotice = DefaultNoRefundNotice
	}
	if len([]rune(s.NoRefundNotice)) > 300 {
		return failf(code.MailInvalidRequest, "不退款提示最多 300 字")
	}
	s.DefaultMarkup.Value = money.Normalize(strings.TrimSpace(s.DefaultMarkup.Value))
	if err := putSetting(ctx, settingGeneral, s, adminID); err != nil {
		return failf(code.MailSaveFailed, "%v", err)
	}
	invalidateEditionCache()
	return nil
}

func putSetting(ctx context.Context, key string, v any, adminID int64) error {
	_, err := globals.DB.Pool.Exec(ctx, `INSERT INTO mail_settings (key, value, updated_by, updated_at)
		VALUES ($1, $2::jsonb, $3, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		key, jsonStr(v), adminID)
	return err
}
