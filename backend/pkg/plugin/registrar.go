package plugin

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// 本文件是域名「注册商」插件类型的驱动接口（契约 v1，文档 docs/registrar-plugin.md）。
//
// 设计要点：
//   - **异步**：注册、续费、转入、赎回、改 DNS、过户都是「提交 → 拿上游任务号 → 轮询结果」。
//     阿里云（SaveSingleTaskForCreatingOrderActivate + QueryTaskDetailList）、
//     腾讯云（CreateDomainBatch 返回 LogId）、西部数码都是这个形态。上游当场就有结果的，
//     提交时直接回 Status=success/failed 即可，平台不会再轮询。
//   - 查询可注册性、查价格、查域名信息、解析记录是**同步**的。
//   - 可选能力（转入、赎回、过户、转移码/锁定、解析记录）由 RegistrarInfo.Features 声明，
//     没声明的平台不调、前端不显示。方法签名仍在接口里：外部 HTTP 插件的适配器只能
//     按能力声明决定调不调，没法在编译期少实现几个方法。
//   - 编码、签名、时间戳这些传输细节全在插件里：西部数码要 GBK 编解码、
//     token = md5(username + API 密码 + 毫秒时间)，都是插件自己的事，接口不感知。
//
// 版本：本接口与外部 HTTP 协议同为 v1。不兼容的改动出 v2，v1 至少再保留两个功能版。

// TypeRegistrar 域名注册商插件类型。
const TypeRegistrar Type = "registrar"

// RegistrarContractVersion 注册商驱动契约版本（进程内接口与外部 HTTP 协议同号）。
const RegistrarContractVersion = 1

// RegistrarPlugin 域名注册商插件。
//
// 约定：
//   - 所有域名一律是**小写 ASCII**（IDN 已转 punycode），不带结尾的点；需要中文原文的插件
//     （如西部数码 GBK 接口）自己用 idna 转回去，或读请求里的 Unicode 字段。
//   - 提交类方法带 IdempotencyKey，同一个 key 重复提交必须返回同一个上游任务，不能重复扣上游的钱。
//     平台在「上游余额不足 → 管理员重试」时会换一个新 key（见 docs/registrar-plugin.md §4）。
//   - 失败用 *RegistrarError 返回，Code 取下面的 RegErr* 常量；平台据此决定退款、挂起还是重试。
type RegistrarPlugin interface {
	Plugin

	// RegistrarInfo 能力声明。会被频繁调用，实现里不要发网络请求。
	RegistrarInfo(ctx context.Context) RegistrarInfo

	// Check 批量查询可注册性，一次最多 50 个；结果顺序可以和入参不同，按 Name 对应。
	Check(ctx context.Context, names []string) ([]DomainCheckResult, error)

	// Prices 上游成本价（每个后缀一行）。后台「同步价格」调它。
	Prices(ctx context.Context) ([]SuffixPrice, error)

	// SubmitContact 提交（或重新提交）一份持有人模板，连同实名资料。
	// 上游「建模板 → 交实名资料」是两步的（西部数码、阿里云），插件内部串起来，对平台是一步。
	// 返回上游模板编号与当前审核状态；审核要等的回 pending，平台之后用 QueryContact 轮询。
	SubmitContact(ctx context.Context, req ContactSubmission) (*ContactResult, error)

	// QueryContact 查询模板审核状态。
	QueryContact(ctx context.Context, upstreamID string) (*ContactResult, error)

	// Register 注册（异步）。
	Register(ctx context.Context, req RegisterRequest) (*OpHandle, error)

	// Renew 续费（异步）。
	Renew(ctx context.Context, req RenewRequest) (*OpHandle, error)

	// SetNameServers 修改 DNS 服务器（异步）。NameServers 为空表示改回注册商默认 DNS。
	SetNameServers(ctx context.Context, req NameServerRequest) (*OpHandle, error)

	// QueryTask 轮询一个提交过的任务。
	QueryTask(ctx context.Context, q TaskQuery) (*OpHandle, error)

	// Describe 查域名在上游的当前状态（到期时间、DNS、锁定…）。后台「同步状态」调它。
	Describe(ctx context.Context, name string) (*DomainInfo, error)
}

