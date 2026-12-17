package license

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// 2.6.3.0 起只有一种口径（接口约定第 1、2、4、5 节）：哪一类授权都收；
// 任何状态都不让别的功能受限；回连报 oss、一律带域名；service 只用来显示。

type ossKit struct {
	pub  string
	priv ed25519.PrivateKey
}

func newOSSKit(t *testing.T) ossKit {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return ossKit{pub: base64.StdEncoding.EncodeToString(pub), priv: priv}
}

func (k ossKit) token(t *testing.T, p licensecore.Payload) string {
	t.Helper()
	if p.Product == "" {
		p.Product = "smart"
	}
	if p.Iat == 0 {
		p.Iat = time.Now().Add(-time.Hour).Unix()
	}
	tok, err := licensecore.Sign(p, k.priv)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func (k ossKit) manager(t *testing.T, domain, statePath string) *Manager {
	t.Helper()
	if statePath == "" {
		statePath = t.TempDir() + "/license.json"
	}
	m, err := New(Options{Product: "smart", PublicKey: k.pub, ServerURL: "https://auth.example.com",
		Domain: domain, Version: "2.6.3.0", StatePath: statePath})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fakeServer 替换回连用的 HTTP 客户端（本机回环在 CI 里不一定连得上，不起真端口）。
type fakeServer struct {
	body map[string]string
	resp string
}

func (f *fakeServer) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &f.body)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f.resp)),
		Header: http.Header{"Content-Type": {"application/json"}}, Request: r}, nil
}

// 哪一类授权都收：证书的 edition 只是标签，不拿它做任何判断。
func TestAnyLicenseKindAccepted(t *testing.T) {
	k := newOSSKit(t)
	for _, ed := range []string{"community", "free", "standard", "enterprise", "custom", "pro", ""} {
		m := k.manager(t, "cloud.example.com", "")
		tok := k.token(t, licensecore.Payload{Jti: "id-" + ed, Edition: ed,
			Domain: "cloud.example.com", Features: []string{"wechat"}})
		if err := m.ImportToken(tok); err != nil {
			t.Fatalf("edition=%q 的证书应能导入: %v", ed, err)
		}
		st := m.Status()
		if st.State != StateActive || st.Edition != ed || st.BuildEdition != "oss" {
			t.Fatalf("edition=%q: %+v", ed, st)
		}
		SetGlobal(m)
		if !Entitled("wechat") || Entitled("usdt") {
			t.Fatalf("edition=%q: 收费插件应只按证书 features 解锁", ed)
		}
		SetGlobal(nil)
	}
}

// 没激活、被吊销、域名不符：都不是「只读」，只说在线更新和收费插件。
func TestNoStateRestrictsCore(t *testing.T) {
	k := newOSSKit(t)
	m := k.manager(t, "cloud.example.com", "")

	if st := m.Status(); st.State != StateUnlicensed || !strings.Contains(st.Message, "不激活也能使用全部功能") {
		t.Fatalf("未激活: %+v", st)
	}

	tok := k.token(t, licensecore.Payload{Jti: "c1", Edition: "community",
		Domain: "cloud.example.com", Features: []string{"wechat"}})
	if err := m.ImportToken(tok); err != nil {
		t.Fatal(err)
	}
	if m.UpdateLicenseID() != "c1" {
		t.Fatalf("更新检查应带授权码 c1，实际 %q", m.UpdateLicenseID())
	}

	check := func(name string) {
		t.Helper()
		st := m.Status()
		if st.State != StateUnavailable {
			t.Fatalf("%s：应为 unavailable，实际 %+v", name, st)
		}
		if strings.Contains(st.Message, "只读") || strings.Contains(st.Message, "无法下单") {
			t.Fatalf("%s：文案不该再提只读 / 无法下单：%s", name, st.Message)
		}
		if !strings.Contains(st.Message, "在线更新已关闭") || !strings.Contains(st.Message, "收费插件已停用") ||
			!strings.Contains(st.Message, "其它功能照常使用") {
			t.Fatalf("%s：文案要写清实际后果：%s", name, st.Message)
		}
		if st.GraceUntil != 0 || st.DaysLeft != 0 {
			t.Fatalf("%s：授权不可用时不该带宽限倒计时：%+v", name, st)
		}
		// 授权码照样带给更新检查，由服务端说为什么不给
		if m.UpdateLicenseID() != "c1" {
			t.Fatalf("%s：更新检查仍应带上授权码", name)
		}
	}

	m.mu.Lock()
	m.revoked, m.lastError = true, "该授权已被吊销"
	m.mu.Unlock()
	check("吊销")

	m.mu.Lock()
	m.revoked, m.lastError = false, ""
	m.domain = "other.example.com"
	m.mu.Unlock()
	check("域名不符")

	m.mu.Lock()
	m.domain = "cloud.example.com"
	m.payload.Exp = time.Now().Add(-time.Hour).Unix()
	m.mu.Unlock()
	check("证书过期")
}

