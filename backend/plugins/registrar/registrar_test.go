package registrar

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"
)

func approvedContact(t *testing.T, m plugin.RegistrarPlugin) string {
	t.Helper()
	res, err := m.SubmitContact(context.Background(), plugin.ContactSubmission{Ref: "C1",
		Profile:   plugin.ContactProfile{Type: plugin.ContactPersonal, Owner: "张三"},
		Documents: []plugin.ContactDocument{{Kind: "id_front", Data: []byte("x")}, {Kind: "id_back", Data: []byte("y")}}})
	if err != nil || res.UpstreamID == "" {
		t.Fatalf("submit contact: %v %+v", err, res)
	}
	return res.UpstreamID
}

func TestMock_CheckRules(t *testing.T) {
	m := NewMock(nil)
	res, err := m.Check(context.Background(), []string{"example.com", "taken.com", "premiumx.com", "reservedx.com"})
	if err != nil || len(res) != 4 {
		t.Fatalf("check: %v %v", res, err)
	}
	if !res[0].Available || res[1].Available || !res[2].Premium || res[3].Reason != "reserved" {
		t.Fatalf("规则不对: %+v", res)
	}
}

func TestMock_ContactRealNameFlow(t *testing.T) {
	ctx := context.Background()
	m := NewMock(map[string]string{"realname_mode": "after_poll"})
	res, _ := m.SubmitContact(ctx, plugin.ContactSubmission{Profile: plugin.ContactProfile{Type: "personal", Owner: "张三"},
		Documents: []plugin.ContactDocument{{Kind: "id_front", Data: []byte("x")}}})
	if res.Status != plugin.ContactStatusPending {
		t.Fatalf("提交后应审核中: %+v", res)
	}
	q, _ := m.QueryContact(ctx, res.UpstreamID)
	if q.Status != plugin.ContactStatusApproved {
		t.Fatalf("查询一次后应通过: %+v", q)
	}
	rj := NewMock(map[string]string{"realname_mode": "reject"})
	r2, _ := rj.SubmitContact(ctx, plugin.ContactSubmission{Profile: plugin.ContactProfile{Type: "personal", Owner: "李四"}})
	if r2.Status != plugin.ContactStatusRejected || r2.Reason == "" {
		t.Fatalf("reject 模式应驳回: %+v", r2)
	}
}

func TestMock_RegisterPollRenewTransfer(t *testing.T) {
	ctx := context.Background()
	m := NewMock(map[string]string{"realname_mode": "auto_approve", "poll_rounds": "2"})
	cid := approvedContact(t, m)
	h, err := m.Register(ctx, plugin.RegisterRequest{Name: "example.com", Years: 2, ContactID: cid, IdempotencyKey: "k1"})
	if err != nil || h.Status != plugin.OpPending || h.TaskID == "" {
		t.Fatalf("注册应返回处理中: %+v %v", h, err)
	}
	// 同一幂等键重复提交拿到同一个任务
	h2, _ := m.Register(ctx, plugin.RegisterRequest{Name: "example.com", Years: 2, ContactID: cid, IdempotencyKey: "k1"})
	if h2.TaskID != h.TaskID {
		t.Fatalf("幂等键失效: %s vs %s", h.TaskID, h2.TaskID)
	}
	q1, _ := m.QueryTask(ctx, plugin.TaskQuery{TaskID: h.TaskID})
	if q1.Status != plugin.OpPending {
		t.Fatalf("第 1 次轮询还在处理: %+v", q1)
	}
	q2, _ := m.QueryTask(ctx, plugin.TaskQuery{TaskID: h.TaskID})
	if q2.Status != plugin.OpSuccess || q2.Domain == nil || q2.Domain.ExpiresAt.IsZero() {
		t.Fatalf("第 2 次轮询应成功并带到期时间: %+v", q2)
	}
	exp := q2.Domain.ExpiresAt
	// 注册过的再查就是已注册
	if res, _ := m.Check(ctx, []string{"example.com"}); res[0].Available {
		t.Fatal("注册成功后应显示已注册")
	}
	// 续费
	rh, _ := m.Renew(ctx, plugin.RenewRequest{Name: "example.com", Years: 1, IdempotencyKey: "r1"})
	_, _ = m.QueryTask(ctx, plugin.TaskQuery{TaskID: rh.TaskID})
	rq, _ := m.QueryTask(ctx, plugin.TaskQuery{TaskID: rh.TaskID})
	if rq.Status != plugin.OpSuccess || !rq.Domain.ExpiresAt.After(exp) {
		t.Fatalf("续费后到期时间应延后: %+v", rq)
	}
	// 转入：转移码 bad 失败
	tp := m.(plugin.RegistrarTransfer)
	th, _ := tp.TransferIn(ctx, plugin.TransferRequest{Name: "other.com", AuthCode: "bad", ContactID: cid, IdempotencyKey: "t1"})
	_, _ = m.QueryTask(ctx, plugin.TaskQuery{TaskID: th.TaskID})
	tq, _ := m.QueryTask(ctx, plugin.TaskQuery{TaskID: th.TaskID})
	if tq.Status != plugin.OpFailed || tq.FailCode != plugin.RegErrInvalidAuthCode {
		t.Fatalf("错误转移码应失败: %+v", tq)
	}
	// fail 开头的注册最终失败
	fh, _ := m.Register(ctx, plugin.RegisterRequest{Name: "failone.com", Years: 1, ContactID: cid, IdempotencyKey: "f1"})
	_, _ = m.QueryTask(ctx, plugin.TaskQuery{TaskID: fh.TaskID})
	fq, _ := m.QueryTask(ctx, plugin.TaskQuery{TaskID: fh.TaskID})
	if fq.Status != plugin.OpFailed || fq.FailCode != plugin.RegErrDomainTaken {
		t.Fatalf("fail 开头应失败: %+v", fq)
	}
}