// RegistrarTransfer 可选：转入（Features.Transfer）。转入附带续费 1 年。
type RegistrarTransfer interface {
	TransferIn(ctx context.Context, req TransferRequest) (*OpHandle, error)
}

// RegistrarRedeem 可选：赎回期内赎回（Features.Redeem）。
type RegistrarRedeem interface {
	Redeem(ctx context.Context, req RedeemRequest) (*OpHandle, error)
}

// RegistrarOwnerChange 可选：过户，即换持有人模板（Features.ChangeContact）。
type RegistrarOwnerChange interface {
	ChangeContact(ctx context.Context, req ChangeContactRequest) (*OpHandle, error)
}

// RegistrarTransferOut 可选：转移码与注册商锁（Features.TransferOut）。同步。
type RegistrarTransferOut interface {
	AuthCode(ctx context.Context, name string) (string, error)
	SetTransferLock(ctx context.Context, name string, locked bool) error
}

// RegistrarDNS 可选：注册商自带的免费解析（Features.DNS）。同步。
// 平台不自建 DNS 服务器，「平台自带解析」就是经由这组方法管理注册商的解析记录。
type RegistrarDNS interface {
	ListRecords(ctx context.Context, name string) ([]DNSRecord, error)
	AddRecord(ctx context.Context, name string, rec DNSRecord) (*DNSRecord, error)
	UpdateRecord(ctx context.Context, name string, rec DNSRecord) error
	DeleteRecord(ctx context.Context, name, recordID string) error
}

// RegistrarFeatures 可选能力开关。
type RegistrarFeatures struct {
	Transfer      bool `json:"transfer"`       // 转入
	Redeem        bool `json:"redeem"`         // 赎回
	ChangeContact bool `json:"change_contact"` // 过户
	TransferOut   bool `json:"transfer_out"`   // 转移码 + 注册商锁
	DNS           bool `json:"dns"`            // 解析记录
	// ContactVerification 持有人模板要交实名资料（证件照）。国内注册商都是 true。
	ContactVerification bool `json:"contact_verification"`
}

// RegistrarInfo 注册商能力声明。
type RegistrarInfo struct {
	Features RegistrarFeatures `json:"features"`
	// MinYears / MaxYears 注册/续费年限范围；0 表示 1 / 10。
	MinYears int `json:"min_years"`
	MaxYears int `json:"max_years"`
	// DefaultNameServers 注册商默认 DNS（展示用，可为空）。
	DefaultNameServers []string `json:"default_name_servers,omitempty"`
	// DocumentKinds 实名资料需要哪几种证件照，按持有人类型分（personal / enterprise）。
	// 例：{"personal": ["id_front","id_back"], "enterprise": ["license"]}。空 = 不限。
	DocumentKinds map[string][]string `json:"document_kinds,omitempty"`
	// TestSuffixes 上游的测试后缀（如西部数码的 .test）：可以下单走通流程、不产生真实域名。
	// 平台把这些后缀标成「测试」，后台能看到、客户端默认不展示。
	TestSuffixes []string `json:"test_suffixes,omitempty"`
	// TestOnly 整个插件只用于开发测试（如 registrar_mock）。生产环境不计入「域名产品线可用」。
	TestOnly bool `json:"test_only,omitempty"`
	// SendsDocumentsOffsite 实名证件会发到平台以外的服务器（外部 HTTP 插件恒为 true）。
	// 为 true 的插件，管理员启用前必须先确认（见 domain_service 的 consent）。
	SendsDocumentsOffsite bool `json:"sends_documents_offsite,omitempty"`
}

// Years 年限范围（带默认值）。
func (i RegistrarInfo) Years() (min, max int) {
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

// DomainCheckResult 一个域名的查询结果。
type DomainCheckResult struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	// Premium 溢价域名。平台 v1 不卖溢价域名，只展示。
	Premium      bool   `json:"premium,omitempty"`
	PremiumPrice string `json:"premium_price,omitempty"`
	// Reason 不可注册的原因：registered / reserved / invalid / unsupported / 上游原话。
	Reason string `json:"reason,omitempty"`
}

