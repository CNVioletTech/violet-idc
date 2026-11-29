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

	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/licensecore"
)

// 两种构建的授权口径（契约 docs/smart-community-update.md 第 2、8 节）。
// Options.Edition 能指定按哪种构建工作，所以两种口径在任一构建下都能测。

type editionKit struct {
	pub  string
	priv ed25519.PrivateKey
}

func newEditionKit(t *testing.T) editionKit {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return editionKit{pub: base64.StdEncoding.EncodeToString(pub), priv: priv}
}

func (k editionKit) token(t *testing.T, p licensecore.Payload) string {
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

func (k editionKit) manager(t *testing.T, ed, domain string) *Manager {
	t.Helper()
	m, err := New(Options{Product: "smart", PublicKey: k.pub, ServerURL: "https://auth.example.com",
		Domain: domain, Version: "2.5.0.0", StatePath: t.TempDir() + "/license.json", Edition: ed})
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

func TestProBuildTreatsCommunityCertAsUnlicensed(t *testing.T) {
	k := newEditionKit(t)
	m := k.manager(t, edition.Pro, "cloud.example.com")
	comm := k.token(t, licensecore.Payload{Jti: "c1", Edition: licensecore.EditionCommunity,
		Domain: "cloud.example.com", Features: []string{"wechat"}})

	// 离线导入：拒绝
	if err := m.ImportToken(comm); err == nil || !strings.Contains(err.Error(), "社区版授权码") {
		t.Fatalf("商业版构建导入社区证书应被拒绝，得到 %v", err)
	}

	// 老版本留下的、或手工塞进状态文件的社区证书：按未授权处理，插件不解锁
	pl, _ := licensecore.Parse(comm, m.pubKey)
	m.token, m.payload = comm, pl
	st := m.Status()
	if st.State != StateUnlicensed || len(st.Features) != 0 || st.BuildEdition != edition.Pro {
		t.Fatalf("商业版构建遇到社区证书应为未授权且不带 features: %+v", st)
	}
	SetGlobal(m)
	defer SetGlobal(nil)
	if Entitled("wechat") {
		t.Fatal("社区证书在商业版构建里解锁了插件")
	}

	// 回连拿到社区证书（老授权服务器不认 edition）：不收，旧证书不动
	pro := k.token(t, licensecore.Payload{Jti: "p1", Edition: "pro", Domain: "cloud.example.com",
		Exp: time.Now().Add(24 * time.Hour).Unix()})
	ppl, _ := licensecore.Parse(pro, m.pubKey)
	m.token, m.payload = pro, ppl
	fs := &fakeServer{resp: `{"ok":true,"token":"` + comm + `"}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "p1"); err == nil {
		t.Fatal("商业版构建收下了社区证书")
	}
	if m.Token() != pro {
		t.Fatal("拒收社区证书时把原来的商业证书弄丢了")
	}
	if fs.body["edition"] != edition.Pro {
		t.Fatalf("激活应上报构建 edition=pro，实际 %q", fs.body["edition"])
	}
}

func TestCommunityBuildNeverDegrades(t *testing.T) {
	k := newEditionKit(t)
	m := k.manager(t, edition.Community, "cloud.example.com")

	// 未激活：不拦、文案说明不激活也能用
	if st := m.Status(); st.State != StateUnlicensed || !strings.Contains(st.Message, "不激活也能使用") {
		t.Fatalf("未激活: %+v", st)
	}

	comm := k.token(t, licensecore.Payload{Jti: "c1", Edition: licensecore.EditionCommunity,
		Domain: "cloud.example.com", Features: []string{"wechat"}})
	if err := m.ImportToken(comm); err != nil {
		t.Fatalf("社区版构建应接受社区证书: %v", err)
	}
	SetGlobal(m)
	defer SetGlobal(nil)
	if st := m.Status(); st.State != StateActive {
		t.Fatalf("永久社区证书应为 active: %+v", st)
	}
	if !Entitled("wechat") || Entitled("usdt") {
		t.Fatal("已购插件按证书 features 解锁")
	}
	if m.UpdateLicenseID() != "c1" {
		t.Fatalf("更新检查应带授权码 c1，实际 %q", m.UpdateLicenseID())
	}

	// 吊销：不进只读，只关在线更新；插件随之锁上；授权码照样带给更新检查
	m.mu.Lock()
	m.revoked, m.lastError = true, "该授权已被吊销"
	m.mu.Unlock()
	st := m.Status()
	if st.State != StateUpdateOff || strings.Contains(st.Message, "只读") || !strings.Contains(st.Message, "在线更新已关闭") {
		t.Fatalf("吊销后社区版应为 update_off 且不提只读: %+v", st)
	}
	if ReadOnly() {
		t.Fatal("社区版不该只读")
	}
	if Entitled("wechat") {
		t.Fatal("证书失效后插件应锁上")
	}
	if m.UpdateLicenseID() != "c1" {
		t.Fatal("吊销后更新检查仍应带上授权码，由服务端回 license_revoked")
	}

	// 绑定不符：同样只关在线更新
	m.mu.Lock()
	m.revoked, m.lastError = false, ""
	m.domain = "other.example.com"
	m.mu.Unlock()
	if st := m.Status(); st.State != StateUpdateOff {
		t.Fatalf("域名不符时社区版应为 update_off: %+v", st)
	}
}

func TestCommunityActivationNeedsDomainAndReportsEdition(t *testing.T) {
	k := newEditionKit(t)
	m := k.manager(t, edition.Community, "")
	fs := &fakeServer{resp: `{"ok":false,"message":"x"}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "abc"); err == nil || !strings.Contains(err.Error(), "APP_LICENSE_DOMAIN") {
		t.Fatalf("社区版没配域名应在本地就拦下并说清楚: %v", err)
	}
	if fs.body != nil {
		t.Fatal("没配域名不该发出激活请求")
	}

	m = k.manager(t, edition.Community, "cloud.example.com")
	comm := k.token(t, licensecore.Payload{Jti: "abc", Edition: licensecore.EditionCommunity, Domain: "cloud.example.com"})
	fs = &fakeServer{resp: `{"ok":true,"token":"` + comm + `"}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "abc"); err != nil {
		t.Fatalf("激活: %v", err)
	}
	if fs.body["edition"] != edition.Community || fs.body["domain"] != "cloud.example.com" {
		t.Fatalf("激活应上报 edition=community 与域名: %v", fs.body)
	}
	if st := m.Status(); st.State != StateActive || st.BuildEdition != edition.Community {
		t.Fatalf("激活后: %+v", st)
	}
}