// 宽限中的提示要写明哪天会停。
func TestGraceMessageNamesTheDay(t *testing.T) {
	now := time.Now()
	last := now.Add(-10 * 24 * time.Hour)
	st := evaluate(&licensecore.Payload{Jti: "x", Exp: now.Add(4 * 24 * time.Hour).Unix()}, last.Unix(), now, "")
	if st.State != StateGrace {
		t.Fatalf("应为宽限中: %+v", st)
	}
	day := last.Add(GraceDuration).Format("2006-01-02")
	if !strings.Contains(st.Message, day) || !strings.Contains(st.Message, "收费插件停用") {
		t.Fatalf("宽限提示应写明 %s 起收费插件停用：%s", day, st.Message)
	}
}

func TestActivationReportsOSSAndNeedsDomain(t *testing.T) {
	k := newOSSKit(t)
	m := k.manager(t, "", "")
	fs := &fakeServer{resp: `{"ok":false,"message":"x"}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "abc"); err == nil || !strings.Contains(err.Error(), "APP_LICENSE_DOMAIN") {
		t.Fatalf("没配域名应在本地就拦下并说清楚: %v", err)
	}
	if fs.body != nil {
		t.Fatal("没配域名不该发出激活请求")
	}

	m = k.manager(t, "cloud.example.com", "")
	tok := k.token(t, licensecore.Payload{Jti: "abc", Edition: "community", Domain: "cloud.example.com"})
	fs = &fakeServer{resp: `{"ok":true,"token":"` + tok + `"}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "abc"); err != nil {
		t.Fatalf("激活: %v", err)
	}
	if fs.body["edition"] != "oss" || fs.body["domain"] != "cloud.example.com" {
		t.Fatalf("激活应上报 edition=oss 与域名: %v", fs.body)
	}
	st := m.Status()
	if st.State != StateActive || st.BuildEdition != "oss" {
		t.Fatalf("激活后: %+v", st)
	}
	if st.Service != nil {
		t.Fatalf("老授权服务器不带 service 时应为空: %+v", st.Service)
	}
}

// service 对象：读进来、落盘、重启还在；只用来显示，不影响任何判断。
func TestServiceObjectIsDisplayOnly(t *testing.T) {
	k := newOSSKit(t)
	path := t.TempDir() + "/license.json"
	m := k.manager(t, "cloud.example.com", path)
	tok := k.token(t, licensecore.Payload{Jti: "s1", Edition: "standard", Domain: "cloud.example.com",
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix(), Features: []string{"wechat"}})
	svc := `{"tier":"community","tier_name":"社区版","license_service":"expired","until":1798675200,` +
		`"sites_max":0,"sites_used":1,"can_update":false,"can_buy_plugin":false,"official_discount_bp":10000,` +
		`"renew_url":"https://auth.example.com/account/service","future_field":1}`
	fs := &fakeServer{resp: `{"ok":true,"token":"` + tok + `","service":` + svc + `}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	st := m.Status()
	if st.Service == nil || st.Service.LicenseService != "expired" || st.Service.Until != 1798675200 ||
		st.Service.CanUpdate || st.Service.RenewURL != "https://auth.example.com/account/service" ||
		st.Service.TierName != "社区版" || st.Service.OfficialDiscountBP != 10000 {
		t.Fatalf("service 没读对: %+v", st.Service)
	}
	// 服务到期 ≠ 证书失效：状态正常，已买的插件照用
	if st.State != StateActive {
		t.Fatalf("服务到期时授权状态仍应正常: %+v", st)
	}
	SetGlobal(m)
	defer SetGlobal(nil)
	if !Entitled("wechat") {
		t.Fatal("服务到期不该让已买的收费插件停用")
	}

	// 重启后还在
	m2 := k.manager(t, "cloud.example.com", path)
	if s := m2.Status().Service; s == nil || s.LicenseService != "expired" {
		t.Fatalf("service 应落盘: %+v", s)
	}

	// 下一次回连服务端没给 service（老授权服务器）：清掉，不留旧值
	fs.resp = `{"ok":true,"token":"` + tok + `"}`
	if err := m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.Status().Service != nil {
		t.Fatal("服务端不再给 service 时应清空")
	}
}

func TestParseServiceRejectsBadLinks(t *testing.T) {
	for _, raw := range []string{``, `null`, `[]`, `"x"`, `{bad`} {
		if ParseService(json.RawMessage(raw)) != nil {
			t.Errorf("%q 不该解析出 service", raw)
		}
	}
	s := ParseService(json.RawMessage(`{"tier":"standard","renew_url":"javascript:alert(1)"}`))
	if s == nil || s.Tier != "standard" || s.RenewURL != "" {
		t.Fatalf("非 http(s) 的链接应丢掉: %+v", s)
	}
	if SafeLink("https://a.example.com/x") == "" || SafeLink("//a.example.com") != "" || SafeLink("data:text/html,x") != "" {
		t.Fatal("SafeLink 只认 http / https 的完整链接")
	}
}