// SuffixPrice 一个后缀的上游成本价。金额是字符串（两位小数），币种默认 CNY。
type SuffixPrice struct {
	Suffix   string `json:"suffix"` // 带点，小写，如 ".com"、".com.cn"
	Currency string `json:"currency,omitempty"`
	Register string `json:"register"` // 首年注册
	Renew    string `json:"renew"`    // 每年续费
	Transfer string `json:"transfer"` // 转入（含 1 年续费）
	Redeem   string `json:"redeem"`   // 赎回（一次）
	MinYears int    `json:"min_years,omitempty"`
	MaxYears int    `json:"max_years,omitempty"`
}

// 持有人类型。
const (
	ContactPersonal   = "personal"
	ContactEnterprise = "enterprise"
)

// ContactProfile 持有人资料（平台存的那一份）。
type ContactProfile struct {
	Type      string `json:"type"`       // personal / enterprise
	Owner     string `json:"owner"`      // 个人姓名或企业名称（中文）
	OwnerEn   string `json:"owner_en"`   // 英文/拼音
	Contact   string `json:"contact"`    // 联系人（企业必填，个人同 owner）
	ContactEn string `json:"contact_en"` // 联系人英文
	Country   string `json:"country"`    // ISO 两位，如 CN
	Province  string `json:"province"`
	City      string `json:"city"`
	Address   string `json:"address"`
	AddressEn string `json:"address_en"`
	Zip       string `json:"zip"`
	Phone     string `json:"phone"` // +86.13800000000 或 13800000000
	Email     string `json:"email"`
	IDType    string `json:"id_type"`   // 证件类型：id_card / passport / business_license / org_code …
	IDNumber  string `json:"id_number"` // 证件号码（只在提交时传，平台本地只存掩码）
}

// ContactDocument 一张证件照。只在提交时经过平台内存，**不落盘**。
type ContactDocument struct {
	Kind     string `json:"kind"` // id_front / id_back / license / other
	Filename string `json:"filename,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Data     []byte `json:"-"`
}

// ContactSubmission 提交一份模板。
type ContactSubmission struct {
	// Ref 平台侧模板标识（幂等用）：同一个 Ref 第一次提交建模板，之后带 UpstreamID 是重新提交。
	Ref string
	// UpstreamID 上游已有的模板编号；空 = 新建。
	UpstreamID string
	Profile    ContactProfile
	Documents  []ContactDocument
}

// 模板审核状态。
const (
	ContactStatusPending  = "pending"
	ContactStatusApproved = "approved"
	ContactStatusRejected = "rejected"
)

// ContactResult 模板提交/查询结果。
type ContactResult struct {
	UpstreamID string `json:"upstream_id"`
	Status     string `json:"status"` // pending / approved / rejected
	Reason     string `json:"reason,omitempty"`
}

// RegisterRequest 注册入参。
type RegisterRequest struct {
	Name           string
	Unicode        string // 中文域名原文（非 IDN 时同 Name）
	Years          int
	ContactID      string   // 本注册商的上游模板编号（必须已审核通过）
	NameServers    []string // 空 = 注册商默认 DNS
	IdempotencyKey string
}

// RenewRequest 续费入参。
type RenewRequest struct {
	Name           string
	Years          int
	CurrentExpiry  time.Time // 平台记录的当前到期时间（部分上游续费要求带上，防重复续费）
	IdempotencyKey string
}

// TransferRequest 转入入参。转入附带续费 1 年（Years 恒为 1）。
type TransferRequest struct {
	Name           string
	Unicode        string
	AuthCode       string
	ContactID      string
	Years          int
	IdempotencyKey string
}

// RedeemRequest 赎回入参。
type RedeemRequest struct {
	Name           string
	IdempotencyKey string
}

// NameServerRequest 改 DNS 入参。
type NameServerRequest struct {
	Name           string
	NameServers    []string
	IdempotencyKey string
}

// ChangeContactRequest 过户入参。
type ChangeContactRequest struct {
	Name           string
	ContactID      string // 新模板的上游编号（必须已审核通过）
	IdempotencyKey string
}

// TaskQuery 轮询入参：上游任务号 + 提交时的动作与域名（有的上游按域名查）。
type TaskQuery struct {
	TaskID string
	Op     string // register / renew / transfer / redeem / nameservers / change_contact
	Name   string
}

// 任务状态（OpHandle.Status）。
const (
	OpPending = "pending"
	OpSuccess = "success"
	OpFailed  = "failed"
)

// OpHandle 一次异步提交 / 轮询的结果。
type OpHandle struct {
	TaskID  string `json:"task_id"`
	Status  string `json:"status"` // pending / success / failed
	Message string `json:"message,omitempty"`
	// FailCode 失败时的分类（RegErr* 常量）；空按 upstream_error。
	FailCode string `json:"fail_code,omitempty"`
	// Domain 成功时可选回填域名信息（到期时间等），平台据此更新本地记录。
	Domain *DomainInfo `json:"domain,omitempty"`
}

// DomainInfo 上游的域名信息。
type DomainInfo struct {
	Name         string    `json:"name"`
	Status       string    `json:"status,omitempty"` // 上游原始状态（ok / clientHold / redemptionPeriod …）
	RegisteredAt time.Time `json:"registered_at,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	NameServers  []string  `json:"name_servers,omitempty"`
	Locked       *bool     `json:"locked,omitempty"`
	// Redemption 是否处于赎回期。
	Redemption bool `json:"redemption,omitempty"`
}

