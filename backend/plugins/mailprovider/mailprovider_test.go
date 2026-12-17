package mailprovider

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"
)

func TestMock_CreatePollAndChanges(t *testing.T) {
	ctx := context.Background()
	m := NewMock(map[string]string{"poll_rounds": "2"})
	if c, _ := m.CheckDomain(ctx, "taken.example.com"); c.Available {
		t.Fatal("taken 开头的域名不能开通")
	}
	h, err := m.Create(ctx, plugin.MailCreateRequest{Domain: "example.com", Edition: "standard", Users: 5, Years: 1,
		AdminPassword: "Abcd1234", IdempotencyKey: "k1"})
	if err != nil || h.Status != plugin.OpPending || h.TaskID == "" {
		t.Fatalf("开通应返回处理中: %+v %v", h, err)
	}
	if h2, _ := m.Create(ctx, plugin.MailCreateRequest{Domain: "example.com", Edition: "standard", Users: 5, Years: 1,
		AdminPassword: "Abcd1234", IdempotencyKey: "k1"}); h2.TaskID != h.TaskID {
		t.Fatal("同一幂等键应拿到同一个任务")
	}
	q, _ := m.QueryTask(ctx, plugin.MailTaskQuery{TaskID: h.TaskID})
	if q.Status != plugin.OpPending {
		t.Fatalf("第 1 次轮询还在处理: %+v", q)
	}
	q, _ = m.QueryTask(ctx, plugin.MailTaskQuery{TaskID: h.TaskID})
	if q.Status != plugin.OpSuccess || q.Mailbox == nil || q.Mailbox.ExpiresAt.IsZero() || q.Mailbox.WebmailURL == "" {
		t.Fatalf("第 2 次轮询应成功并带邮箱信息: %+v", q)
	}
	ref := plugin.MailRef{Domain: "example.com"}
	if err := m.ResetAdminPassword(ctx, plugin.MailPasswordRequest{MailRef: ref, Password: "short"}); err == nil {
		t.Fatal("短密码应拒绝")
	}
	up := m.(plugin.MailEditionUpgrader)
	h, _ = up.UpgradeEdition(ctx, plugin.MailUpgradeRequest{MailRef: ref, FromEdition: "standard", ToEdition: "foreign_trade", IdempotencyKey: "k2"})
	for i := 0; i < 3 && h.Status == plugin.OpPending; i++ {
		h, _ = m.QueryTask(ctx, plugin.MailTaskQuery{TaskID: h.TaskID})
	}
	if h.Status != plugin.OpFailed || h.FailCode != plugin.MailErrInvalidRequest {
		t.Fatalf("标准版不能升外贸版: %+v", h)
	}
	recs, _ := m.DNSRecords(ctx, ref)
	if len(recs) < 4 || recs[0].Type != "MX" || recs[0].Purpose != "mx" {
		t.Fatalf("解析记录: %+v", recs)
	}
	if !m.MailInfo(ctx).TestOnly || !plugin.MailSupports(ctx, m, "change_domain") {
		t.Fatal("mock 是测试插件、支持换绑")
	}
}

func TestMock_InsufficientFunds(t *testing.T) {
	m := NewMock(map[string]string{"insufficient_funds": "submit"})
	h, err := m.Create(context.Background(), plugin.MailCreateRequest{Domain: "example.com", Edition: "standard", Users: 5, Years: 1,
		AdminPassword: "Abcd1234", IdempotencyKey: "k1"})
	if err != nil || h.Status != plugin.OpFailed || h.FailCode != plugin.MailErrInsufficientFunds {
		t.Fatalf("提交时报余额不足: %+v %v", h, err)
	}
}

type fakeCaller struct {
	calls []string
	args  map[string]any
	resp  map[string]string
	err   error
}

func (f *fakeCaller) call(_ context.Context, path string, args any, out any) error {
	f.calls = append(f.calls, path)
	raw, _ := json.Marshal(args)
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	f.args = m
	if f.err != nil {
		return f.err
	}
	if out != nil && f.resp[path] != "" {
		return json.Unmarshal([]byte(f.resp[path]), out)
	}
	return nil
}

