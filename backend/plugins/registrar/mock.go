package registrar

import (
	"context"
	"errors"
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

// MockName 测试注册商的插件标识。
const MockName = "registrar_mock"

// mockRegistrar 只用于开发和测试的注册商：不连任何上游，行为由域名本身和插件配置决定，
// 让前端和集成测试能把查询、注册、续费、转入、实名、解析、上游余额不足全流程跑通。
//
// 生产环境（APP_PROJECT_ENV=production）默认拒绝一切操作，除非后台配置里打开
// 「允许在生产环境使用」——那只该在演示站上开。
//
// 域名规则（看第一段标签）：
//   - 含 taken、或已被本 mock 注册过 → 已注册
//   - premium 开头 → 溢价域名；reserved 开头 → 保留字
//   - fail 开头 → 能查到可注册，但注册任务最终失败（模拟上游拒绝）
//   - 转入时转移码填 bad 或 wrong → 转移码错误
//
// 状态（已注册域名、任务、模板、解析记录）写在 plugin_kv 表里，重启不丢；没有数据库时只在内存。
type mockRegistrar struct {
	// cfgOverride 测试注入配置，绕开 PluginManager
	cfgOverride map[string]string

	mu     sync.Mutex
	loaded bool
	st     mockState
}

type mockState struct {
	Seq      int64                         `json:"seq"`
	Domains  map[string]*mockDomain        `json:"domains"`
	Tasks    map[string]*mockTask          `json:"tasks"`
	Idem     map[string]string             `json:"idem"` // idempotency_key → task_id
	Contacts map[string]*mockContact       `json:"contacts"`
	Records  map[string][]plugin.DNSRecord `json:"records"`
}

type mockDomain struct {
	Name         string    `json:"name"`
	RegisteredAt time.Time `json:"registered_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	NameServers  []string  `json:"name_servers"`
	Locked       bool      `json:"locked"`
	ContactID    string    `json:"contact_id"`
	AuthCode     string    `json:"auth_code"`
}

type mockTask struct {
	ID       string    `json:"id"`
	Op       string    `json:"op"`
	Name     string    `json:"name"`
	Years    int       `json:"years"`
	Contact  string    `json:"contact"`
	NS       []string  `json:"ns"`
	Polls    int       `json:"polls"`
	Fail     string    `json:"fail"` // 最终失败的分类；空 = 成功
	FailMsg  string    `json:"fail_msg"`
	Done     bool      `json:"done"`
	Created  time.Time `json:"created"`
	Finished time.Time `json:"finished"`
}

type mockContact struct {
	ID     string `json:"id"`
	Ref    string `json:"ref"`
	Status string `json:"status"`
	Reason string `json:"reason"`
	Polls  int    `json:"polls"`
	Type   string `json:"type"`
	Owner  string `json:"owner"`
}

var mockDefaultNS = []string{"ns1.example.net", "ns2.example.net"}

// mockPrices 成本价表（人民币）。.test 是测试后缀，模拟西部数码那种「下单走通流程、不产生真实域名」。
var mockPrices = []plugin.SuffixPrice{
	{Suffix: ".com", Currency: "CNY", Register: "55.00", Renew: "69.00", Transfer: "65.00", Redeem: "180.00"},
	{Suffix: ".net", Currency: "CNY", Register: "65.00", Renew: "79.00", Transfer: "75.00", Redeem: "180.00"},
	{Suffix: ".cn", Currency: "CNY", Register: "29.00", Renew: "39.00", Transfer: "35.00", Redeem: "150.00"},
	{Suffix: ".com.cn", Currency: "CNY", Register: "29.00", Renew: "39.00", Transfer: "35.00", Redeem: "150.00"},
	{Suffix: ".top", Currency: "CNY", Register: "9.00", Renew: "29.00", Transfer: "25.00", Redeem: "120.00"},
	{Suffix: ".xyz", Currency: "CNY", Register: "12.00", Renew: "79.00", Transfer: "75.00", Redeem: "150.00"},
	{Suffix: ".test", Currency: "CNY", Register: "1.00", Renew: "1.00", Transfer: "1.00", Redeem: "1.00"},
}

func init() { plugin.Register(&mockRegistrar{}) }

// NewMock 测试用：带固定配置的独立实例（不读 PluginManager、不碰数据库）。
func NewMock(cfg map[string]string) plugin.RegistrarPlugin {
	if cfg == nil {
		cfg = map[string]string{}
	}
	m := &mockRegistrar{cfgOverride: cfg, loaded: true}
	m.st = newMockState()
	return m
}

func newMockState() mockState {
	return mockState{Domains: map[string]*mockDomain{}, Tasks: map[string]*mockTask{}, Idem: map[string]string{},
		Contacts: map[string]*mockContact{}, Records: map[string][]plugin.DNSRecord{}}
}

var (
	_ plugin.RegistrarPlugin      = (*mockRegistrar)(nil)
	_ plugin.RegistrarTransfer    = (*mockRegistrar)(nil)
	_ plugin.RegistrarRedeem      = (*mockRegistrar)(nil)
	_ plugin.RegistrarOwnerChange = (*mockRegistrar)(nil)
	_ plugin.RegistrarTransferOut = (*mockRegistrar)(nil)
	_ plugin.RegistrarDNS         = (*mockRegistrar)(nil)
)

func (m *mockRegistrar) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        MockName,
		Type:        plugin.TypeRegistrar,
		Title:       "测试注册商（仅开发测试）",
		Version:     "1.0.0",
		Description: "只用于开发和测试，不连接任何真实注册商、不产生真实域名。生产环境默认拒绝使用。taken 开头/含 taken 的域名显示已注册，fail 开头的注册会失败，转移码填 bad 会转入失败。",
		Author:      "紫薇科技",
		ConfigSchema: []plugin.ConfigField{
			{Key: "insufficient_funds", Label: "模拟上游余额不足", Type: plugin.FieldSelect, Default: "off",
				Options: []plugin.Option{{Label: "不模拟", Value: "off"}, {Label: "提交时报余额不足", Value: "submit"}, {Label: "任务执行时报余额不足", Value: "task"}},
				Help:    "打开后注册、续费、转入、赎回都会因「上游余额不足」失败，用来测挂起与一键重试"},
			{Key: "poll_rounds", Label: "任务轮询几次才出结果", Type: plugin.FieldNumber, Default: "1",
				Help: "0 = 提交即完成；N = 前 N 次查询返回处理中"},
			{Key: "realname_mode", Label: "模板实名审核", Type: plugin.FieldSelect, Default: "after_poll",
				Options: []plugin.Option{{Label: "提交即通过", Value: "auto_approve"}, {Label: "查询一次后通过", Value: "after_poll"}, {Label: "一律驳回", Value: "reject"}}},
			{Key: "allow_production", Label: "允许在生产环境使用", Type: plugin.FieldSwitch, Default: "0",
				Help: "只在演示站打开。正式运营的站点打开它，客户就能下单买到不存在的域名"},
		},
	}
}

func (m *mockRegistrar) RegistrarInfo(context.Context) plugin.RegistrarInfo {
	return plugin.RegistrarInfo{
		Features: plugin.RegistrarFeatures{Transfer: true, Redeem: true, ChangeContact: true, TransferOut: true,
			DNS: true, ContactVerification: true},
		MinYears: 1, MaxYears: 10,
		DefaultNameServers: mockDefaultNS,
		DocumentKinds: map[string][]string{
			plugin.ContactPersonal:   {"id_front", "id_back"},
			plugin.ContactEnterprise: {"license"},
		},
		TestSuffixes: []string{".test"},
		TestOnly:     true,
	}
}

func (m *mockRegistrar) cfg() map[string]string {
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

// guard 生产环境拒绝使用（除非显式放开）。
func (m *mockRegistrar) guard() error {
	if m.cfgOverride != nil {
		return nil
	}
	if globals.Cfg != nil && strings.EqualFold(globals.Cfg.Project.Env, "production") && !truthy(m.cfg()["allow_production"]) {
		return &plugin.RegistrarError{Code: plugin.RegErrUnsupported, Message: "测试注册商不能在生产环境使用"}
	}
	return nil
}

func (m *mockRegistrar) pollRounds() int {
	n, err := strconv.Atoi(strings.TrimSpace(m.cfg()["poll_rounds"]))
	if err != nil || n < 0 {
		return 1
	}
	if n > 20 {
		n = 20
	}
	return n
}

const mockKVKey = "registrar_mock:state"

// lock 取锁并按需从 plugin_kv 载入状态；调用方 defer m.unlock(dirty)。
func (m *mockRegistrar) lock(ctx context.Context) {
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
				m.st = st
				if m.st.Domains == nil {
					m.st.Domains = map[string]*mockDomain{}
				}
				if m.st.Tasks == nil {
					m.st.Tasks = map[string]*mockTask{}
				}
				if m.st.Idem == nil {
					m.st.Idem = map[string]string{}
				}
				if m.st.Contacts == nil {
					m.st.Contacts = map[string]*mockContact{}
				}
				if m.st.Records == nil {
					m.st.Records = map[string][]plugin.DNSRecord{}
				}
			}
		}
	}
	m.loaded = true
}

func (m *mockRegistrar) unlock(ctx context.Context, dirty bool) {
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
		hlog.CtxWarnf(ctx, "[REGISTRAR_MOCK] 保存状态失败: %v", err)
	}
}

func label(name string) string {
	if i := strings.IndexByte(name, '.'); i > 0 {
		return name[:i]
	}
	return name
}

func (m *mockRegistrar) Check(ctx context.Context, names []string) ([]plugin.DomainCheckResult, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	out := make([]plugin.DomainCheckResult, 0, len(names))
	for _, n := range names {
		r := plugin.DomainCheckResult{Name: n, Available: true}
		l := label(n)
		switch {
		case m.st.Domains[n] != nil || strings.Contains(l, "taken"):
			r.Available, r.Reason = false, "registered"
		case strings.HasPrefix(l, "premium"):
			r.Available, r.Premium, r.PremiumPrice, r.Reason = false, true, "8888.00", "premium"
		case strings.HasPrefix(l, "reserved"):
			r.Available, r.Reason = false, "reserved"
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *mockRegistrar) Prices(context.Context) ([]plugin.SuffixPrice, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	return append([]plugin.SuffixPrice(nil), mockPrices...), nil
}

func (m *mockRegistrar) SubmitContact(ctx context.Context, req plugin.ContactSubmission) (*plugin.ContactResult, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Profile.Owner) == "" {
		return nil, plugin.NewRegistrarError(plugin.RegErrInvalidContact, "持有人名称不能为空")
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	c := m.st.Contacts[req.UpstreamID]
	if c == nil {
		m.st.Seq++
		c = &mockContact{ID: fmt.Sprintf("MC%06d", m.st.Seq), Ref: req.Ref}
		m.st.Contacts[c.ID] = c
	}
	c.Type, c.Owner, c.Polls = req.Profile.Type, req.Profile.Owner, 0
	c.Reason = ""
	switch m.cfg()["realname_mode"] {
	case "auto_approve":
		c.Status = plugin.ContactStatusApproved
	case "reject":
		c.Status, c.Reason = plugin.ContactStatusRejected, "证件照片不清晰（模拟驳回）"
	default:
		c.Status = plugin.ContactStatusPending
	}
	if c.Status != plugin.ContactStatusRejected && len(req.Documents) == 0 {
		c.Status, c.Reason = plugin.ContactStatusRejected, "缺少实名证件"
	}
	return &plugin.ContactResult{UpstreamID: c.ID, Status: c.Status, Reason: c.Reason}, nil
}

func (m *mockRegistrar) QueryContact(ctx context.Context, upstreamID string) (*plugin.ContactResult, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	c := m.st.Contacts[upstreamID]
	if c == nil {
		return nil, plugin.NewRegistrarError(plugin.RegErrInvalidContact, "模板 %s 不存在", upstreamID)
	}
	if c.Status == plugin.ContactStatusPending {
		c.Polls++
		if c.Polls >= 1 {
			c.Status = plugin.ContactStatusApproved
		}
	}
	return &plugin.ContactResult{UpstreamID: c.ID, Status: c.Status, Reason: c.Reason}, nil
}

// submit 建一个任务（幂等）。insufficient_funds=submit 时当场回失败。
func (m *mockRegistrar) submit(ctx context.Context, op, key, name string, fill func(t *mockTask) (failCode, failMsg string)) (*plugin.OpHandle, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	money := op == "register" || op == "renew" || op == "transfer" || op == "redeem"
	if money && m.cfg()["insufficient_funds"] == "submit" {
		return &plugin.OpHandle{Status: plugin.OpFailed, FailCode: plugin.RegErrInsufficientFunds, Message: "上游账户余额不足（模拟）"}, nil
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	if key != "" {
		if id, ok := m.st.Idem[key]; ok {
			if t := m.st.Tasks[id]; t != nil {
				return m.view(t), nil
			}
		}
	}
	m.st.Seq++
	t := &mockTask{ID: fmt.Sprintf("MOCK-%06d", m.st.Seq), Op: op, Name: name, Created: time.Now()}
	if fill != nil {
		t.Fail, t.FailMsg = fill(t)
	}
	if t.Fail == "" && money && m.cfg()["insufficient_funds"] == "task" {
		t.Fail, t.FailMsg = plugin.RegErrInsufficientFunds, "上游账户余额不足（模拟）"
	}
	m.st.Tasks[t.ID] = t
	if key != "" {
		m.st.Idem[key] = t.ID
	}
	if m.pollRounds() == 0 {
		m.finish(t)
	}
	return m.view(t), nil
}

// finish 任务落定：成功的把效果作用到域名上。
func (m *mockRegistrar) finish(t *mockTask) {
	if t.Done {
		return
	}
	t.Done, t.Finished = true, time.Now()
	if t.Fail != "" {
		return
	}
	now := time.Now()
	d := m.st.Domains[t.Name]
	switch t.Op {
	case "register", "transfer":
		if d != nil && t.Op == "register" {
			t.Fail, t.FailMsg = plugin.RegErrDomainTaken, "域名已被注册"
			return
		}
		years := t.Years
		if years <= 0 {
			years = 1
		}
		exp := now.AddDate(years, 0, 0)
		if t.Op == "transfer" {
			exp = now.AddDate(1, 0, 0) // 转入附带续费 1 年（模拟：从今天起算）
		}
		ns := t.NS
		if len(ns) == 0 {
			ns = mockDefaultNS
		}
		m.st.Domains[t.Name] = &mockDomain{Name: t.Name, RegisteredAt: now, ExpiresAt: exp, NameServers: ns,
			Locked: true, ContactID: t.Contact, AuthCode: mockAuthCode(t.Name)}
	case "renew":
		if d == nil {
			t.Fail, t.FailMsg = plugin.RegErrNotRenewable, "域名不在本注册商"
			return
		}
		base := d.ExpiresAt
		if base.Before(now.AddDate(0, 0, -30)) {
			t.Fail, t.FailMsg = plugin.RegErrNotRenewable, "已过续费期，需要先赎回"
			return
		}
		d.ExpiresAt = base.AddDate(t.Years, 0, 0)
	case "redeem":
		if d == nil {
			t.Fail, t.FailMsg = plugin.RegErrNotRenewable, "域名不在本注册商"
			return
		}
		d.ExpiresAt = now.AddDate(1, 0, 0)
	case "nameservers":
		if d == nil {
			t.Fail, t.FailMsg = plugin.RegErrUpstream, "域名不在本注册商"
			return
		}
		d.NameServers = t.NS
		if len(d.NameServers) == 0 {
			d.NameServers = mockDefaultNS
		}
	case "change_contact":
		if d == nil {
			t.Fail, t.FailMsg = plugin.RegErrUpstream, "域名不在本注册商"
			return
		}
		d.ContactID = t.Contact
	}
}

func (m *mockRegistrar) view(t *mockTask) *plugin.OpHandle {
	h := &plugin.OpHandle{TaskID: t.ID, Status: plugin.OpPending}
	if !t.Done {
		return h
	}
	if t.Fail != "" {
		h.Status, h.FailCode, h.Message = plugin.OpFailed, t.Fail, t.FailMsg
		return h
	}
	h.Status = plugin.OpSuccess
	if d := m.st.Domains[t.Name]; d != nil {
		h.Domain = m.info(d)
	}
	return h
}

func (m *mockRegistrar) info(d *mockDomain) *plugin.DomainInfo {
	locked := d.Locked
	now := time.Now()
	st := "ok"
	redemption := false
	switch {
	case now.After(d.ExpiresAt.AddDate(0, 0, 60)):
		st = "deleted"
	case now.After(d.ExpiresAt.AddDate(0, 0, 30)):
		st, redemption = "redemptionPeriod", true
	case now.After(d.ExpiresAt):
		st = "autoRenewPeriod"
	}
	return &plugin.DomainInfo{Name: d.Name, Status: st, RegisteredAt: d.RegisteredAt, ExpiresAt: d.ExpiresAt,
		NameServers: append([]string(nil), d.NameServers...), Locked: &locked, Redemption: redemption}
}

func mockAuthCode(name string) string {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h = (h ^ uint32(name[i])) * 16777619
	}
	return fmt.Sprintf("Mk%08X", h)
}

func (m *mockRegistrar) Register(ctx context.Context, req plugin.RegisterRequest) (*plugin.OpHandle, error) {
	if req.ContactID == "" {
		return nil, plugin.NewRegistrarError(plugin.RegErrInvalidContact, "缺少持有人模板")
	}
	return m.submit(ctx, "register", req.IdempotencyKey, req.Name, func(t *mockTask) (string, string) {
		t.Years, t.Contact, t.NS = req.Years, req.ContactID, req.NameServers
		if c := m.st.Contacts[req.ContactID]; c == nil || c.Status != plugin.ContactStatusApproved {
			return plugin.RegErrInvalidContact, "持有人模板未通过实名审核"
		}
		l := label(req.Name)
		if strings.HasPrefix(l, "fail") {
			return plugin.RegErrDomainTaken, "上游拒绝注册（模拟）"
		}
		if strings.Contains(l, "taken") || m.st.Domains[req.Name] != nil {
			return plugin.RegErrDomainTaken, "域名已被注册"
		}
		return "", ""
	})
}

func (m *mockRegistrar) Renew(ctx context.Context, req plugin.RenewRequest) (*plugin.OpHandle, error) {
	return m.submit(ctx, "renew", req.IdempotencyKey, req.Name, func(t *mockTask) (string, string) {
		t.Years = req.Years
		if t.Years <= 0 {
			t.Years = 1
		}
		return "", ""
	})
}

func (m *mockRegistrar) TransferIn(ctx context.Context, req plugin.TransferRequest) (*plugin.OpHandle, error) {
	return m.submit(ctx, "transfer", req.IdempotencyKey, req.Name, func(t *mockTask) (string, string) {
		t.Years, t.Contact = 1, req.ContactID
		switch strings.ToLower(strings.TrimSpace(req.AuthCode)) {
		case "", "bad", "wrong":
			return plugin.RegErrInvalidAuthCode, "转移码错误（模拟）"
		}
		if m.st.Domains[req.Name] != nil {
			return plugin.RegErrDomainTaken, "域名已在本注册商"
		}
		return "", ""
	})
}

func (m *mockRegistrar) Redeem(ctx context.Context, req plugin.RedeemRequest) (*plugin.OpHandle, error) {
	return m.submit(ctx, "redeem", req.IdempotencyKey, req.Name, nil)
}

func (m *mockRegistrar) SetNameServers(ctx context.Context, req plugin.NameServerRequest) (*plugin.OpHandle, error) {
	return m.submit(ctx, "nameservers", req.IdempotencyKey, req.Name, func(t *mockTask) (string, string) {
		t.NS = req.NameServers
		return "", ""
	})
}

func (m *mockRegistrar) ChangeContact(ctx context.Context, req plugin.ChangeContactRequest) (*plugin.OpHandle, error) {
	return m.submit(ctx, "change_contact", req.IdempotencyKey, req.Name, func(t *mockTask) (string, string) {
		t.Contact = req.ContactID
		if c := m.st.Contacts[req.ContactID]; c == nil || c.Status != plugin.ContactStatusApproved {
			return plugin.RegErrInvalidContact, "新持有人模板未通过实名审核"
		}
		return "", ""
	})
}

func (m *mockRegistrar) QueryTask(ctx context.Context, q plugin.TaskQuery) (*plugin.OpHandle, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	t := m.st.Tasks[q.TaskID]
	if t == nil {
		return nil, plugin.NewRegistrarError(plugin.RegErrUpstream, "任务 %s 不存在", q.TaskID)
	}
	if !t.Done {
		t.Polls++
		if t.Polls >= m.pollRounds() {
			m.finish(t)
		}
	}
	return m.view(t), nil
}

func (m *mockRegistrar) domain(name string) (*mockDomain, error) {
	d := m.st.Domains[name]
	if d == nil {
		return nil, plugin.NewRegistrarError(plugin.RegErrUpstream, "域名 %s 不在本注册商", name)
	}
	return d, nil
}

func (m *mockRegistrar) Describe(ctx context.Context, name string) (*plugin.DomainInfo, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	d, err := m.domain(name)
	if err != nil {
		return nil, err
	}
	return m.info(d), nil
}

func (m *mockRegistrar) AuthCode(ctx context.Context, name string) (string, error) {
	if err := m.guard(); err != nil {
		return "", err
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	d, err := m.domain(name)
	if err != nil {
		return "", err
	}
	if d.Locked {
		return "", plugin.NewRegistrarError(plugin.RegErrUpstream, "域名处于锁定状态，先解锁再获取转移码")
	}
	return d.AuthCode, nil
}

func (m *mockRegistrar) SetTransferLock(ctx context.Context, name string, locked bool) error {
	if err := m.guard(); err != nil {
		return err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	d, err := m.domain(name)
	if err != nil {
		return err
	}
	d.Locked = locked
	return nil
}

func (m *mockRegistrar) ListRecords(ctx context.Context, name string) ([]plugin.DNSRecord, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, false)
	if _, err := m.domain(name); err != nil {
		return nil, err
	}
	return append([]plugin.DNSRecord{}, m.st.Records[name]...), nil
}

func (m *mockRegistrar) AddRecord(ctx context.Context, name string, rec plugin.DNSRecord) (*plugin.DNSRecord, error) {
	if err := m.guard(); err != nil {
		return nil, err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	if _, err := m.domain(name); err != nil {
		return nil, err
	}
	for _, r := range m.st.Records[name] {
		if r.Host == rec.Host && r.Type == rec.Type && r.Value == rec.Value {
			return nil, plugin.NewRegistrarError(plugin.RegErrUpstream, "同样的记录已存在")
		}
	}
	m.st.Seq++
	rec.ID = "R" + strconv.FormatInt(m.st.Seq, 10)
	if rec.TTL <= 0 {
		rec.TTL = 600
	}
	m.st.Records[name] = append(m.st.Records[name], rec)
	return &rec, nil
}

func (m *mockRegistrar) UpdateRecord(ctx context.Context, name string, rec plugin.DNSRecord) error {
	if err := m.guard(); err != nil {
		return err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	list := m.st.Records[name]
	for i := range list {
		if list[i].ID == rec.ID {
			if rec.TTL <= 0 {
				rec.TTL = list[i].TTL
			}
			list[i] = rec
			return nil
		}
	}
	return errors.New("记录不存在")
}

func (m *mockRegistrar) DeleteRecord(ctx context.Context, name, recordID string) error {
	if err := m.guard(); err != nil {
		return err
	}
	m.lock(ctx)
	defer m.unlock(ctx, true)
	list := m.st.Records[name]
	for i := range list {
		if list[i].ID == recordID {
			m.st.Records[name] = append(list[:i], list[i+1:]...)
			return nil
		}
	}
	return errors.New("记录不存在")
}