// DNSRecord 一条解析记录。
type DNSRecord struct {
	ID       string `json:"id,omitempty"`
	Host     string `json:"host"`  // 主机记录（@ / www / mail）
	Type     string `json:"type"`  // A / AAAA / CNAME / MX / TXT / NS / CAA / SRV
	Value    string `json:"value"` // 记录值
	TTL      int    `json:"ttl,omitempty"`
	Priority int    `json:"priority,omitempty"` // MX / SRV
	Line     string `json:"line,omitempty"`     // 线路（默认 / 电信 / 联通…），不支持的上游忽略
}

// 失败分类（RegistrarError.Code / OpHandle.FailCode）。
const (
	// RegErrInsufficientFunds 上游账户余额不足。平台**不退款**：任务挂起、通知管理员，
	// 管理员给上游充值后一键重试。
	RegErrInsufficientFunds = "insufficient_funds"
	RegErrDomainTaken       = "domain_taken"      // 已被注册 / 不可注册
	RegErrInvalidContact    = "invalid_contact"   // 模板不可用（未审核、已失效）
	RegErrInvalidAuthCode   = "invalid_auth_code" // 转移码错误
	RegErrNotRenewable      = "not_renewable"     // 当前状态不能续费 / 赎回
	RegErrUnsupported       = "unsupported"       // 插件不支持该操作
	RegErrUpstream          = "upstream_error"    // 其它上游业务错误
)

// RegistrarError 注册商业务错误。
type RegistrarError struct {
	Code    string
	Message string
	// Temporary 临时性错误（网络、上游限流）：平台退避重试，不判失败。
	Temporary bool
}

func (e *RegistrarError) Error() string {
	if e.Message == "" {
		return "registrar: " + e.Code
	}
	return e.Message
}

// NewRegistrarError 构造一个业务错误。
func NewRegistrarError(code, format string, args ...any) *RegistrarError {
	return &RegistrarError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrRegistrarUnsupported 插件不支持该操作。
var ErrRegistrarUnsupported = &RegistrarError{Code: RegErrUnsupported, Message: "该注册商不支持此操作"}

// RegistrarErrorCode 取错误分类；不是 *RegistrarError 的视为临时错误（网络等），返回 ("", true)。
func RegistrarErrorCode(err error) (code string, temporary bool) {
	if err == nil {
		return "", false
	}
	var re *RegistrarError
	if errors.As(err, &re) {
		if re.Code == "" {
			return RegErrUpstream, re.Temporary
		}
		return re.Code, re.Temporary
	}
	return "", true
}

// RegistrarSupports 插件是否声明并实现了某个可选能力。
func RegistrarSupports(ctx context.Context, p RegistrarPlugin, feature string) bool {
	if p == nil {
		return false
	}
	f := p.RegistrarInfo(ctx).Features
	switch feature {
	case "transfer":
		_, ok := p.(RegistrarTransfer)
		return f.Transfer && ok
	case "redeem":
		_, ok := p.(RegistrarRedeem)
		return f.Redeem && ok
	case "change_contact":
		_, ok := p.(RegistrarOwnerChange)
		return f.ChangeContact && ok
	case "transfer_out":
		_, ok := p.(RegistrarTransferOut)
		return f.TransferOut && ok
	case "dns":
		_, ok := p.(RegistrarDNS)
		return f.DNS && ok
	}
	return false
}