func TestExternalAdapter_VerbsAndParsing(t *testing.T) {
	ctx := context.Background()
	mf := &extplugin.Manifest{Contract: 1, Name: "mail_ext", Type: plugin.TypeMailProvider, Title: "外部邮箱服务商", Version: "1.0.0",
		Capabilities: []string{CapUpgradeEdition}}
	if err := mf.Validate(); err != nil {
		t.Fatalf("邮箱服务商类型应能通过清单校验: %v", err)
	}
	f := &fakeCaller{resp: map[string]string{
		"/mail/v1/info": `{"editions":[{"code":"standard","title":"标准版","upgrade_to":["pro"]},{"code":"pro","title":"Pro"}],
			"min_users":5,"max_years":3,"password_rule":"8–32 位"}`,
		"/mail/v1/create": `{"task_id":"T1","status":"pending"}`,
		"/mail/v1/task": `{"status":"success","mailbox":{"upstream_id":"MB1","domain":"example.com","users":5,
			"expires_at":"2027-11-27T00:00:00+08:00","webmail_url":"https://mail.example.com","admin_account":"admin@example.com"}}`,
		"/mail/v1/dns-records": `{"records":[{"host":"@","type":"MX","value":"mx.example.net","priority":10,"purpose":"mx"}]}`,
		"/mail/v1/prices":      `{"prices":[{"edition":"standard","first_year":"99.00","renew":"120.00"}]}`,
	}}
	p := &externalProvider{mf: mf, call: f.call}
	info := p.MailInfo(ctx)
	if !info.Features.UpgradeEdition || info.Features.ChangeDomain || len(info.Editions) != 2 || info.MinUsers != 5 || info.MaxYears != 3 {
		t.Fatalf("能力来自 capabilities、版本来自 /info: %+v", info)
	}
	h, err := p.Create(ctx, plugin.MailCreateRequest{Domain: "example.com", Edition: "standard", Users: 5, Years: 1,
		AdminPassword: "Abcd1234", IdempotencyKey: "MT1-1"})
	if err != nil || h.Status != plugin.OpPending || h.TaskID != "T1" || f.args["idempotency_key"] != "MT1-1" || f.args["admin_password"] != "Abcd1234" {
		t.Fatalf("create: %+v %v %v", h, err, f.args)
	}
	q, err := p.QueryTask(ctx, plugin.MailTaskQuery{TaskID: "T1", Op: "create", MailRef: plugin.MailRef{Domain: "example.com"}})
	if err != nil || q.Status != plugin.OpSuccess || q.TaskID != "T1" || q.Mailbox == nil || q.Mailbox.ExpiresAt.Year() != 2027 ||
		q.Mailbox.UpstreamID != "MB1" || f.args["domain"] != "example.com" {
		t.Fatalf("task: %+v %v", q, err)
	}
	if _, err := p.ChangeDomain(ctx, plugin.MailChangeDomainRequest{NewDomain: "example.net"}); !errors.Is(err, plugin.ErrMailUnsupported) {
		t.Fatalf("没声明 change_domain 不应调用: %v", err)
	}
	recs, err := p.DNSRecords(ctx, plugin.MailRef{Domain: "example.com"})
	if err != nil || len(recs) != 1 || recs[0].Priority != 10 || recs[0].Purpose != "mx" {
		t.Fatalf("dns: %+v %v", recs, err)
	}
	pr, err := p.Prices(ctx)
	if err != nil || len(pr) != 1 || pr[0].FirstYear != "99.00" {
		t.Fatalf("prices: %+v %v", pr, err)
	}
	f.resp["/mail/v1/renew"] = `{"status":"pending"}`
	if _, err := p.Renew(ctx, plugin.MailRenewRequest{MailRef: plugin.MailRef{Domain: "example.com"}, Years: 1}); err == nil {
		t.Fatal("pending 无 task_id 应报错")
	}
	f.resp["/mail/v1/users"] = `{"status":"ok"}`
	if _, err := p.SetUsers(ctx, plugin.MailUsersRequest{MailRef: plugin.MailRef{Domain: "example.com"}, Users: 8}); err == nil {
		t.Fatal("不认识的状态应报错")
	}
}

func TestExternalAdapter_FactoryRegistered(t *testing.T) {
	mf := &extplugin.Manifest{Contract: 1, Name: "mail_ext2", Type: plugin.TypeMailProvider, Title: "x", Version: "1"}
	p, err := extplugin.New(mf, &extplugin.Client{BaseURL: "https://plugin.example.com", Secret: "0123456789abcdef"}, nil)
	if err != nil {
		t.Fatalf("extplugin 应能构造邮箱服务商适配器: %v", err)
	}
	if _, ok := p.(plugin.MailProviderPlugin); !ok {
		t.Fatal("适配器应实现 MailProviderPlugin")
	}
	if e, ok := p.(plugin.External); !ok || !e.ExternalPlugin() {
		t.Fatal("适配器应标记为外部插件")
	}
}
