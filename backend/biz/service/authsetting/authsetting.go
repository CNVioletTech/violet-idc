// Package authsetting 登录 / 注册 / 验证码相关的运营开关。
//
// 落 site_configs（KV 表，config_group = auth），后台「登录注册设置」页维护；
// 出厂键由 Defaults 提供，sitecms.EnsureConfigDefaults 启动时补齐。
// 读取带 10s 进程内缓存：登录页/注册/发码每次都要看这些开关，不该每次打库。
package authsetting

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Group site_configs.config_group 取值。
const Group = "auth"

// 配置键。
const (
	KeyLoginPassword  = "auth.login_password"   // 账号密码登录
	KeyLoginEmailCode = "auth.login_email_code" // 邮箱验证码登录
	KeyLoginSMSCode   = "auth.login_sms_code"   // 手机验证码登录
	// KeyLoginCodeAutoRegister 验证码登录时，没注册过的手机号 / 邮箱验证通过直接建号。
	//
	// 是否真的生效还要看「开放注册」和「注册强制绑定」，见 Settings.AutoRegisterVia。
	// 打开后发码接口变成一台"往任意号码发短信"的机器（以前未绑定的号码静默不发），
	// 所以发码前的人机验证跟着强制打开，见 parse。
	KeyLoginCodeAutoRegister = "auth.login_code_auto_register"
	KeyRegisterEnabled       = "auth.register_enabled"    // 开放注册
	KeyRegisterRequire       = "auth.register_require"    // 注册强制绑定：none/email/phone/either/both
	KeyCaptchaProvider       = "auth.captcha_provider"    // 验证码插件名；空 = 自动（第一个已启用，否则内置）
	KeyCaptchaLogin          = "auth.captcha_login"       // 登录需要验证码
	KeyCaptchaRegister       = "auth.captcha_register"    // 注册需要验证码
	KeyCaptchaSendCode       = "auth.captcha_send_code"   // 发送邮件/短信验证码前需要验证码
	KeyCaptchaAdminLogin     = "auth.captcha_admin_login" // 管理员登录需要验证码
	KeyCodeTTLMinutes        = "auth.code_ttl_minutes"    // 邮件/短信验证码有效分钟
	KeyCodeInterval          = "auth.code_send_interval"  // 同一目标两次发送最小间隔（秒）
	KeyCodeDailyLimit        = "auth.code_daily_limit"    // 同一目标每日发送上限
	KeyCodeLength            = "auth.code_length"         // 验证码位数 4-8
	KeyAgreementRequired     = "auth.agreement_required"  // 注册/登录必须勾选协议（协议 = 公告分类 agreement 的已发布文章）
	// KeyAdminSelfPassword 管理员能不能自己改自己的密码（PUT /api/v1/admin/password）。
	//
	// 关掉之后改密只能由超管在「管理员管理」里重置。这条开关不走菜单权限：
	// 那个接口在 adminAuthWhitelist 里（见 biz/middleware/admin_authority.go），
	// 任何角色都放行，配权限拦不住它。
	KeyAdminSelfPassword = "auth.admin_self_password"
)

// AgreementCategory 公告分类：用户协议 / 隐私政策等条款文章。
// 登录注册页展示这一分类下全部已发布公告；租户工作台的公告列表会把它过滤掉。
const AgreementCategory = "agreement"

// 注册强制绑定取值。
const (
	RequireNone   = "none"
	RequireEmail  = "email"
	RequirePhone  = "phone"
	RequireEither = "either"
	RequireBoth   = "both"
)

// Default 一个出厂配置项。
type Default struct {
	Key   string
	Label string
	Type  string // bool / select / number / text
	Sort  int
	Value string
	Help  string
}

