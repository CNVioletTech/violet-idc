package mailprovider

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// MockName 测试邮箱服务商的插件标识。
const MockName = "mail_mock"

// mockProvider 只用于开发和测试的邮箱服务商：不连任何上游，行为由域名本身和插件配置决定，
// 让前端和集成测试能把开通、续费、加用户、升级、换绑、重置密码、解析记录、上游余额不足全流程跑通。
//
// 和其它插件一样默认不启用（plugins 表里没有记录 = 未启用），要在「插件管理」里手动打开；
// 生产环境（APP_PROJECT_ENV=production）默认拒绝一切操作，除非配置里打开「允许在生产环境使用」。
//
// 域名规则（看第一段标签）：
//   - 含 taken → 不能开通（已在别处开过企业邮箱）
//   - fail 开头 → 检查能开，但开通任务最终失败（测开通失败退款）
//   - reject 开头 → 开通时上游说域名不能用（测「退回待绑定域名、不退款」）
//
// 状态写在 plugin_kv 表里（键 mail_mock:state），重启不丢；没有数据库时只在内存。
type mockProvider struct {
	cfgOverride map[string]string

	mu     sync.Mutex
	loaded bool
	st     mockState
}

type mockState struct {
	Seq   int64                   `json:"seq"`
	Boxes map[string]*mockBox     `json:"boxes"` // domain → 邮箱
	Tasks map[string]*mockMailJob `json:"tasks"`
	Idem  map[string]string       `json:"idem"` // idempotency_key → task_id
}

type mockBox struct {
	ID        string    `json:"id"`
	Domain    string    `json:"domain"`
	Edition   string    `json:"edition"`
	Users     int       `json:"users"`
	Created   time.Time `json:"created"`
	ExpiresAt time.Time `json:"expires_at"`
}

type mockMailJob struct {
	ID      string `json:"id"`
	Op      string `json:"op"`
	Domain  string `json:"domain"`
	NewDom  string `json:"new_domain"`
	Edition string `json:"edition"`
	Users   int    `json:"users"`
	Years   int    `json:"years"`
	Polls   int    `json:"polls"`
	Fail    string `json:"fail"`
	FailMsg string `json:"fail_msg"`
	Done    bool   `json:"done"`
}

// mockEditions 三个版本：标准版可以升级到 Pro；外贸版独立（全球中继，不能从标准版升）。
var mockEditions = []plugin.MailEdition{
	{Code: "standard", Title: "标准版", Description: "适合一般办公收发信",
		UpgradeTo: []string{"pro"},
		Specs:     []plugin.MailSpec{{Label: "每用户容量", Value: "5G"}, {Label: "单封附件", Value: "50M"}}},
	{Code: "pro", Title: "Pro 版", Description: "更大容量，带邮件归档与审计",
		Specs: []plugin.MailSpec{{Label: "每用户容量", Value: "20G"}, {Label: "单封附件", Value: "200M"}, {Label: "邮件归档", Value: "支持"}}},
	{Code: "foreign_trade", Title: "外贸版", Description: "海外收发信走全球中继",
		Specs: []plugin.MailSpec{{Label: "每用户容量", Value: "10G"}, {Label: "全球中继", Value: "支持"}}},
}

// mockPrices 成本价（每用户每年，人民币）。
var mockPrices = []plugin.MailEditionPrice{
	{Edition: "standard", Currency: "CNY", FirstYear: "50.00", Renew: "100.00", PerUser: "100.00"},
	{Edition: "pro", Currency: "CNY", FirstYear: "120.00", Renew: "200.00", PerUser: "200.00"},
	{Edition: "foreign_trade", Currency: "CNY", FirstYear: "150.00", Renew: "180.00"},
}

func init() { plugin.Register(&mockProvider{}) }

