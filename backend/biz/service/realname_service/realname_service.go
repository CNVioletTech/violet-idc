// Package realname_service 租户实名认证：第三方渠道插件核验 + 管理端人工审批兜底。
//
// 2026-07 起这是平台**唯一**的实名体系：原先并存的用户级「个人实名」
// （real 表 / user_real_service）已摘掉全部界面入口，只留代码与数据供查历史，
// 详见 biz/service/user_real_service/init.go 的包注释。新需求一律加在本包。
//
// 两条路径共用 tenants.real_name_status 这一个对外状态，流水统一落
// real_name_verifications 表：
//
//	插件路径  Start → 渠道 H5 → 用户回跳 → Refresh（查渠道并回写）
//	人工路径  用户 POST /v1/tenant/real-name 提交资料 → 管理端 Approve / Reject
//
// 之所以必须保留人工路径：插件没配、渠道挂了、或者用户拿的是港澳台/护照证件时，
// 插件路径一步都走不了。这正是改造前那个「提交完永远卡在审核中」的病根——
// 当时压根没有任何一条能把状态推进到终态的路。
//
// ⚠️ real_name_status 的方向：**1=已实名，2=审核中**。
// 权威来源是 tenant_service/submit_real_name.go 的常量；
// idl/hertz/tenant/tenant.proto 及其生成物的注释把 1/2 写反了，不要照抄。
package realname_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5"
)

// 租户实名状态（与 tenant_service 的常量同源，见包注释的方向说明）。
const (
	TenantRealNameUnverified int16 = 0 // 未实名
	TenantRealNameVerified   int16 = 1 // 已实名
	TenantRealNameReview     int16 = 2 // 审核中
	TenantRealNameFailed     int16 = 3 // 认证失败
)

// manualProvider 人工审批流水的 provider 取值。
const manualProvider = "manual"

// pendingReuseWindow 进行中的核验单在这个时间窗内直接复用，不再调 initialize。
//
// 这不是优化，是**防重复扣费**：支付宝身份认证按 initialize 次数真实计费，
// 用户在认证页刷新一次就多花一次钱。窗口取 30 分钟——支付宝的 certify_id
// 有效期比这长，窗口内重新生成跳转链接完全够用（certify 那一步只是本地拼签名 URL，
// 不发请求、不花钱）。
const pendingReuseWindow = 30 * time.Minute

var (
	// ErrNoPlugin 没有启用任何实名认证渠道插件。调用方应引导用户走人工审批。
	ErrNoPlugin = errors.New("realname: 未启用任何实名认证渠道")
	// ErrInvalidCert 姓名/证件号格式不合法。
	ErrInvalidCert = errors.New("realname: 姓名或证件号格式不正确")
	// ErrNoPending 该租户没有进行中的渠道核验单。
	ErrNoPending = errors.New("realname: 没有进行中的实名核验")
	// ErrNotInReview 该租户不处于「审核中」，不能审批。
	ErrNotInReview = errors.New("realname: 该租户当前不处于审核中状态")
	// ErrUnknownProvider 请求指定的渠道不存在或未启用。
	// 与 ErrNoPlugin 分开：前者是"你点的这家不能用"，后者是"平台一家都没开"，
	// 前端要给的提示完全不同。
	ErrUnknownProvider = errors.New("realname: 指定的实名认证渠道不存在或未启用")
	// ErrCipherUnavailable 证件号加密器未初始化（APP_SECURITY_REAL_KYC_* 没配）。
	ErrCipherUnavailable = errors.New("realname: 证件号加密未配置，无法留存实名信息")
	// ErrAlreadyVerified 租户已经实名认证过了，不必也不该再发起（会白扣一次服务费）。
	ErrAlreadyVerified = errors.New("realname: 该租户已完成实名认证")
	errNoDB            = errors.New("realname: 数据库未初始化")
	// ErrCertifyInProgress 同一租户已有一个发起流程正在跑（拿不到串行锁）。
	// 用户连点两下就会撞上，提示"处理中"即可，不是错误。
	ErrCertifyInProgress = errors.New("realname: 该租户已有进行中的核验发起请求")
)

// querier 连接池或拿在手里的一条连接；扣费、退费要在它上面开事务。
type querier interface {
	postgres.Querier
	Begin(ctx context.Context) (pgx.Tx, error)
}

// certifyLockKey 把租户 id 映射成发起流程的 advisory-lock key。
// 加固定命名空间前缀，避免与 billing_engine 的任务锁等其它 advisory lock 撞键。
func certifyLockKey(tenantID int64) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("realname:certify:" + strconv.FormatInt(tenantID, 10)))
	return int64(h.Sum64())
}