// Defaults 出厂配置（顺序即后台展示顺序）。
func Defaults() []Default {
	return []Default{
		{KeyLoginPassword, "账号密码登录", "bool", 10, "true", "关闭后只能用验证码或第三方登录"},
		{KeyLoginEmailCode, "邮箱验证码登录", "bool", 20, "true", "需启用邮件通知插件"},
		{KeyLoginSMSCode, "手机验证码登录", "bool", 30, "true", "需启用短信通知插件"},
		{KeyLoginCodeAutoRegister, "验证码登录时，未注册的手机号 / 邮箱自动注册", "bool", 35, "false",
			"需同时开放注册。注册强制绑定为「邮箱和手机号都要」时不生效；强制绑定邮箱时只对邮箱生效，强制绑定手机号时只对手机号生效。开启后发送验证码前一律需要人机验证"},
		{KeyRegisterEnabled, "开放注册", "bool", 40, "true", ""},
		{KeyRegisterRequire, "注册强制绑定", "select", 50, RequireNone, "none 不强制；email 必须邮箱；phone 必须手机号；either 二选一；both 两者都要"},
		{KeyCaptchaProvider, "验证码插件", "select", 60, "", "留空自动选择第一个已启用的验证码插件，都未启用时用内置图形验证码"},
		{KeyCaptchaLogin, "登录需要验证码", "bool", 70, "false", ""},
		{KeyCaptchaRegister, "注册需要验证码", "bool", 80, "false", "第三方商店模板若未适配验证码，打开后其注册页会失效"},
		{KeyCaptchaSendCode, "发送验证码前需要人机验证", "bool", 90, "true", "防止邮件/短信被脚本刷爆。开启「验证码登录时自动注册」后强制开启"},
		{KeyCaptchaAdminLogin, "管理员登录需要验证码", "bool", 100, "false", ""},
		{KeyCodeTTLMinutes, "验证码有效期（分钟）", "number", 110, "10", "1-60"},
		{KeyCodeInterval, "重发间隔（秒）", "number", 120, "60", "同一邮箱/手机号两次发送的最小间隔"},
		{KeyCodeDailyLimit, "每日发送上限", "number", 130, "10", "同一邮箱/手机号每天最多收几条"},
		{KeyCodeLength, "验证码位数", "number", 140, "6", "4-8"},
		{KeyAgreementRequired, "注册/登录需勾选协议", "bool", 150, "true", "协议文章在「网站公告」里新建，分类选「协议条款」并发布；没有已发布的协议文章时不显示勾选框"},
		{KeyAdminSelfPassword, "管理员自助改密码", "bool", 160, "true", "关闭后管理员不能自己改密码，只能由超管在「管理员管理」里重置。还在用部署时初始密码的账号不受这条限制，否则首次部署会被锁死"},
	}
}

// Settings 解析后的开关。
type Settings struct {
	LoginPassword  bool
	LoginEmailCode bool
	LoginSMSCode   bool
	// LoginCodeAutoRegister 开关原值；某个渠道实际能不能自动注册看 AutoRegisterVia。
	LoginCodeAutoRegister bool
	RegisterEnabled       bool
	RegisterRequire       string
	CaptchaProvider       string
	CaptchaLogin          bool
	CaptchaRegister       bool
	CaptchaSendCode       bool
	CaptchaAdminLogin     bool
	CodeTTL               time.Duration
	CodeInterval          time.Duration
	CodeDailyLimit        int
	CodeLength            int
	AgreementRequired     bool
	AdminSelfPassword     bool
}

const cacheTTL = 10 * time.Second

var (
	mu       sync.Mutex
	cached   *Settings
	cachedAt time.Time
)

// Load 读取当前设置（带短缓存；库不可用时返回出厂值）。
func Load(ctx context.Context) Settings {
	mu.Lock()
	defer mu.Unlock()
	if cached != nil && time.Since(cachedAt) < cacheTTL {
		return *cached
	}
	s := parse(fetch(ctx))
	cached, cachedAt = &s, time.Now()
	return s
}

// Invalidate 后台保存后调用，让下一次读取立刻生效。
func Invalidate() {
	mu.Lock()
	cached = nil
	mu.Unlock()
}

