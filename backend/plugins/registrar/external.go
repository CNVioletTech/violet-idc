// Package registrar 域名注册商插件：外部 HTTP 插件适配器（契约 v1）与测试用 mock 注册商。
//
// 驱动接口见 pkg/plugin/registrar.go，协议文档见 docs/registrar-plugin.md。
package registrar

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"
)

// 外部注册商插件的动词前缀。路径里带版本号：不兼容的改动出 /registrar/v2/，
// 两套路径可以在一个插件服务里并存，主程序按自己实现的版本调。
const pathPrefix = "/registrar/v1"

// 能力名（清单 capabilities）。
const (
	CapTransfer            = "transfer"
	CapRedeem              = "redeem"
	CapChangeContact       = "change_contact"
	CapTransferOut         = "transfer_out"
	CapDNS                 = "dns"
	CapContactVerification = "contact_verification"
	CapInfo                = "info"
)

func init() {
	extplugin.RegisterType(plugin.TypeRegistrar, func(mf *extplugin.Manifest, call extplugin.Caller) (plugin.Plugin, error) {
		return &externalRegistrar{mf: mf, call: call}, nil
	})
}

// externalRegistrar 把 RegistrarPlugin 的每个方法转成一次签名的 HTTP 调用。
type externalRegistrar struct {
	mf   *extplugin.Manifest
	call extplugin.Caller

	infoMu    sync.Mutex
	info      *infoResp
	infoUntil time.Time
}

var (
	_ plugin.RegistrarPlugin      = (*externalRegistrar)(nil)
	_ plugin.RegistrarTransfer    = (*externalRegistrar)(nil)
	_ plugin.RegistrarRedeem      = (*externalRegistrar)(nil)
	_ plugin.RegistrarOwnerChange = (*externalRegistrar)(nil)
	_ plugin.RegistrarTransferOut = (*externalRegistrar)(nil)
	_ plugin.RegistrarDNS         = (*externalRegistrar)(nil)
)

func (e *externalRegistrar) Manifest() plugin.Manifest { return e.mf.ToPlugin() }
func (e *externalRegistrar) ExternalPlugin() bool      { return true }

// Remote 远端清单（后台展示版本/能力）。
func (e *externalRegistrar) Remote() *extplugin.Manifest { return e.mf }

type infoResp struct {
	MinYears           int                 `json:"min_years"`
	MaxYears           int                 `json:"max_years"`
	DefaultNameServers []string            `json:"default_name_servers"`
	DocumentKinds      map[string][]string `json:"document_kinds"`
	TestSuffixes       []string            `json:"test_suffixes"`
}

// RegistrarInfo 能力来自清单 capabilities（登记时缓存，不发请求）；
// 年限、默认 DNS 这些细节声明了 info 能力才去取，取到缓存 10 分钟，取不到用默认值。
func (e *externalRegistrar) RegistrarInfo(ctx context.Context) plugin.RegistrarInfo {
	info := plugin.RegistrarInfo{
		Features: plugin.RegistrarFeatures{
			Transfer:            e.mf.Has(CapTransfer),
			Redeem:              e.mf.Has(CapRedeem),
			ChangeContact:       e.mf.Has(CapChangeContact),
			TransferOut:         e.mf.Has(CapTransferOut),
			DNS:                 e.mf.Has(CapDNS),
			ContactVerification: e.mf.Has(CapContactVerification),
		},
		// 外部插件的实名证件一律离开本机：管理员启用前必须确认
		SendsDocumentsOffsite: true,
	}
	if !e.mf.Has(CapInfo) {
		return info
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
			// 失败也缓存一会儿，别让每次读能力都卡 5 秒
			e.infoUntil = time.Now().Add(time.Minute)
		}
	}
	if e.info != nil {
		info.MinYears, info.MaxYears = e.info.MinYears, e.info.MaxYears
		info.DefaultNameServers = e.info.DefaultNameServers
		info.DocumentKinds = e.info.DocumentKinds
		info.TestSuffixes = e.info.TestSuffixes
	}
	return info
}

func (e *externalRegistrar) need(cap string) error {
	if !e.mf.Has(cap) {
		return plugin.ErrRegistrarUnsupported
	}
	return nil
}