func TestMock_InsufficientFunds(t *testing.T) {
	ctx := context.Background()
	cfg := map[string]string{"realname_mode": "auto_approve", "poll_rounds": "0", "insufficient_funds": "submit"}
	m := NewMock(cfg)
	cid := approvedContact(t, m)
	h, err := m.Register(ctx, plugin.RegisterRequest{Name: "money.com", Years: 1, ContactID: cid, IdempotencyKey: "m1"})
	if err != nil || h.Status != plugin.OpFailed || h.FailCode != plugin.RegErrInsufficientFunds {
		t.Fatalf("提交时应报上游余额不足: %+v %v", h, err)
	}
	cfg["insufficient_funds"] = "task"
	h, _ = m.Register(ctx, plugin.RegisterRequest{Name: "money.com", Years: 1, ContactID: cid, IdempotencyKey: "m2"})
	if h.Status != plugin.OpFailed || h.FailCode != plugin.RegErrInsufficientFunds {
		t.Fatalf("任务执行时应报上游余额不足: %+v", h)
	}
	cfg["insufficient_funds"] = "off"
	h, _ = m.Register(ctx, plugin.RegisterRequest{Name: "money.com", Years: 1, ContactID: cid, IdempotencyKey: "m3"})
	if h.Status != plugin.OpSuccess {
		t.Fatalf("关掉后应成功: %+v", h)
	}
}

func TestMock_DNSAndTransferOut(t *testing.T) {
	ctx := context.Background()
	m := NewMock(map[string]string{"realname_mode": "auto_approve", "poll_rounds": "0"})
	cid := approvedContact(t, m)
	if h, _ := m.Register(ctx, plugin.RegisterRequest{Name: "dns.com", Years: 1, ContactID: cid}); h.Status != plugin.OpSuccess {
		t.Fatalf("register: %+v", h)
	}
	d := m.(plugin.RegistrarDNS)
	rec, err := d.AddRecord(ctx, "dns.com", plugin.DNSRecord{Host: "www", Type: "A", Value: "198.51.100.10"})
	if err != nil || rec.ID == "" {
		t.Fatalf("add record: %v", err)
	}
	rec.Value = "198.51.100.11"
	if err := d.UpdateRecord(ctx, "dns.com", *rec); err != nil {
		t.Fatal(err)
	}
	list, _ := d.ListRecords(ctx, "dns.com")
	if len(list) != 1 || list[0].Value != "198.51.100.11" {
		t.Fatalf("list: %+v", list)
	}
	if err := d.DeleteRecord(ctx, "dns.com", rec.ID); err != nil {
		t.Fatal(err)
	}
	to := m.(plugin.RegistrarTransferOut)
	if _, err := to.AuthCode(ctx, "dns.com"); err == nil {
		t.Fatal("锁定状态下不应给转移码")
	}
	_ = to.SetTransferLock(ctx, "dns.com", false)
	if code, err := to.AuthCode(ctx, "dns.com"); err != nil || code == "" {
		t.Fatalf("解锁后应能取转移码: %v", err)
	}
}

