package domain_service

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"
)

// 外部注册商插件会经手客户的实名证件（身份证、营业执照照片）：证件随「提交实名」发到
// 插件服务器，再由它转交上游注册商。管理员启用这类插件前，必须先看到这件事并确认。
//
//	GET  /api/v1/admin/domain/registrars/:name/consent   → required / confirmed / notice
//	POST /api/v1/admin/domain/registrars/:name/consent   → 确认（记管理员与时间、插件地址）
//
// 插件管理的「启用」接口挂了闸门（pkg/plugin.RegisterEnableGuard）：需要确认而没确认的，
// 启用直接回 72114，data 里带提示文案，前端弹确认框 → 调确认接口 → 再点启用。
// 插件地址变了（删了重新登记到别的服务器）确认作废，要重新确认。

// ConsentNotice 确认框文案。
const ConsentNotice = "启用后，客户提交域名实名资料时，身份证、营业执照等证件照片会发送到该插件的服务器（%s），再由它转交注册商。平台本地不保存证件照片。请确认你信任这个插件的提供方。"

// Consent 确认状态。
type Consent struct {
	Plugin      string `json:"plugin"`
	Required    bool   `json:"required"`
	Confirmed   bool   `json:"confirmed"`
	BaseURL     string `json:"base_url,omitempty"`
	Notice      string `json:"notice,omitempty"`
	ConfirmedBy int64  `json:"confirmed_by,omitempty"`
	ConfirmedAt string `json:"confirmed_at,omitempty"`
}

type consentRecord struct {
	BaseURL string `json:"base_url"`
	AdminID int64  `json:"admin_id"`
	At      string `json:"at"`
}

// pluginBaseURL 外部插件登记的服务地址（内置插件为空）。
func pluginBaseURL(ctx context.Context, name string) string {
	if !dbReady() {
		return ""
	}
	var u string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT base_url FROM external_plugins WHERE slug = $1`, name).Scan(&u)
	return u
}

// ConsentStatus 查一个注册商插件需不需要确认、确认过没有。
func ConsentStatus(ctx context.Context, name string) (*Consent, *Err) {
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeRegistrar {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	rp, ok := p.(plugin.RegistrarPlugin)
	if !ok {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	c := &Consent{Plugin: name}
	if !plugin.IsExternal(name) && !rp.RegistrarInfo(ctx).SendsDocumentsOffsite {
		return c, nil // 内置插件直连注册商，不经第三方服务器
	}
	c.Required = true
	c.BaseURL = pluginBaseURL(ctx, name)
	host := extplugin.HostOf(c.BaseURL)
	if host == "" {
		host = "插件服务器"
	}
	c.Notice = sprintf(ConsentNotice, host)
	var rec consentRecord
	if getSetting(ctx, settingConsentPrefix+name, &rec) && rec.BaseURL == c.BaseURL {
		c.Confirmed, c.ConfirmedBy, c.ConfirmedAt = true, rec.AdminID, rec.At
	}
	return c, nil
}

// ConfirmConsent 管理员确认。
func ConfirmConsent(ctx context.Context, name string, adminID int64) (*Consent, *Err) {
	c, e := ConsentStatus(ctx, name)
	if e != nil {
		return nil, e
	}
	if !c.Required {
		return c, nil
	}
	rec := consentRecord{BaseURL: c.BaseURL, AdminID: adminID, At: time.Now().Format("2006-01-02 15:04:05")}
	if err := putSetting(ctx, settingConsentPrefix+name, rec, adminID); err != nil {
		return nil, failf(code.DomainSaveFailed, "%v", err)
	}
	return ConsentStatus(ctx, name)
}

func init() {
	plugin.RegisterEnableGuard(func(ctx context.Context, p plugin.Plugin) error {
		if p.Manifest().Type != plugin.TypeRegistrar {
			return nil
		}
		c, e := ConsentStatus(ctx, p.Manifest().Name)
		if e != nil || !c.Required || c.Confirmed {
			return nil
		}
		return &plugin.GuardError{Code: code.DomainConsentRequired, Message: c.Notice,
			Data: map[string]any{"consent": c}}
	})
}
