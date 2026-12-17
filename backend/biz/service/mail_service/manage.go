package mail_service

import (
	"context"
	"regexp"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 已开通邮箱的日常操作：重置管理员密码、解析记录（一键添加）、webmail 入口、与上游同步。

func openedMailbox(ctx context.Context, tenantID, id int64) (*entity.MailMailbox, *Provider, *Err) {
	mb, ok := loadMailbox(ctx, tenantID, id)
	if !ok {
		return nil, nil, fail(code.MailNotFound)
	}
	if mb.Status == entity.MailStatusPendingDomain {
		return mb, nil, fail(code.MailDomainRequired)
	}
	if !liveStatus(mb.Status) {
		return mb, nil, fail(code.MailStatusInvalid)
	}
	p, ok := providerForExisting(ctx, mb.Provider)
	if !ok {
		return mb, nil, fail(code.MailProviderNotFound)
	}
	return mb, p, nil
}

func upstreamErr(err error) *Err {
	if c, _ := plugin.MailErrorCode(err); c == plugin.MailErrUnsupported {
		return failf(code.MailFeatureUnsupported, "%v", err)
	}
	return failf(code.MailOperationFailed, "%v", err)
}

var (
	pwdLetter = regexp.MustCompile(`[A-Za-z]`)
	pwdDigit  = regexp.MustCompile(`[0-9]`)
)

// validPassword 平台侧的基本规则：8–32 位、可见 ASCII、同时有字母和数字（服务商还会再按自己的规则校验）。
func validPassword(p string) bool {
	if len(p) < 8 || len(p) > 32 {
		return false
	}
	for _, r := range p {
		if r < 33 || r > 126 {
			return false
		}
	}
	return pwdLetter.MatchString(p) && pwdDigit.MatchString(p)
}

// PasswordResult 重置结果。Password 只在平台代为生成时返回（只回这一次，平台不保存）。
type PasswordResult struct {
	AdminAccount string `json:"admin_account"`
	Password     string `json:"password,omitempty"`
	Generated    bool   `json:"generated"`
}

// ResetAdminPassword 重置管理员密码。password 为空时平台生成一个随机密码返回。
func ResetAdminPassword(ctx context.Context, tenantID, id int64, password string) (*PasswordResult, *Err) {
	mb, p, e := openedMailbox(ctx, tenantID, id)
	if e != nil {
		return nil, e
	}
	password = strings.TrimSpace(password)
	generated := password == ""
	if generated {
		password = randomPassword()
	}
	if !validPassword(password) {
		rule := "8–32 位，同时包含字母和数字，不能有空格和中文"
		if p.Info.PasswordRule != "" {
			rule = p.Info.PasswordRule
		}
		return nil, failf(code.MailPasswordInvalid, "%s", rule)
	}
	if err := p.P.ResetAdminPassword(ctx, plugin.MailPasswordRequest{MailRef: refOf(mb, mb.Domain), Password: password}); err != nil {
		if c, _ := plugin.MailErrorCode(err); c == plugin.MailErrInvalidRequest {
			return nil, failf(code.MailPasswordInvalid, "%v", err)
		}
		return nil, upstreamErr(err)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET password_set = true, updated_at = NOW() WHERE id = $1`, mb.Id)
	res := &PasswordResult{AdminAccount: mb.AdminAccount, Generated: generated}
	if generated {
		res.Password = password
	}
	return res, nil
}

// DNSRecordView 一条需要的解析记录与它在域名上的现状。
type DNSRecordView struct {
	plugin.MailDNSRecord
	PurposeLabel string `json:"purpose_label"`
	// Status：ok 已添加 / missing 没有 / conflict 主机记录被别的值占了 / unknown 查不了（域名不在本平台）
	Status string `json:"status"`
	// Current 冲突时现有的值
	Current string `json:"current,omitempty"`
}

// DNSView 邮箱的解析记录页。
type DNSView struct {
	Domain        string          `json:"domain"`
	UnicodeDomain string          `json:"unicode_domain"`
	Records       []DNSRecordView `json:"records"`
	// OnPlatform 域名在本平台（本账号）
	OnPlatform bool `json:"on_platform"`
	// OneClick 能一键添加（域名在本平台、注册商支持解析记录、用的是注册商默认 DNS）
	OneClick bool `json:"one_click"`
	// Reason 不能一键添加的原因（前端照原样提示，并展示记录让客户自己去加）
	Reason string `json:"reason,omitempty"`
	// DomainID 本平台的域名 id（可以跳到域名的解析记录页）
	DomainID int64 `json:"domain_id,omitempty"`
}

var purposeLabels = map[string]string{
	"mx": "收信（MX）", "spf": "发信验证（SPF）", "dkim": "发信签名（DKIM）", "dmarc": "发信策略（DMARC）",
	"webmail": "网页登录", "smtp": "发信服务器", "pop3": "收信服务器（POP3）", "imap": "收信服务器（IMAP）",
	"verify": "域名验证", "autodiscover": "客户端自动配置",
}

func normValue(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

func sameRecord(a plugin.DNSRecord, b plugin.DNSRecord) bool {
	return strings.EqualFold(a.Type, b.Type) && normHost(a.Host) == normHost(b.Host) && normValue(a.Value) == normValue(b.Value)
}

func normHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if h == "" {
		return "@"
	}
	return h
}

// GetDNS 需要的解析记录 + 现状 + 能不能一键添加。
func GetDNS(ctx context.Context, tenantID, id int64) (*DNSView, *Err) {
	mb, p, e := openedMailbox(ctx, tenantID, id)
	if e != nil {
		return nil, e
	}
	recs, err := p.P.DNSRecords(ctx, refOf(mb, mb.Domain))
	if err != nil {
		return nil, upstreamErr(err)
	}
	v := &DNSView{Domain: mb.Domain, UnicodeDomain: nonEmpty(mb.UnicodeDomain, mb.Domain), Records: []DNSRecordView{}}
	var existing []plugin.DNSRecord
	canRead := false
	ref, found := lookupDomain(ctx, mb.TenantId, mb.Domain)
	switch {
	case !found:
		v.Reason = "域名不在本平台，请到域名的 DNS 服务商那里按下表添加"
	case !ref.DNS:
		v.OnPlatform, v.DomainID = true, ref.ID
		v.Reason = "域名的注册商不支持在本平台管理解析，请到 DNS 服务商那里按下表添加"
	case !ref.DefaultDNS:
		v.OnPlatform, v.DomainID = true, ref.ID
		v.Reason = "域名用的是自定义 DNS 服务器，解析不在本平台，请到 DNS 服务商那里按下表添加"
	case !ref.Active:
		v.OnPlatform, v.DomainID = true, ref.ID
		v.Reason = "域名还没生效，生效后可以一键添加"
	default:
		v.OnPlatform, v.DomainID, v.OneClick = true, ref.ID, true
		if list, err := domainBridge.ListRecords(ctx, mb.TenantId, ref.ID); err == nil {
			existing, canRead = list, true
		} else {
			hlog.CtxWarnf(ctx, "mail dns: list %s: %v", mb.Domain, err)
		}
	}
	for _, r := range recs {
		r.Host = normHost(r.Host)
		r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
		dv := DNSRecordView{MailDNSRecord: r, PurposeLabel: nonEmpty(purposeLabels[r.Purpose], "其它"), Status: "unknown"}
		if canRead {
			dv.Status = "missing"
			for _, ex := range existing {
				if sameRecord(ex, r.DNSRecord) {
					dv.Status = "ok"
					break
				}
				// CNAME 与同主机的任何记录都冲突；同主机同类型（MX/TXT 可以多条，不算冲突）
				if normHost(ex.Host) == r.Host && (r.Type == "CNAME" || strings.EqualFold(ex.Type, "CNAME")) && dv.Status != "ok" {
					dv.Status, dv.Current = "conflict", ex.Type+" "+ex.Value
				}
			}
		}
		v.Records = append(v.Records, dv)
	}
	return v, nil
}

// DNSApplyResult 一键添加的结果（每条记录一个）。
type DNSApplyResult struct {
	Host    string `json:"host"`
	Type    string `json:"type"`
	Value   string `json:"value"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"` // 已经有了
	Message string `json:"message,omitempty"`
}

// ApplyDNS 一键添加缺的解析记录（已有的跳过；主机记录冲突的不动，报给客户）。
func ApplyDNS(ctx context.Context, tenantID, id int64) ([]DNSApplyResult, *Err) {
	v, e := GetDNS(ctx, tenantID, id)
	if e != nil {
		return nil, e
	}
	if !v.OneClick {
		return nil, failf(code.MailDNSUnavailable, "%s", v.Reason)
	}
	mb, _ := loadMailbox(ctx, tenantID, id)
	out := []DNSApplyResult{}
	for _, r := range v.Records {
		res := DNSApplyResult{Host: r.Host, Type: r.Type, Value: r.Value}
		switch r.Status {
		case "ok":
			res.OK, res.Skipped, res.Message = true, true, "已存在"
		case "conflict":
			res.Message = "主机记录 " + r.Host + " 已有 " + r.Current + "，请先删掉再添加"
		default:
			rec := r.DNSRecord
			rec.ID = ""
			if rec.TTL == 0 {
				rec.TTL = 600
			}
			if err := domainBridge.AddRecord(ctx, mb.TenantId, v.DomainID, rec); err != nil {
				res.Message = err.Error()
			} else {
				res.OK = true
			}
		}
		out = append(out, res)
	}
	return out, nil
}

// SyncMailbox 从上游拉一次邮箱状态（到期时间、用户数、版本、webmail 地址）。
func SyncMailbox(ctx context.Context, tenantID, id int64) (*MailboxView, *Err) {
	mb, p, e := openedMailbox(ctx, tenantID, id)
	if e != nil {
		return nil, e
	}
	info, err := p.P.Describe(ctx, refOf(mb, mb.Domain))
	if err != nil {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET last_synced_at = NOW() WHERE id = $1`, mb.Id)
		return nil, failf(code.MailSyncFailed, "%v", err)
	}
	applyInfo(ctx, mb, info)
	return GetMailbox(ctx, tenantID, id)
}

// applyInfo 用上游信息更新本地记录（上游没给的字段保持原样）。
func applyInfo(ctx context.Context, mb *entity.MailMailbox, info *plugin.MailboxInfo) {
	if info == nil {
		return
	}
	status := mb.Status
	if !info.ExpiresAt.IsZero() {
		if info.ExpiresAt.After(nowFn()) {
			status = entity.MailStatusActive
		} else if status == entity.MailStatusActive {
			status = entity.MailStatusExpired
		}
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET expires_at = COALESCE($2, expires_at),
		users = CASE WHEN $3 > 0 THEN $3 ELSE users END, upstream_status = COALESCE(NULLIF($4, ''), upstream_status),
		webmail_url = COALESCE(NULLIF($5, ''), webmail_url), admin_account = COALESCE(NULLIF($6, ''), admin_account),
		upstream_id = COALESCE(NULLIF($7, ''), upstream_id), status = $8,
		remind_stage = CASE WHEN $2::timestamptz IS NOT NULL AND $2::timestamptz > expires_at THEN 0 ELSE remind_stage END,
		last_synced_at = NOW(), updated_at = NOW() WHERE id = $1`,
		mb.Id, nullTime(info.ExpiresAt), info.Users, truncate(info.Status, 60), info.WebmailURL, info.AdminAccount,
		info.UpstreamID, status)
}

// RefreshExpiring 对 7 天内到期 / 已过期的邮箱问一次上游（每轮最多 100 个，最久没同步的先）。
func RefreshExpiring(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	list, _ := mailboxesWhere(ctx, `status IN ('active','expired') AND expires_at IS NOT NULL
		AND expires_at <= NOW() + INTERVAL '7 days' AND (last_synced_at IS NULL OR last_synced_at < NOW() - INTERVAL '20 hours')
		ORDER BY last_synced_at NULLS FIRST LIMIT 100`)
	n := 0
	for i := range list {
		mb := &list[i]
		p, ok := providerForExisting(ctx, mb.Provider)
		if !ok {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		info, err := p.P.Describe(cctx, refOf(mb, mb.Domain))
		cancel()
		if err != nil {
			hlog.CtxWarnf(ctx, "mail refresh %s: %v", mb.Domain, err)
			_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET last_synced_at = NOW() WHERE id = $1`, mb.Id)
			continue
		}
		applyInfo(ctx, mb, info)
		n++
	}
	return n
}
