// Package mailprovider 企业邮箱服务商插件：外部 HTTP 插件适配器（契约 v1）与测试用 mock 服务商。
//
// 驱动接口见 pkg/plugin/mailprovider.go，协议文档见 docs/mail-provider-plugin.md。
package mailprovider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"
)

// 外部邮箱服务商插件的动词前缀。不兼容的改动出 /mail/v2/，两套路径可以在一个插件服务里并存。
const pathPrefix = "/mail/v1"

// 能力名（清单 capabilities）。
const (
	CapUpgradeEdition = "upgrade_edition"
	CapChangeDomain   = "change_domain"
)

func init() {
	extplugin.RegisterType(plugin.TypeMailProvider, func(mf *extplugin.Manifest, call extplugin.Caller) (plugin.Plugin, error) {
		return &externalProvider{mf: mf, call: call}, nil
	})
}

// externalProvider 把 MailProviderPlugin 的每个方法转成一次签名的 HTTP 调用。
type externalProvider struct {
	mf   *extplugin.Manifest
	call extplugin.Caller

	infoMu    sync.Mutex
	info      *infoResp
	infoUntil time.Time
}

var (
	_ plugin.MailProviderPlugin  = (*externalProvider)(nil)
	_ plugin.MailEditionUpgrader = (*externalProvider)(nil)
	_ plugin.MailDomainChanger   = (*externalProvider)(nil)
)

func (e *externalProvider) Manifest() plugin.Manifest { return e.mf.ToPlugin() }
func (e *externalProvider) ExternalPlugin() bool      { return true }

// Remote 远端清单（后台展示版本 / 能力）。
func (e *externalProvider) Remote() *extplugin.Manifest { return e.mf }

type infoResp struct {
	Editions     []plugin.MailEdition `json:"editions"`
	MinUsers     int                  `json:"min_users"`
	MaxUsers     int                  `json:"max_users"`
	MinYears     int                  `json:"min_years"`
	MaxYears     int                  `json:"max_years"`
	PasswordRule string               `json:"password_rule"`
}

// MailInfo 能力来自清单 capabilities（登记时缓存，不发请求）；版本列表、用户数范围从 /mail/v1/info 取
// （必选动词：没有版本就卖不了），取到缓存 10 分钟，取不到 1 分钟后再试。
func (e *externalProvider) MailInfo(ctx context.Context) plugin.MailProviderInfo {
	info := plugin.MailProviderInfo{
		Features: plugin.MailFeatures{UpgradeEdition: e.mf.Has(CapUpgradeEdition), ChangeDomain: e.mf.Has(CapChangeDomain)},
	}
	e.infoMu.Lock()
	defer e.infoMu.Unlock()
	if e.info == nil || time.Now().After(e.infoUntil) {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var out infoResp
		err := e.call(cctx, pathPrefix+"/info", map[string]any{}, &out)
		cancel()
		if err == nil {
			e.info = &out
			e.infoUntil = time.Now().Add(10 * time.Minute)
		} else {
			e.infoUntil = time.Now().Add(time.Minute)
		}
	}
	if e.info != nil {
		info.Editions = e.info.Editions
		info.MinUsers, info.MaxUsers = e.info.MinUsers, e.info.MaxUsers
		info.MinYears, info.MaxYears = e.info.MinYears, e.info.MaxYears
		info.PasswordRule = e.info.PasswordRule
	}
	return info
}

func (e *externalProvider) need(cap string) error {
	if !e.mf.Has(cap) {
		return plugin.ErrMailUnsupported
	}
	return nil
}

