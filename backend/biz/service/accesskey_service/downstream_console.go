package accesskey_service

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"Printf/backend_template/internal/configrows"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// SettingDownstreamConsole 下游控制台域名（#127）：下游站点的客户点「控制台」时打开的网址用哪个域名。
// 控制台页面在本站，网址里会露出本站域名；站长可以另外解析一个不带品牌的域名到本站，填在这里。
// 空 = 用下游对接时连的那个域名。只影响给下游对接系统的网址，自己站上的控制台不变。
const SettingDownstreamConsole = "supply.console_base_url"

func init() {
	configrows.Rows = append(configrows.Rows, configrows.Row{
		Key: SettingDownstreamConsole, Value: "",
		Title: "下游控制台域名", Desc: "仅用于下游客户打开控制台，不影响本站。请先将域名解析到本站并配好 HTTPS 证书，不填则使用本站域名。", Group: "开放接口",
	})
}

var consoleHostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// NormalizeConsoleBase 把站长填的域名整理成「协议://域名[:端口]」；空串合法（不设置）。
// 没写协议按 https；带路径、参数、账号的不收，免得拼出打不开或者指到别处的网址。
func NormalizeConsoleBase(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || !consoleHostRe.MatchString(u.Host) {
		return "", false
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), true
}

// DownstreamConsoleBase 站长设置的下游控制台域名；没设、或库里的值不合格（绕过设置页改的）返回空串。
func DownstreamConsoleBase(ctx context.Context) string {
	if globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	base, ok := NormalizeConsoleBase(configrows.Get(ctx, globals.DB.Pool, SettingDownstreamConsole))
	if !ok {
		return ""
	}
	return base
}

// SaveDownstreamConsole 保存下游控制台域名，返回整理后的值；空 = 不设置。
func SaveDownstreamConsole(ctx context.Context, raw string) (string, int) {
	base, ok := NormalizeConsoleBase(raw)
	if !ok {
		return "", code.AccessKeyConsoleURLInvalid
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
		VALUES ($1, $2, '仅用于下游客户打开控制台，不影响本站。请先将域名解析到本站并配好 HTTPS 证书，不填则使用本站域名。', '下游控制台域名', false, '开放接口', 'text', 0)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, deleted_at = NULL, updated_at = NOW()`,
		SettingDownstreamConsole, base); err != nil {
		hlog.CtxErrorf(ctx, "access key: save downstream console domain: %v", err)
		return "", code.AccessKeySaveFailed
	}
	return base, code.Success
}
