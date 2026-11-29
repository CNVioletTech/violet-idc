package plugin

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// 本文件是「企业邮箱服务商」插件类型的驱动接口（契约 v1，文档 docs/mail-provider-plugin.md）。
//
// 设计要点（与注册商 registrar.go 同一套思路）：
//   - **异步**：开通、续费、改用户数、升级版本、换域名都是「提交 → 拿上游任务号 → 轮询结果」。
//     上游当场就有结果的（西部数码企业邮局就是同步的），提交时直接回 Status=success/failed，平台不再轮询。
//   - 查域名能否开通、拉成本价、查邮箱信息、重置管理员密码、取解析记录是**同步**的。
//   - 版本（标准版 / Pro / 外贸版…）由插件在 MailInfo().Editions 里声明，后台按版本配价格与上下架。
//   - 可选能力（升级版本、换绑域名）由 MailInfo().Features 声明并实现对应接口，两者都满足平台才会调。
//   - 计价单位是「用户 × 年」，成本价按每用户每年给（首年、续费、加用户单价三个价）。
//
// 版本：本接口与外部 HTTP 协议同为 v1（路径前缀 /mail/v1/）。不兼容的改动出 v2，v1 至少再保留两个功能版。

// TypeMailProvider 企业邮箱服务商插件类型。
const TypeMailProvider Type = "mail_provider"

// MailProviderContractVersion 邮箱服务商驱动契约版本（进程内接口与外部 HTTP 协议同号）。
const MailProviderContractVersion = 1

// MailProviderPlugin 企业邮箱服务商插件。
//
// 约定：
//   - 邮箱域名一律小写 ASCII（中文域名已转 punycode），不带结尾的点。
//   - 一个邮箱在上游的标识是 MailRef：开通成功时回 MailboxInfo.UpstreamID（上游没有单独编号的，
//     如西部数码按域名管理，留空即可，之后平台按 Domain 找）。
//   - 提交类方法带 IdempotencyKey，同一个 key 重复提交必须返回同一个上游任务，不能重复扣上游的钱。
//   - 失败用 *MailError 返回，Code 取 MailErr* 常量；普通 error 一律当临时错误重试。
type MailProviderPlugin interface {
	Plugin

	// MailInfo 能力与版本声明。会被频繁调用，实现里不要发网络请求。
	MailInfo(ctx context.Context) MailProviderInfo

	// Prices 每个版本的上游成本价（每用户每年）。后台「同步价格」调它。
	Prices(ctx context.Context) ([]MailEditionPrice, error)

	// CheckDomain 这个域名能不能开通企业邮箱（上游已有邮箱、域名被占用等回 Available=false + Reason）。
	CheckDomain(ctx context.Context, domain string) (*MailDomainCheck, error)

	// Create 开通（异步）。
	Create(ctx context.Context, req MailCreateRequest) (*MailOpHandle, error)

	// Renew 续费（异步）。
	Renew(ctx context.Context, req MailRenewRequest) (*MailOpHandle, error)

	// SetUsers 把用户数改成 Users（只会变多；平台已按剩余时间向客户收了差价）。异步。
	SetUsers(ctx context.Context, req MailUsersRequest) (*MailOpHandle, error)

	// QueryTask 轮询一个提交过的任务。
	QueryTask(ctx context.Context, q MailTaskQuery) (*MailOpHandle, error)

	// Describe 查邮箱在上游的当前状态（到期时间、用户数、版本…）。后台「同步状态」调它。
	Describe(ctx context.Context, ref MailRef) (*MailboxInfo, error)

	// ResetAdminPassword 重置邮箱管理员（如 postmaster）的密码。同步。
	ResetAdminPassword(ctx context.Context, req MailPasswordRequest) error

	// DNSRecords 这个邮箱需要的解析记录（MX、SPF、CNAME…）。同步，可以是静态的。
	DNSRecords(ctx context.Context, ref MailRef) ([]MailDNSRecord, error)
}

// MailEditionUpgrader 可选：升级版本（Features.UpgradeEdition）。只升不降，平台已按剩余时间收了差价。
type MailEditionUpgrader interface {
	UpgradeEdition(ctx context.Context, req MailUpgradeRequest) (*MailOpHandle, error)
}

// MailDomainChanger 可选：已开通的邮箱换绑域名（Features.ChangeDomain）。
type MailDomainChanger interface {
	ChangeDomain(ctx context.Context, req MailChangeDomainRequest) (*MailOpHandle, error)
}