// NewMock 测试用：带固定配置的独立实例（不读 PluginManager、不碰数据库）。
func NewMock(cfg map[string]string) plugin.MailProviderPlugin {
	if cfg == nil {
		cfg = map[string]string{}
	}
	return &mockProvider{cfgOverride: cfg, loaded: true, st: newMockState()}
}

func newMockState() mockState {
	return mockState{Boxes: map[string]*mockBox{}, Tasks: map[string]*mockMailJob{}, Idem: map[string]string{}}
}

var (
	_ plugin.MailProviderPlugin  = (*mockProvider)(nil)
	_ plugin.MailEditionUpgrader = (*mockProvider)(nil)
	_ plugin.MailDomainChanger   = (*mockProvider)(nil)
)

func (m *mockProvider) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        MockName,
		Type:        plugin.TypeMailProvider,
		Title:       "测试邮箱服务商（仅开发测试）",
		Version:     "1.0.0",
		Description: "只用于开发和测试，不连接任何真实服务商、不产生真实邮箱。默认不启用，生产环境默认拒绝使用。域名含 taken 不能开通，fail 开头的开通会失败，reject 开头的开通时会被退回待绑定。",
		Author:      "紫薇科技",
		ConfigSchema: []plugin.ConfigField{
			{Key: "insufficient_funds", Label: "模拟上游余额不足", Type: plugin.FieldSelect, Default: "off",
				Options: []plugin.Option{{Label: "不模拟", Value: "off"}, {Label: "提交时报余额不足", Value: "submit"}, {Label: "任务执行时报余额不足", Value: "task"}},
				Help:    "打开后开通、续费、加用户、升级都会因「上游余额不足」失败，用来测挂起与一键重试"},
			{Key: "poll_rounds", Label: "任务轮询几次才出结果", Type: plugin.FieldNumber, Default: "1",
				Help: "0 = 提交即完成；N = 前 N 次查询返回处理中"},
			{Key: "allow_production", Label: "允许在生产环境使用", Type: plugin.FieldSwitch, Default: "0",
				Help: "只在演示站打开。正式运营的站点打开它，客户就能下单买到不存在的邮箱"},
		},
	}
}

func (m *mockProvider) MailInfo(context.Context) plugin.MailProviderInfo {
	return plugin.MailProviderInfo{
		Features: plugin.MailFeatures{UpgradeEdition: true, ChangeDomain: true},
		Editions: mockEditions,
		MinUsers: 5, MaxUsers: 2000, MinYears: 1, MaxYears: 5,
		PasswordRule: "8–32 位，同时包含字母和数字",
		TestOnly:     true,
	}
}

