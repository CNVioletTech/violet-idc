package mail_service

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"golang.org/x/net/idna"
)

// 邮箱域名的规范化，以及与域名业务的桥（「一键加解析」要用：域名在本平台、注册商支持解析记录时
// 直接替客户把 MX / SPF / CNAME 加上）。
//
// 桥是接口而不是直接 import domain_service：邮箱和域名都是商业版功能，但两边要能分开剔除。
// 接线在 internal/app/mail_domain_bridge.go（两个模块都在时才编进去）。

var (
	errBadDomain = errors.New("域名格式不正确")
	labelRe      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	idnaProf     = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false))
	dotsFixer    = strings.NewReplacer("。", ".", "．", ".", "｡", ".")
)

// NormalizeDomain 规范化邮箱域名（去掉协议、路径、@ 前面的部分、www.），返回 ASCII 与 Unicode 两种写法。
func NormalizeDomain(raw string) (ascii, unicode string, err error) {
	s := strings.ToLower(strings.TrimSpace(dotsFixer.Replace(raw)))
	for _, p := range []string{"https://", "http://"} {
		s = strings.TrimPrefix(s, p)
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexAny(s, "/?#:"); i >= 0 {
		s = s[:i]
	}
	s = strings.Trim(s, ". ")
	if s == "" || !strings.Contains(s, ".") {
		return "", "", errBadDomain
	}
	a, err := idnaProf.ToASCII(s)
	if err != nil {
		return "", "", errBadDomain
	}
	a = strings.ToLower(a)
	if len(a) > 253 {
		return "", "", errBadDomain
	}
	labels := strings.Split(a, ".")
	for _, l := range labels {
		if !labelRe.MatchString(l) {
			return "", "", errBadDomain
		}
		if len(l) >= 4 && l[2:4] == "--" && !strings.HasPrefix(l, "xn--") {
			return "", "", errBadDomain
		}
	}
	if last := labels[len(labels)-1]; len(last) < 2 || strings.Trim(last, "0123456789") == "" {
		return "", "", errBadDomain
	}
	u, uerr := idnaProf.ToUnicode(a)
	if uerr != nil || u == "" {
		u = a
	}
	return a, u, nil
}

// DomainRef 本平台上的一个域名（桥返回的）。
type DomainRef struct {
	ID        int64
	Name      string
	Status    string // 域名业务的状态（active / pending / expired …）
	Registrar string
	// Active 域名正常（active / expired 宽限期内）
	Active bool
	// Pending 注册 / 转入中（还没生效）
	Pending bool
	// DNS 注册商支持解析记录接口
	DNS bool
	// DefaultDNS 域名用的是注册商默认 DNS（解析记录在注册商那边才生效）
	DefaultDNS bool
}

// DomainBridge 与域名业务的桥。
type DomainBridge interface {
	// Lookup 这个租户在本平台上的这个域名（找不到回 false）。
	Lookup(ctx context.Context, tenantID int64, name string) (*DomainRef, bool)
	ListRecords(ctx context.Context, tenantID, domainID int64) ([]plugin.DNSRecord, error)
	AddRecord(ctx context.Context, tenantID, domainID int64, rec plugin.DNSRecord) error
}

var domainBridge DomainBridge

// SetDomainBridge 接上域名业务（internal/app/mail_domain_bridge.go 在 init 里调）。
func SetDomainBridge(b DomainBridge) { domainBridge = b }

func lookupDomain(ctx context.Context, tenantID int64, name string) (*DomainRef, bool) {
	if domainBridge == nil || tenantID <= 0 || name == "" {
		return nil, false
	}
	return domainBridge.Lookup(ctx, tenantID, name)
}

// domainUsed 域名是否已被一个有效邮箱占用，或是别的邮箱正在换绑过去的目标（exceptID 排除自己）。
func domainUsed(ctx context.Context, name string, exceptID int64) bool {
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM mail_mailboxes WHERE live AND domain = $1 AND id <> $2)
		+ (SELECT COUNT(*) FROM mail_tasks WHERE action = 'change_domain' AND domain = $1 AND mailbox_id <> $2
		   AND status IN ('queued','running','polling','suspended'))`, name, exceptID).Scan(&n)
	return n > 0
}

// domainInPendingOrder 该租户有没有一张待支付 / 处理中的开通单用着这个域名。
func domainInPendingOrder(ctx context.Context, tenantID int64, name string) bool {
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.tenant_id = $1 AND i.domain = $2 AND i.action = 'create'
		  AND ((i.status = 'unpaid' AND o.status = 0 AND (o.expires_at IS NULL OR o.expires_at > NOW()))
		       OR i.status IN ('queued','processing','suspended'))`, tenantID, name).Scan(&n)
	return n > 0
}