func (e *externalProvider) Prices(ctx context.Context) ([]plugin.MailEditionPrice, error) {
	var out struct {
		Prices []plugin.MailEditionPrice `json:"prices"`
	}
	if err := e.call(ctx, pathPrefix+"/prices", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return out.Prices, nil
}

func (e *externalProvider) CheckDomain(ctx context.Context, domain string) (*plugin.MailDomainCheck, error) {
	var out plugin.MailDomainCheck
	if err := e.call(ctx, pathPrefix+"/check-domain", map[string]any{"domain": domain}, &out); err != nil {
		return nil, err
	}
	if out.Domain == "" {
		out.Domain = domain
	}
	return &out, nil
}

// opHandleWire 线上的 MailOpHandle（时间是字符串）。
type opHandleWire struct {
	TaskID   string       `json:"task_id"`
	Status   string       `json:"status"`
	Message  string       `json:"message"`
	FailCode string       `json:"fail_code"`
	Mailbox  *mailboxWire `json:"mailbox"`
}

type mailboxWire struct {
	UpstreamID   string `json:"upstream_id"`
	Domain       string `json:"domain"`
	Edition      string `json:"edition"`
	Users        int    `json:"users"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
	ExpiresAt    string `json:"expires_at"`
	WebmailURL   string `json:"webmail_url"`
	AdminAccount string `json:"admin_account"`
}

// ParseTime 线上时间：RFC3339，也接受 "2006-01-02 15:04:05" 与 "2006-01-02"（按主程序时区）。
func ParseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (w *mailboxWire) toInfo() *plugin.MailboxInfo {
	if w == nil {
		return nil
	}
	return &plugin.MailboxInfo{UpstreamID: w.UpstreamID, Domain: w.Domain, Edition: w.Edition, Users: w.Users, Status: w.Status,
		CreatedAt: ParseTime(w.CreatedAt), ExpiresAt: ParseTime(w.ExpiresAt), WebmailURL: w.WebmailURL, AdminAccount: w.AdminAccount}
}

func (w *opHandleWire) toHandle(path string) (*plugin.MailOpHandle, error) {
	h := &plugin.MailOpHandle{TaskID: w.TaskID, Status: w.Status, Message: w.Message, FailCode: w.FailCode, Mailbox: w.Mailbox.toInfo()}
	switch h.Status {
	case plugin.OpSuccess, plugin.OpFailed:
	case plugin.OpPending:
		if h.TaskID == "" {
			return nil, fmt.Errorf("插件 %s 返回 pending 但没有 task_id，无法轮询", path)
		}
	default:
		return nil, fmt.Errorf("插件 %s 返回的任务状态 %q 不认识（应为 pending / success / failed）", path, h.Status)
	}
	return h, nil
}

func (e *externalProvider) handle(ctx context.Context, path string, args any) (*plugin.MailOpHandle, error) {
	var out opHandleWire
	if err := e.call(ctx, path, args, &out); err != nil {
		return nil, err
	}
	return out.toHandle(path)
}

func refArgs(ref plugin.MailRef, m map[string]any) map[string]any {
	m["upstream_id"] = ref.UpstreamID
	m["domain"] = ref.Domain
	return m
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func (e *externalProvider) Create(ctx context.Context, req plugin.MailCreateRequest) (*plugin.MailOpHandle, error) {
	return e.handle(ctx, pathPrefix+"/create", map[string]any{
		"domain": req.Domain, "edition": req.Edition, "users": req.Users, "years": req.Years,
		"admin_password": req.AdminPassword, "idempotency_key": req.IdempotencyKey,
	})
}

func (e *externalProvider) Renew(ctx context.Context, req plugin.MailRenewRequest) (*plugin.MailOpHandle, error) {
	return e.handle(ctx, pathPrefix+"/renew", refArgs(req.MailRef, map[string]any{
		"edition": req.Edition, "users": req.Users, "years": req.Years, "current_expiry": rfc3339(req.CurrentExpiry),
		"idempotency_key": req.IdempotencyKey,
	}))
}

func (e *externalProvider) SetUsers(ctx context.Context, req plugin.MailUsersRequest) (*plugin.MailOpHandle, error) {
	return e.handle(ctx, pathPrefix+"/users", refArgs(req.MailRef, map[string]any{
		"edition": req.Edition, "users": req.Users, "idempotency_key": req.IdempotencyKey,
	}))
}

func (e *externalProvider) UpgradeEdition(ctx context.Context, req plugin.MailUpgradeRequest) (*plugin.MailOpHandle, error) {
	if err := e.need(CapUpgradeEdition); err != nil {
		return nil, err
	}
	return e.handle(ctx, pathPrefix+"/upgrade", refArgs(req.MailRef, map[string]any{
		"from_edition": req.FromEdition, "to_edition": req.ToEdition, "users": req.Users, "idempotency_key": req.IdempotencyKey,
	}))
}

func (e *externalProvider) ChangeDomain(ctx context.Context, req plugin.MailChangeDomainRequest) (*plugin.MailOpHandle, error) {
	if err := e.need(CapChangeDomain); err != nil {
		return nil, err
	}
	return e.handle(ctx, pathPrefix+"/change-domain", refArgs(req.MailRef, map[string]any{
		"new_domain": req.NewDomain, "idempotency_key": req.IdempotencyKey,
	}))
}

func (e *externalProvider) QueryTask(ctx context.Context, q plugin.MailTaskQuery) (*plugin.MailOpHandle, error) {
	h, err := e.handle(ctx, pathPrefix+"/task", refArgs(q.MailRef, map[string]any{"task_id": q.TaskID, "op": q.Op}))
	if err != nil {
		return nil, err
	}
	if h.TaskID == "" {
		h.TaskID = q.TaskID
	}
	return h, nil
}

func (e *externalProvider) Describe(ctx context.Context, ref plugin.MailRef) (*plugin.MailboxInfo, error) {
	var out mailboxWire
	if err := e.call(ctx, pathPrefix+"/describe", refArgs(ref, map[string]any{}), &out); err != nil {
		return nil, err
	}
	if out.Domain == "" {
		out.Domain = ref.Domain
	}
	return out.toInfo(), nil
}

func (e *externalProvider) ResetAdminPassword(ctx context.Context, req plugin.MailPasswordRequest) error {
	return e.call(ctx, pathPrefix+"/password", refArgs(req.MailRef, map[string]any{"password": req.Password}), nil)
}

func (e *externalProvider) DNSRecords(ctx context.Context, ref plugin.MailRef) ([]plugin.MailDNSRecord, error) {
	var out struct {
		Records []plugin.MailDNSRecord `json:"records"`
	}
	if err := e.call(ctx, pathPrefix+"/dns-records", refArgs(ref, map[string]any{}), &out); err != nil {
		return nil, err
	}
	for _, r := range out.Records {
		if strings.TrimSpace(r.Type) == "" || strings.TrimSpace(r.Value) == "" {
			return nil, errors.New("插件返回的解析记录缺少 type 或 value")
		}
	}
	return out.Records, nil
}