// fakeCaller 记录外部插件适配器发出的请求，按路径回固定的 data。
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
	mf := &extplugin.Manifest{Contract: 1, Name: "reg_ext", Type: plugin.TypeRegistrar, Title: "外部注册商", Version: "1.0.0",
		Capabilities: []string{CapTransfer, CapDNS, CapContactVerification}}
	if err := mf.Validate(); err != nil {
		t.Fatalf("注册商类型应能通过清单校验: %v", err)
	}
	f := &fakeCaller{resp: map[string]string{
		"/registrar/v1/register":       `{"task_id":"T1","status":"pending"}`,
		"/registrar/v1/task":           `{"status":"success","domain":{"name":"example.com","expires_at":"2027-11-27T00:00:00+08:00"}}`,
		"/registrar/v1/check":          `{"results":[{"name":"example.com","available":true}]}`,
		"/registrar/v1/contact/submit": `{"upstream_id":"U9","status":"pending"}`,
	}}
	reg := &externalRegistrar{mf: mf, call: f.call}
	info := reg.RegistrarInfo(ctx)
	if !info.Features.Transfer || !info.Features.DNS || info.Features.Redeem || !info.SendsDocumentsOffsite {
		t.Fatalf("能力应来自 capabilities，且外部插件恒标证件外发: %+v", info)
	}
	h, err := reg.Register(ctx, plugin.RegisterRequest{Name: "example.com", Years: 1, ContactID: "U9", IdempotencyKey: "DT1-1"})
	if err != nil || h.Status != plugin.OpPending || h.TaskID != "T1" || f.args["idempotency_key"] != "DT1-1" {
		t.Fatalf("register: %+v %v %v", h, err, f.args)
	}
	q, err := reg.QueryTask(ctx, plugin.TaskQuery{TaskID: "T1", Op: "register", Name: "example.com"})
	if err != nil || q.Status != plugin.OpSuccess || q.TaskID != "T1" || q.Domain == nil || q.Domain.ExpiresAt.Year() != 2027 {
		t.Fatalf("task: %+v %v", q, err)
	}
	if _, err := reg.Redeem(ctx, plugin.RedeemRequest{Name: "example.com"}); !errors.Is(err, plugin.ErrRegistrarUnsupported) {
		t.Fatalf("没声明 redeem 能力不应调用: %v", err)
	}
	res, err := reg.SubmitContact(ctx, plugin.ContactSubmission{Profile: plugin.ContactProfile{Owner: "张三"},
		Documents: []plugin.ContactDocument{{Kind: "id_front", Data: []byte{1, 2, 3}}}})
	if err != nil || res.UpstreamID != "U9" {
		t.Fatalf("contact: %+v %v", res, err)
	}
	docs, _ := f.args["documents"].([]any)
	if len(docs) != 1 || docs[0].(map[string]any)["data_base64"] != "AQID" {
		t.Fatalf("证件应以 base64 下发: %v", f.args["documents"])
	}
	// pending 却没有 task_id：拒绝（没法轮询）
	f.resp["/registrar/v1/renew"] = `{"status":"pending"}`
	if _, err := reg.Renew(ctx, plugin.RenewRequest{Name: "example.com", Years: 1}); err == nil {
		t.Fatal("pending 无 task_id 应报错")
	}
	// 非法状态
	f.resp["/registrar/v1/nameservers"] = `{"status":"done"}`
	if _, err := reg.SetNameServers(ctx, plugin.NameServerRequest{Name: "example.com"}); err == nil {
		t.Fatal("不认识的状态应报错")
	}
	want := []string{"/registrar/v1/register", "/registrar/v1/task", "/registrar/v1/contact/submit", "/registrar/v1/renew", "/registrar/v1/nameservers"}
	if len(f.calls) != len(want) {
		t.Fatalf("calls: %v", f.calls)
	}
}

func TestExternalAdapter_FactoryRegistered(t *testing.T) {
	mf := &extplugin.Manifest{Contract: 1, Name: "reg_ext2", Type: plugin.TypeRegistrar, Title: "x", Version: "1"}
	p, err := extplugin.New(mf, &extplugin.Client{BaseURL: "https://plugin.example.com", Secret: "0123456789abcdef"}, nil)
	if err != nil {
		t.Fatalf("extplugin 应能构造注册商适配器: %v", err)
	}
	if _, ok := p.(plugin.RegistrarPlugin); !ok {
		t.Fatal("适配器应实现 RegistrarPlugin")
	}
	if e, ok := p.(plugin.External); !ok || !e.ExternalPlugin() {
		t.Fatal("适配器应标记为外部插件")
	}
}