// idCardRe 中国大陆居民身份证：18 位，末位可为 X。
// 只做格式挡，真伪由渠道判定；人工路径不受这个限制（可能是护照/港澳台证件）。
var idCardRe = regexp.MustCompile(`^[0-9]{17}[0-9Xx]$`)

// ProviderInfo 一个可用的实名认证渠道，供前端渲染选择列表。
type ProviderInfo struct {
	// Name 插件名（提交 certify 时原样回传给后端的 provider 字段）。
	Name string `json:"name"`
	// Title 显示名，如"支付宝实名认证"。
	Title string `json:"title"`
}

// EnabledProviders 当前启用的全部实名渠道（按 name 序，稳定）。
//
// 为什么要返回列表而不是只返回一个：合并两套实名之后，租户级是**唯一**的实名入口，
// 用户没有第二条路可走；渠道一旦只认死一家，那家挂了/停签就等于实名功能整体下线。
// 所以接口层按多家设计。当前实际只会有一家（微信插件按 docs/product-decisions.md §2
// 的决策不注册），前端据此**不展示选择界面**——只有一个选项的选择题是纯噪音。
func EnabledProviders() []ProviderInfo {
	if globals.PluginManager == nil {
		return nil
	}
	var out []ProviderInfo
	for _, p := range plugin.ByType(plugin.TypeRealName) {
		m := p.Manifest()
		if !globals.PluginManager.IsEnabled(m.Name) {
			continue
		}
		// 注册表里可能有只实现了 Plugin 没实现 RealNamePlugin 的东西，挡一道
		if _, ok := p.(plugin.RealNamePlugin); !ok {
			continue
		}
		out = append(out, ProviderInfo{Name: m.Name, Title: m.Title})
	}
	return out
}

// EnabledPlugin 返回当前启用的默认实名渠道插件（按 name 序取第一个）。
// 调用方不指定 provider 时用它。
func EnabledPlugin() (plugin.RealNamePlugin, string, bool) {
	return PluginFor("")
}

// PluginFor 按名精确取一个**已启用**的实名渠道；name 为空取默认（第一个）。
//
// 未启用的插件一律当作不存在：否则运营在后台把某家停用后，前端旧页面缓存里的
// provider 还能把请求打过去，绕过后台开关。
func PluginFor(name string) (plugin.RealNamePlugin, string, bool) {
	if globals.PluginManager == nil {
		return nil, "", false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		p := globals.PluginManager.FirstEnabled(plugin.TypeRealName)
		if p == nil {
			return nil, "", false
		}
		rp, ok := p.(plugin.RealNamePlugin)
		if !ok {
			return nil, "", false
		}
		return rp, p.Manifest().Name, true
	}
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeRealName {
		return nil, "", false
	}
	if !globals.PluginManager.IsEnabled(name) {
		return nil, "", false
	}
	rp, ok := p.(plugin.RealNamePlugin)
	if !ok {
		return nil, "", false
	}
	return rp, name, true
}

// PluginAvailable 供前端判断是否展示"在线认证"入口。
func PluginAvailable() bool {
	_, _, ok := EnabledPlugin()
	return ok
}

// newOuterOrderNo 生成商户侧唯一标识。
// 支付宝要求：32 位长度的字母数字组合。这里用 8 位前缀 + 24 位十六进制随机，
// 正好 32 位且只含 [0-9a-z]。
func newOuterOrderNo() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "rn" + time.Now().Format("060102") + hex.EncodeToString(b)
}

// maskCertNo 证件号掩码：保留前 3 位与后 4 位，中间打星。
//
// 掩码是**用户侧唯一可见的形态**：Status / Refresh / 待审列表等一切会流到浏览器的
// 结构体里只放它。全量号另存 cert_no_enc 密文（见 encryptCertNo），
// 仅管理端持 realname:view_full 权限时解密，且每次解密写审计日志。
func maskCertNo(no string) string {
	s := strings.TrimSpace(no)
	if len(s) <= 7 {
		if s == "" {
			return ""
		}
		return strings.Repeat("*", len(s))
	}
	return s[:3] + strings.Repeat("*", len(s)-7) + s[len(s)-4:]
}

// validateCert 校验姓名与身份证格式。
func validateCert(name, no string) error {
	name = strings.TrimSpace(name)
	no = strings.TrimSpace(no)
	if len([]rune(name)) < 2 || len([]rune(name)) > 32 {
		return ErrInvalidCert
	}
	if !idCardRe.MatchString(no) {
		return ErrInvalidCert
	}
	return nil
}