func (m *mockProvider) cfg() map[string]string {
	if m.cfgOverride != nil {
		return m.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config(MockName)
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

func (m *mockProvider) guard() error {
	if m.cfgOverride != nil {
		return nil
	}
	if globals.Cfg != nil && strings.EqualFold(globals.Cfg.Project.Env, "production") && !truthy(m.cfg()["allow_production"]) {
		return &plugin.MailError{Code: plugin.MailErrUnsupported, Message: "测试邮箱服务商不能在生产环境使用"}
	}
	return nil
}

func (m *mockProvider) pollRounds() int {
	n, err := strconv.Atoi(strings.TrimSpace(m.cfg()["poll_rounds"]))
	if err != nil || n < 0 {
		return 1
	}
	if n > 20 {
		n = 20
	}
	return n
}

const mockKVKey = "mail_mock:state"

func (m *mockProvider) lock(ctx context.Context) {
	m.mu.Lock()
	if m.loaded {
		return
	}
	m.st = newMockState()
	if globals.DB != nil && globals.DB.Pool != nil {
		var raw string
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT v FROM plugin_kv WHERE k = $1`, mockKVKey).Scan(&raw); err == nil && raw != "" {
			var st mockState
			if sonic.UnmarshalString(raw, &st) == nil {
				if st.Boxes == nil {
					st.Boxes = map[string]*mockBox{}
				}
				if st.Tasks == nil {
					st.Tasks = map[string]*mockMailJob{}
				}
				if st.Idem == nil {
					st.Idem = map[string]string{}
				}
				m.st = st
			}
		}
	}
	m.loaded = true
}

func (m *mockProvider) unlock(ctx context.Context, dirty bool) {
	defer m.mu.Unlock()
	if !dirty || m.cfgOverride != nil || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	raw, err := sonic.MarshalString(m.st)
	if err != nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO plugin_kv (k, v, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (k) DO UPDATE SET v = EXCLUDED.v, updated_at = NOW()`, mockKVKey, raw); err != nil {
		hlog.CtxWarnf(ctx, "[MAIL_MOCK] 保存状态失败: %v", err)
	}
}

func label(domain string) string {
	if i := strings.IndexByte(domain, '.'); i > 0 {
		return domain[:i]
	}
	return domain
}

func (m *mockProvider) Prices(context.Context) ([]plugin.MailEditionPrice, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	return append([]plugin.MailEditionPrice(nil), mockPrices...), nil
}

func (m *mockProvider) CheckDomain(ctx context.Context, domain string) (*plugin.MailDomainCheck, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	r := &plugin.MailDomainCheck{Domain: domain, Available: true}
	if strings.Contains(label(domain), "taken") || m.st.Boxes[domain] != nil {
		r.Available, r.Reason = false, "该域名已开通过企业邮箱"
	}
	return r, nil
}

func moneyOp(op string) bool {
	return op == "create" || op == "renew" || op == "add_users" || op == "upgrade"
}

// submit 建一个任务（幂等）。insufficient_funds=submit 时当场回失败。
func (m *mockProvider) submit(ctx context.Context, op, key string, fill func(j *mockMailJob) (failCode, failMsg string)) (*plugin.MailOpHandle, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	if moneyOp(op) && m.cfg()["insufficient_funds"] == "submit" {
		return &plugin.MailOpHandle{Status: plugin.OpFailed, FailCode: plugin.MailErrInsufficientFunds, Message: "上游账户余额不足（模拟）"}, nil
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	if key != "" {
		if id, ok := m.st.Idem[key]; ok {
			if j := m.st.Tasks[id]; j != nil {
				return m.view(j), nil
			}
		}
	}
	m.st.Seq++
	j := &mockMailJob{ID: fmt.Sprintf("MAILMOCK-%06d", m.st.Seq), Op: op}
	if fill != nil {
		j.Fail, j.FailMsg = fill(j)
	}
	if j.Fail == "" && moneyOp(op) && m.cfg()["insufficient_funds"] == "task" {
		j.Fail, j.FailMsg = plugin.MailErrInsufficientFunds, "上游账户余额不足（模拟）"
	}
	m.st.Tasks[j.ID] = j
	if key != "" {
		m.st.Idem[key] = j.ID
	}
	if m.pollRounds() == 0 {
		m.finish(j)
	}
	return m.view(j), nil
}

func (m *mockProvider) finish(j *mockMailJob) {
	if j.Done {
		return
	}
	j.Done = true
	if j.Fail != "" {
		return
	}
	now := time.Now()
	b := m.st.Boxes[j.Domain]
	switch j.Op {
	case "create":
		if b != nil {
			j.Fail, j.FailMsg = plugin.MailErrDomainUnavailable, "该域名已开通过企业邮箱"
			return
		}
		m.st.Seq++
		years := j.Years
		if years <= 0 {
			years = 1
		}
		m.st.Boxes[j.Domain] = &mockBox{ID: fmt.Sprintf("MB%06d", m.st.Seq), Domain: j.Domain, Edition: j.Edition,
			Users: j.Users, Created: now, ExpiresAt: now.AddDate(years, 0, 0)}
	case "renew":
		if b == nil {
			j.Fail, j.FailMsg = plugin.MailErrNotRenewable, "邮箱不在本服务商"
			return
		}
		base := b.ExpiresAt
		if base.Before(now) {
			base = now
		}
		b.ExpiresAt = base.AddDate(j.Years, 0, 0)
	case "add_users":
		if b == nil {
			j.Fail, j.FailMsg = plugin.MailErrUpstream, "邮箱不在本服务商"
			return
		}
		b.Users = j.Users
	case "upgrade":
		if b == nil {
			j.Fail, j.FailMsg = plugin.MailErrUpstream, "邮箱不在本服务商"
			return
		}
		b.Edition = j.Edition
	case "change_domain":
		if b == nil {
			j.Fail, j.FailMsg = plugin.MailErrUpstream, "邮箱不在本服务商"
			return
		}
		if m.st.Boxes[j.NewDom] != nil {
			j.Fail, j.FailMsg = plugin.MailErrDomainUnavailable, "新域名已开通过企业邮箱"
			return
		}
		delete(m.st.Boxes, j.Domain)
		b.Domain = j.NewDom
		m.st.Boxes[j.NewDom] = b
		j.Domain = j.NewDom
	}
}

func (m *mockProvider) info(b *mockBox) *plugin.MailboxInfo {
	return &plugin.MailboxInfo{UpstreamID: b.ID, Domain: b.Domain, Edition: b.Edition, Users: b.Users, Status: "normal",
		CreatedAt: b.Created, ExpiresAt: b.ExpiresAt, WebmailURL: "https://mail-mock.example.com/?domain=" + b.Domain,
		AdminAccount: "postmaster@" + b.Domain}
}

func (m *mockProvider) view(j *mockMailJob) *plugin.MailOpHandle {
	h := &plugin.MailOpHandle{TaskID: j.ID, Status: plugin.OpPending}
	if !j.Done {
		return h
	}
	if j.Fail != "" {
		h.Status, h.FailCode, h.Message = plugin.OpFailed, j.Fail, j.FailMsg
		return h
	}
	h.Status = plugin.OpSuccess
	if b := m.st.Boxes[j.Domain]; b != nil {
		h.Mailbox = m.info(b)
	}
	return h
}

func (m *mockProvider) Create(ctx context.Context, req plugin.MailCreateRequest) (*plugin.MailOpHandle, error) {
	if len(req.AdminPassword) < 8 {
		return nil, plugin.NewMailError(plugin.MailErrInvalidRequest, "管理员密码太短")
	}
	return m.submit(ctx, "create", req.IdempotencyKey, func(j *mockMailJob) (string, string) {
		j.Domain, j.Edition, j.Users, j.Years = req.Domain, req.Edition, req.Users, req.Years
		if _, ok := m.MailInfo(ctx).Edition(req.Edition); !ok {
			return plugin.MailErrInvalidRequest, "没有这个版本：" + req.Edition
		}
		if req.Users < 5 {
			return plugin.MailErrInvalidRequest, "至少 5 个用户"
		}
		l := label(req.Domain)
		switch {
		case strings.HasPrefix(l, "fail"):
			return plugin.MailErrUpstream, "上游开通失败（模拟）"
		case strings.HasPrefix(l, "reject"), strings.Contains(l, "taken"), m.st.Boxes[req.Domain] != nil:
			return plugin.MailErrDomainUnavailable, "该域名已开通过企业邮箱（模拟）"
		}
		return "", ""
	})
}

func (m *mockProvider) Renew(ctx context.Context, req plugin.MailRenewRequest) (*plugin.MailOpHandle, error) {
	return m.submit(ctx, "renew", req.IdempotencyKey, func(j *mockMailJob) (string, string) {
		j.Domain, j.Years = req.Domain, req.Years
		if j.Years <= 0 {
			j.Years = 1
		}
		return "", ""
	})
}

func (m *mockProvider) SetUsers(ctx context.Context, req plugin.MailUsersRequest) (*plugin.MailOpHandle, error) {
	return m.submit(ctx, "add_users", req.IdempotencyKey, func(j *mockMailJob) (string, string) {
		j.Domain, j.Users = req.Domain, req.Users
		if b := m.st.Boxes[req.Domain]; b != nil && req.Users <= b.Users {
			return plugin.MailErrInvalidRequest, "用户数只能增加"
		}
		return "", ""
	})
}

func (m *mockProvider) UpgradeEdition(ctx context.Context, req plugin.MailUpgradeRequest) (*plugin.MailOpHandle, error) {
	return m.submit(ctx, "upgrade", req.IdempotencyKey, func(j *mockMailJob) (string, string) {
		j.Domain, j.Edition = req.Domain, req.ToEdition
		from, _ := m.MailInfo(ctx).Edition(req.FromEdition)
		for _, t := range from.UpgradeTo {
			if t == req.ToEdition {
				return "", ""
			}
		}
		return plugin.MailErrInvalidRequest, "不能从 " + req.FromEdition + " 升级到 " + req.ToEdition
	})
}

func (m *mockProvider) ChangeDomain(ctx context.Context, req plugin.MailChangeDomainRequest) (*plugin.MailOpHandle, error) {
	return m.submit(ctx, "change_domain", req.IdempotencyKey, func(j *mockMailJob) (string, string) {
		j.Domain, j.NewDom = req.Domain, req.NewDomain
		if strings.Contains(label(req.NewDomain), "taken") {
			return plugin.MailErrDomainUnavailable, "新域名已开通过企业邮箱（模拟）"
		}
		return "", ""
	})
}

func (m *mockProvider) QueryTask(ctx context.Context, q plugin.MailTaskQuery) (*plugin.MailOpHandle, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	j := m.st.Tasks[q.TaskID]
	if j == nil {
		return nil, plugin.NewMailError(plugin.MailErrUpstream, "任务 %s 不存在", q.TaskID)
	}
	if !j.Done {
		j.Polls++
		if j.Polls >= m.pollRounds() {
			m.finish(j)
		}
	}
	return m.view(j), nil
}

func (m *mockProvider) box(ref plugin.MailRef) (*mockBox, error) {
	if b := m.st.Boxes[ref.Domain]; b != nil {
		return b, nil
	}
	return nil, plugin.NewMailError(plugin.MailErrUpstream, "邮箱 %s 不在本服务商", ref.Domain)
}

func (m *mockProvider) Describe(ctx context.Context, ref plugin.MailRef) (*plugin.MailboxInfo, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	b, err := m.box(ref)
	if err != nil {
		return nil, err
	}
	return m.info(b), nil
}

func (m *mockProvider) ResetAdminPassword(ctx context.Context, req plugin.MailPasswordRequest) error {
	if err := m.guard(); err != nil {
		return err
	}
	if len(req.Password) < 8 {
		return plugin.NewMailError(plugin.MailErrInvalidRequest, "密码至少 8 位")
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	_, err := m.box(req.MailRef) // 只校验邮箱在不在；密码不留存（真实插件也不该留存）
	return err
}

func (m *mockProvider) DNSRecords(ctx context.Context, ref plugin.MailRef) ([]plugin.MailDNSRecord, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	rec := func(host, typ, value string, prio int, purpose string, optional bool) plugin.MailDNSRecord {
		return plugin.MailDNSRecord{DNSRecord: plugin.DNSRecord{Host: host, Type: typ, Value: value, TTL: 600, Priority: prio},
			Purpose: purpose, Optional: optional}
	}
	return []plugin.MailDNSRecord{
		rec("@", "MX", "mx1.mail-mock.example.com", 5, "mx", false),
		rec("@", "MX", "mx2.mail-mock.example.com", 10, "mx", false),
		rec("@", "TXT", "v=spf1 include:spf.mail-mock.example.com -all", 0, "spf", false),
		rec("mail", "CNAME", "webmail.mail-mock.example.com", 0, "webmail", false),
		rec("imap", "CNAME", "imap.mail-mock.example.com", 0, "imap", true),
	}, nil
}