func (e *externalRegistrar) Check(ctx context.Context, names []string) ([]plugin.DomainCheckResult, error) {
	var out struct {
		Results []plugin.DomainCheckResult `json:"results"`
	}
	if err := e.call(ctx, pathPrefix+"/check", map[string]any{"names": names}, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func (e *externalRegistrar) Prices(ctx context.Context) ([]plugin.SuffixPrice, error) {
	var out struct {
		Prices []plugin.SuffixPrice `json:"prices"`
	}
	if err := e.call(ctx, pathPrefix+"/prices", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return out.Prices, nil
}

type docArg struct {
	Kind       string `json:"kind"`
	Filename   string `json:"filename,omitempty"`
	MimeType   string `json:"mime_type,omitempty"`
	DataBase64 string `json:"data_base64"`
}

func (e *externalRegistrar) SubmitContact(ctx context.Context, req plugin.ContactSubmission) (*plugin.ContactResult, error) {
	docs := make([]docArg, 0, len(req.Documents))
	for _, d := range req.Documents {
		docs = append(docs, docArg{Kind: d.Kind, Filename: d.Filename, MimeType: d.MimeType,
			DataBase64: base64.StdEncoding.EncodeToString(d.Data)})
	}
	var out plugin.ContactResult
	if err := e.call(ctx, pathPrefix+"/contact/submit", map[string]any{
		"ref": req.Ref, "upstream_id": req.UpstreamID, "profile": req.Profile, "documents": docs,
	}, &out); err != nil {
		return nil, err
	}
	return checkContact(&out)
}

func (e *externalRegistrar) QueryContact(ctx context.Context, upstreamID string) (*plugin.ContactResult, error) {
	var out plugin.ContactResult
	if err := e.call(ctx, pathPrefix+"/contact/query", map[string]any{"upstream_id": upstreamID}, &out); err != nil {
		return nil, err
	}
	if out.UpstreamID == "" {
		out.UpstreamID = upstreamID
	}
	return checkContact(&out)
}

func checkContact(r *plugin.ContactResult) (*plugin.ContactResult, error) {
	switch r.Status {
	case plugin.ContactStatusPending, plugin.ContactStatusApproved, plugin.ContactStatusRejected:
	default:
		return nil, fmt.Errorf("插件返回的模板状态 %q 不认识（应为 pending / approved / rejected）", r.Status)
	}
	if r.UpstreamID == "" {
		return nil, errors.New("插件没有返回上游模板编号 upstream_id")
	}
	return r, nil
}

// handle 解析并校验一个 OpHandle：状态必须是三个合法值之一，pending 必须带任务号。
func (e *externalRegistrar) handle(ctx context.Context, path string, args any) (*plugin.OpHandle, error) {
	var out opHandleWire
	if err := e.call(ctx, path, args, &out); err != nil {
		return nil, err
	}
	return out.toHandle(path)
}

// opHandleWire 线上的 OpHandle（时间是 RFC3339 字符串）。
type opHandleWire struct {
	TaskID   string          `json:"task_id"`
	Status   string          `json:"status"`
	Message  string          `json:"message"`
	FailCode string          `json:"fail_code"`
	Domain   *domainInfoWire `json:"domain"`
}

type domainInfoWire struct {
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	RegisteredAt string   `json:"registered_at"`
	ExpiresAt    string   `json:"expires_at"`
	NameServers  []string `json:"name_servers"`
	Locked       *bool    `json:"locked"`
	Redemption   bool     `json:"redemption"`
}

func parseTime(s string) time.Time {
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

func (w *domainInfoWire) toInfo() *plugin.DomainInfo {
	if w == nil {
		return nil
	}
	return &plugin.DomainInfo{Name: w.Name, Status: w.Status, RegisteredAt: parseTime(w.RegisteredAt),
		ExpiresAt: parseTime(w.ExpiresAt), NameServers: w.NameServers, Locked: w.Locked, Redemption: w.Redemption}
}

func (w *opHandleWire) toHandle(path string) (*plugin.OpHandle, error) {
	h := &plugin.OpHandle{TaskID: w.TaskID, Status: w.Status, Message: w.Message, FailCode: w.FailCode, Domain: w.Domain.toInfo()}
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

func (e *externalRegistrar) Register(ctx context.Context, req plugin.RegisterRequest) (*plugin.OpHandle, error) {
	return e.handle(ctx, pathPrefix+"/register", map[string]any{
		"name": req.Name, "unicode": req.Unicode, "years": req.Years, "contact_id": req.ContactID,
		"name_servers": nonNil(req.NameServers), "idempotency_key": req.IdempotencyKey,
	})
}

func (e *externalRegistrar) Renew(ctx context.Context, req plugin.RenewRequest) (*plugin.OpHandle, error) {
	exp := ""
	if !req.CurrentExpiry.IsZero() {
		exp = req.CurrentExpiry.Format(time.RFC3339)
	}
	return e.handle(ctx, pathPrefix+"/renew", map[string]any{
		"name": req.Name, "years": req.Years, "current_expiry": exp, "idempotency_key": req.IdempotencyKey,
	})
}

func (e *externalRegistrar) SetNameServers(ctx context.Context, req plugin.NameServerRequest) (*plugin.OpHandle, error) {
	return e.handle(ctx, pathPrefix+"/nameservers", map[string]any{
		"name": req.Name, "name_servers": nonNil(req.NameServers), "idempotency_key": req.IdempotencyKey,
	})
}

func (e *externalRegistrar) QueryTask(ctx context.Context, q plugin.TaskQuery) (*plugin.OpHandle, error) {
	h, err := e.handle(ctx, pathPrefix+"/task", map[string]any{"task_id": q.TaskID, "op": q.Op, "name": q.Name})
	if err != nil {
		return nil, err
	}
	if h.TaskID == "" {
		h.TaskID = q.TaskID
	}
	return h, nil
}

func (e *externalRegistrar) Describe(ctx context.Context, name string) (*plugin.DomainInfo, error) {
	var out domainInfoWire
	if err := e.call(ctx, pathPrefix+"/describe", map[string]any{"name": name}, &out); err != nil {
		return nil, err
	}
	if out.Name == "" {
		out.Name = name
	}
	return out.toInfo(), nil
}

func (e *externalRegistrar) TransferIn(ctx context.Context, req plugin.TransferRequest) (*plugin.OpHandle, error) {
	if err := e.need(CapTransfer); err != nil {
		return nil, err
	}
	return e.handle(ctx, pathPrefix+"/transfer", map[string]any{
		"name": req.Name, "unicode": req.Unicode, "auth_code": req.AuthCode, "contact_id": req.ContactID,
		"years": req.Years, "idempotency_key": req.IdempotencyKey,
	})
}

func (e *externalRegistrar) Redeem(ctx context.Context, req plugin.RedeemRequest) (*plugin.OpHandle, error) {
	if err := e.need(CapRedeem); err != nil {
		return nil, err
	}
	return e.handle(ctx, pathPrefix+"/redeem", map[string]any{"name": req.Name, "idempotency_key": req.IdempotencyKey})
}

func (e *externalRegistrar) ChangeContact(ctx context.Context, req plugin.ChangeContactRequest) (*plugin.OpHandle, error) {
	if err := e.need(CapChangeContact); err != nil {
		return nil, err
	}
	return e.handle(ctx, pathPrefix+"/change-contact", map[string]any{
		"name": req.Name, "contact_id": req.ContactID, "idempotency_key": req.IdempotencyKey,
	})
}

func (e *externalRegistrar) AuthCode(ctx context.Context, name string) (string, error) {
	if err := e.need(CapTransferOut); err != nil {
		return "", err
	}
	var out struct {
		AuthCode string `json:"auth_code"`
	}
	if err := e.call(ctx, pathPrefix+"/auth-code", map[string]any{"name": name}, &out); err != nil {
		return "", err
	}
	if out.AuthCode == "" {
		return "", errors.New("插件没有返回转移码")
	}
	return out.AuthCode, nil
}

func (e *externalRegistrar) SetTransferLock(ctx context.Context, name string, locked bool) error {
	if err := e.need(CapTransferOut); err != nil {
		return err
	}
	return e.call(ctx, pathPrefix+"/lock", map[string]any{"name": name, "locked": locked}, nil)
}

func (e *externalRegistrar) ListRecords(ctx context.Context, name string) ([]plugin.DNSRecord, error) {
	if err := e.need(CapDNS); err != nil {
		return nil, err
	}
	var out struct {
		Records []plugin.DNSRecord `json:"records"`
	}
	if err := e.call(ctx, pathPrefix+"/dns/list", map[string]any{"name": name}, &out); err != nil {
		return nil, err
	}
	return out.Records, nil
}

func (e *externalRegistrar) AddRecord(ctx context.Context, name string, rec plugin.DNSRecord) (*plugin.DNSRecord, error) {
	if err := e.need(CapDNS); err != nil {
		return nil, err
	}
	var out struct {
		Record plugin.DNSRecord `json:"record"`
	}
	if err := e.call(ctx, pathPrefix+"/dns/add", map[string]any{"name": name, "record": rec}, &out); err != nil {
		return nil, err
	}
	if out.Record.ID == "" {
		return nil, errors.New("插件没有返回新记录的 id")
	}
	return &out.Record, nil
}

func (e *externalRegistrar) UpdateRecord(ctx context.Context, name string, rec plugin.DNSRecord) error {
	if err := e.need(CapDNS); err != nil {
		return err
	}
	return e.call(ctx, pathPrefix+"/dns/update", map[string]any{"name": name, "record": rec}, nil)
}

func (e *externalRegistrar) DeleteRecord(ctx context.Context, name, recordID string) error {
	if err := e.need(CapDNS); err != nil {
		return err
	}
	return e.call(ctx, pathPrefix+"/dns/delete", map[string]any{"name": name, "record_id": recordID}, nil)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