// encryptCertNo 用 real.r_kyc 那一套 cipher（globals.RealKycCipher，
// 算法/密钥来自 APP_SECURITY_REAL_KYC_*）加密全量证件号。
//
// 沿用而不是另造一套：多一套密钥体系就多一份轮换/备份/泄露面，
// 而两处存的是同一类数据（居民身份证号），合规上也该同级别保护。
//
// 加密器没配时返回 ErrCipherUnavailable，调用方必须**拒绝发起核验**——
// 明文落盘和"不留存"都不可接受，宁可让运营先去把密钥配上。
func encryptCertNo(no string) ([]byte, error) {
	if globals.RealKycCipher == nil {
		return nil, ErrCipherUnavailable
	}
	enc, err := globals.RealKycCipher.Encrypt([]byte(strings.TrimSpace(no)))
	if err != nil {
		return nil, ErrCipherUnavailable
	}
	return enc, nil
}

// Verification 一条核验流水（对外投影，不直接暴露 entity）。
//
// ⚠️ 这个结构体会流到**用户端**（Status.Latest / Refresh 的返回体）。
// 只放掩码 CertNoMask，绝不要往里加全量证件号字段——真要加，
// go run ./tools/listfiltercheck -only resp 也拦不住（它查的是"字段恒零值"，
// 不是"字段该不该出现"）。全量号走 full_cert.go 那条独立的管理端通道。
type Verification struct {
	Id         int64  `json:"id"`
	TenantId   int64  `json:"tenant_id"`
	Source     int16  `json:"source"`
	Provider   string `json:"provider"`
	CertifyId  string `json:"certify_id,omitempty"`
	CertName   string `json:"cert_name,omitempty"`
	CertNoMask string `json:"cert_no_mask,omitempty"`
	Status     int16  `json:"status"`
	Reason     string `json:"reason,omitempty"`
	ReviewedBy int64  `json:"reviewed_by,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	// HasFullCert 该条流水是否留存了全量证件号密文。
	// 只是个布尔"有没有"，不是号本身——管理端据此决定要不要给「查看完整证件信息」
	// 的按钮；本列上线前的历史记录和人工审批流水都是 false。
	// 只由 AdminListVerifications 填，用户端路径不查这一列，恒为 false。
	HasFullCert bool `json:"has_full_cert"`
}

// latestVerification 取租户最近一条核验流水；没有返回 nil。
func latestVerification(ctx context.Context, tenantID int64) (*Verification, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errNoDB
	}
	return scanOne(ctx, globals.DB.Pool, `
		SELECT id, tenant_id, source, provider,
		       COALESCE(certify_id,''), COALESCE(cert_name,''), COALESCE(cert_no_mask,''),
		       status, COALESCE(reason,''), reviewed_by, finished_at, created_at
		  FROM real_name_verifications
		 WHERE tenant_id = $1
		 ORDER BY id DESC LIMIT 1`, tenantID)
}

// reusablePending 取窗口内可复用的进行中核验单；没有返回 nil。
func reusablePending(ctx context.Context, q querier, tenantID int64, provider string) (*Verification, error) {
	return scanOne(ctx, q, `
		SELECT id, tenant_id, source, provider,
		       COALESCE(certify_id,''), COALESCE(cert_name,''), COALESCE(cert_no_mask,''),
		       status, COALESCE(reason,''), reviewed_by, finished_at, created_at
		  FROM real_name_verifications
		 WHERE tenant_id = $1 AND provider = $2 AND source = $3 AND status = $4
		   AND certify_id IS NOT NULL AND certify_id <> ''
		   AND created_at > NOW() - make_interval(secs => $5)
		 ORDER BY id DESC LIMIT 1`,
		tenantID, provider, entity.RealNameVerifySourcePlugin, entity.RealNameVerifyStatusPending,
		pendingReuseWindow.Seconds())
}

func scanOne(ctx context.Context, q querier, sql string, args ...any) (*Verification, error) {
	var v Verification
	var finishedAt, createdAt *time.Time
	err := q.QueryRow(ctx, sql, args...).Scan(
		&v.Id, &v.TenantId, &v.Source, &v.Provider,
		&v.CertifyId, &v.CertName, &v.CertNoMask,
		&v.Status, &v.Reason, &v.ReviewedBy, &finishedAt, &createdAt)
	if err != nil {
		// 无行不是错误，交由调用方按"没有记录"处理
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	v.FinishedAt = fmtTime(finishedAt)
	v.CreatedAt = fmtTime(createdAt)
	return &v, nil
}

func fmtTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(time.DateTime)
}

// setTenantRealNameStatus 只改 tenants.real_name_status，不碰其它任何字段。
// 显式 Set updated_at：APP_DATABASE_AUTO_MIGRATE=false 的环境没有触发器（见 CLAUDE.md）。
func setTenantRealNameStatus(ctx context.Context, q querier, tenantID int64, status int16) error {
	_, err := q.Exec(ctx,
		`UPDATE tenants SET real_name_status = $2, updated_at = NOW()
		  WHERE id = $1 AND deleted_at IS NULL`, tenantID, status)
	return err
}