func fetch(ctx context.Context) map[string]string {
	out := map[string]string{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT config_key, config_value FROM site_configs WHERE config_group = $1`, Group)
	if err != nil {
		hlog.CtxWarnf(ctx, "authsetting: query failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

// parse 缺省值取 Defaults；非法值回落到出厂值。
func parse(kv map[string]string) Settings {
	get := func(key string) string {
		if v, ok := kv[key]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		for _, d := range Defaults() {
			if d.Key == key {
				return d.Value
			}
		}
		return ""
	}
	b := func(key string) bool { return IsTrue(get(key)) }
	n := func(key string, lo, hi, def int) int {
		v, err := strconv.Atoi(get(key))
		if err != nil || v < lo || v > hi {
			return def
		}
		return v
	}
	req := get(KeyRegisterRequire)
	switch req {
	case RequireNone, RequireEmail, RequirePhone, RequireEither, RequireBoth:
	default:
		req = RequireNone
	}
	return Settings{
		LoginPassword:  b(KeyLoginPassword),
		LoginEmailCode: b(KeyLoginEmailCode),
		LoginSMSCode:   b(KeyLoginSMSCode),
		// 验证码登录自动注册打开时，未注册的号码也会真的收到短信 / 邮件，
		// 发码前的人机验证必须跟着开，否则就是一台免费的短信轰炸机。
		// 在这里合并而不是在各个检查点各判一次：captcha_service.Required、
		// /auth/options 下发给前端的开关、第三方商店模板读到的都是同一个值。
		LoginCodeAutoRegister: b(KeyLoginCodeAutoRegister),
		CaptchaSendCode:       b(KeyCaptchaSendCode) || b(KeyLoginCodeAutoRegister),
		RegisterEnabled:       b(KeyRegisterEnabled),
		RegisterRequire:       req,
		CaptchaProvider:       get(KeyCaptchaProvider),
		CaptchaLogin:          b(KeyCaptchaLogin),
		CaptchaRegister:       b(KeyCaptchaRegister),
		CaptchaAdminLogin:     b(KeyCaptchaAdminLogin),
		CodeTTL:               time.Duration(n(KeyCodeTTLMinutes, 1, 60, 10)) * time.Minute,
		CodeInterval:          time.Duration(n(KeyCodeInterval, 10, 3600, 60)) * time.Second,
		CodeDailyLimit:        n(KeyCodeDailyLimit, 1, 1000, 10),
		CodeLength:            n(KeyCodeLength, 4, 8, 6),
		AgreementRequired:     b(KeyAgreementRequired),
		AdminSelfPassword:     b(KeyAdminSelfPassword),
	}
}

// 验证码渠道名（与 verify_code_service.Channel 取值一致；这里不 import 那个包，避免环）。
const (
	ChannelEmail = "email"
	ChannelSMS   = "sms"
)

// AutoRegisterVia 验证码登录时，没注册过的该渠道目标（邮箱 / 手机号）能否直接建号。
//
// 三个条件同时满足：开关打开、开放注册、该渠道的验证码登录开着，且「注册强制绑定」
// 能被这一个渠道满足——自动注册只拿得到一样联系方式：
//
//	none   两个渠道都行
//	either 两个渠道都行
//	phone  只有短信
//	email  只有邮件
//	both   都不行（一样联系方式凑不齐两样）
//
// 不看渠道插件是否启用：那是发码时的事（verify_code_service.ChannelAvailable）。
func (s Settings) AutoRegisterVia(channel string) bool {
	if !s.LoginCodeAutoRegister || !s.RegisterEnabled {
		return false
	}
	switch channel {
	case ChannelSMS:
		if !s.LoginSMSCode {
			return false
		}
		return s.RegisterRequire == RequireNone || s.RegisterRequire == RequireEither || s.RegisterRequire == RequirePhone
	case ChannelEmail:
		if !s.LoginEmailCode {
			return false
		}
		return s.RegisterRequire == RequireNone || s.RegisterRequire == RequireEither || s.RegisterRequire == RequireEmail
	}
	return false
}

// IsTrue 布尔配置值解析。
func IsTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Parse 供测试与调试：从 KV 解析（不走库）。
func Parse(kv map[string]string) Settings { return parse(kv) }

// Prime 把一份设置直接塞进缓存，直到下一次 Invalidate。只给其它包的测试用：
// 脱库跑的时候 Load 只能读到出厂值，测不了"开关打开"的分支。生产代码不要调。
func Prime(s Settings) {
	mu.Lock()
	// cachedAt 放到很远的将来，Load 的 TTL 判断永远命中缓存
	cached, cachedAt = &s, time.Now().Add(24*time.Hour)
	mu.Unlock()
}