// MailFeatures 可选能力开关。
type MailFeatures struct {
	UpgradeEdition bool `json:"upgrade_edition"` // 升级版本
	ChangeDomain   bool `json:"change_domain"`   // 换绑域名
}

// MailSpec 版本的一条规格说明（前端照原样展示，如「每用户容量」「5G」）。
type MailSpec struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// MailEdition 一个版本。
type MailEdition struct {
	// Code 版本标识，小写字母数字下划线：standard / pro / foreign_trade …
	Code        string `json:"code"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// MinUsers / MaxUsers 该版本的用户数范围；0 = 用插件级的范围。
	MinUsers int `json:"min_users,omitempty"`
	MaxUsers int `json:"max_users,omitempty"`
	// UpgradeTo 可以升级到哪些版本（Code）。空 = 不能升级。
	UpgradeTo []string   `json:"upgrade_to,omitempty"`
	Specs     []MailSpec `json:"specs,omitempty"`
}

// MailProviderInfo 服务商能力声明。
type MailProviderInfo struct {
	Features MailFeatures  `json:"features"`
	Editions []MailEdition `json:"editions"`
	// MinUsers / MaxUsers 用户数范围；0 表示 1 / 不限。平台另有后台设置的最少用户数（默认 5），取两者较大的。
	MinUsers int `json:"min_users,omitempty"`
	MaxUsers int `json:"max_users,omitempty"`
	// MinYears / MaxYears 购买 / 续费年限；0 表示 1 / 10。
	MinYears int `json:"min_years,omitempty"`
	MaxYears int `json:"max_years,omitempty"`
	// PasswordRule 管理员密码规则的说明（展示用，如「8–32 位，含大小写字母和数字」）。
	PasswordRule string `json:"password_rule,omitempty"`
	// TestOnly 整个插件只用于开发测试（如 mail_mock）。生产环境不计入「企业邮箱产品线可用」。
	TestOnly bool `json:"test_only,omitempty"`
}

// Years 年限范围（带默认值）。
func (i MailProviderInfo) Years() (min, max int) {
	min, max = i.MinYears, i.MaxYears
	if min <= 0 {
		min = 1
	}
	if max <= 0 || max > 10 {
		max = 10
	}
	if min > max {
		min = max
	}
	return min, max
}

// Edition 按 Code 取一个版本。
func (i MailProviderInfo) Edition(code string) (MailEdition, bool) {
	for _, e := range i.Editions {
		if e.Code == code {
			return e, true
		}
	}
	return MailEdition{}, false
}

// MailEditionPrice 一个版本的上游成本价：金额是字符串（两位小数），按**每用户每年**，币种默认 CNY。
type MailEditionPrice struct {
	Edition   string `json:"edition"`
	Currency  string `json:"currency,omitempty"`
	FirstYear string `json:"first_year"`         // 新购第一年
	Renew     string `json:"renew"`              // 第二年起与续费
	PerUser   string `json:"per_user,omitempty"` // 加用户、升级版本按剩余时间折算用的单价；空 = 同 Renew
}

// MailDomainCheck 域名能否开通企业邮箱。
type MailDomainCheck struct {
	Domain    string `json:"domain"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// MailRef 一个邮箱在上游的标识。
type MailRef struct {
	UpstreamID string `json:"upstream_id,omitempty"`
	Domain     string `json:"domain"`
}

// MailCreateRequest 开通入参。
type MailCreateRequest struct {
	Domain  string
	Edition string // 版本 Code
	Users   int
	Years   int
	// AdminPassword 管理员初始密码（平台随机生成、不落库；客户之后用「重置管理员密码」改成自己的）。
	AdminPassword  string
	IdempotencyKey string
}

// MailRenewRequest 续费入参。
type MailRenewRequest struct {
	MailRef
	Edition        string
	Users          int
	Years          int
	CurrentExpiry  time.Time // 平台记录的当前到期时间（部分上游续费要求带上，防重复续费）
	IdempotencyKey string
}

// MailUsersRequest 改用户数入参。Users 是**改完后的总数**。
type MailUsersRequest struct {
	MailRef
	Edition        string
	Users          int
	IdempotencyKey string
}

// MailUpgradeRequest 升级版本入参。
type MailUpgradeRequest struct {
	MailRef
	FromEdition    string
	ToEdition      string
	Users          int
	IdempotencyKey string
}

// MailChangeDomainRequest 换绑域名入参。
type MailChangeDomainRequest struct {
	MailRef
	NewDomain      string
	IdempotencyKey string
}

// MailPasswordRequest 重置管理员密码入参。
type MailPasswordRequest struct {
	MailRef
	Password string
}

// MailTaskQuery 轮询入参：上游任务号 + 提交时的动作与邮箱。
type MailTaskQuery struct {
	TaskID string
	Op     string // create / renew / add_users / upgrade / change_domain
	MailRef
}

// MailOpHandle 一次异步提交 / 轮询的结果。Status 取 OpPending / OpSuccess / OpFailed。
type MailOpHandle struct {
	TaskID  string `json:"task_id"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// FailCode 失败时的分类（MailErr* 常量）；空按 upstream_error。
	FailCode string `json:"fail_code,omitempty"`
	// Mailbox 成功时可选回填邮箱信息（上游编号、到期时间、webmail 地址…），平台据此更新本地。
	Mailbox *MailboxInfo `json:"mailbox,omitempty"`
}

// MailboxInfo 上游的邮箱信息。
type MailboxInfo struct {
	UpstreamID string    `json:"upstream_id,omitempty"`
	Domain     string    `json:"domain"`
	Edition    string    `json:"edition,omitempty"`
	Users      int       `json:"users,omitempty"`
	Status     string    `json:"status,omitempty"` // 上游原始状态（展示用）
	CreatedAt  time.Time `json:"created_at,omitempty"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
	// WebmailURL 客户登录邮箱的网址（服务商给的）。
	WebmailURL string `json:"webmail_url,omitempty"`
	// AdminAccount 管理员账号（如 postmaster@example.com）。
	AdminAccount string `json:"admin_account,omitempty"`
}

// MailDNSRecord 邮箱需要的一条解析记录。
type MailDNSRecord struct {
	DNSRecord
	// Purpose 用途：mx / spf / dkim / webmail / smtp / pop3 / imap / verify / other（前端显示中文说明）。
	Purpose string `json:"purpose,omitempty"`
	// Optional 可选记录（不加也能收发信，如 pop3 / imap 的别名）。
	Optional bool `json:"optional,omitempty"`
}

// 失败分类（MailError.Code / MailOpHandle.FailCode）。
const (
	// MailErrInsufficientFunds 上游账户余额不足。平台**不退款**：任务挂起、通知管理员，充值后一键重试。
	MailErrInsufficientFunds = "insufficient_funds"
	// MailErrDomainUnavailable 这个域名开不了邮箱（已在别处开过、被上游禁用…）。
	// 开通时遇到：平台**不退款**，把邮箱退回「待绑定域名」让客户换一个域名；换绑时遇到：只判这次换绑失败。
	MailErrDomainUnavailable = "domain_unavailable"
	MailErrInvalidRequest    = "invalid_request" // 用户数 / 年限 / 版本不被上游接受
	MailErrNotRenewable      = "not_renewable"   // 当前状态不能续费 / 改配置
	MailErrUnsupported       = "unsupported"     // 插件不支持该操作
	MailErrUpstream          = "upstream_error"  // 其它上游业务错误
)

// MailError 邮箱服务商业务错误。
type MailError struct {
	Code    string
	Message string
	// Temporary 临时性错误（网络、上游限流、凭据暂时不可用）：平台退避重试，不判失败。
	Temporary bool
}

func (e *MailError) Error() string {
	if e.Message == "" {
		return "mail provider: " + e.Code
	}
	return e.Message
}

// NewMailError 构造一个业务错误。
func NewMailError(code, format string, args ...any) *MailError {
	return &MailError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrMailUnsupported 插件不支持该操作。
var ErrMailUnsupported = &MailError{Code: MailErrUnsupported, Message: "该邮箱服务商不支持此操作"}

// MailErrorCode 取错误分类；不是 *MailError 的视为临时错误（网络等），返回 ("", true)。
func MailErrorCode(err error) (code string, temporary bool) {
	if err == nil {
		return "", false
	}
	var me *MailError
	if errors.As(err, &me) {
		if me.Code == "" {
			return MailErrUpstream, me.Temporary
		}
		return me.Code, me.Temporary
	}
	return "", true
}

// MailSupports 插件是否声明并实现了某个可选能力（"upgrade_edition" / "change_domain"）。
func MailSupports(ctx context.Context, p MailProviderPlugin, feature string) bool {
	if p == nil {
		return false
	}
	f := p.MailInfo(ctx).Features
	switch feature {
	case "upgrade_edition":
		_, ok := p.(MailEditionUpgrader)
		return f.UpgradeEdition && ok
	case "change_domain":
		_, ok := p.(MailDomainChanger)
		return f.ChangeDomain && ok
	}
	return false
}
