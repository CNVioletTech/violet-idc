package license

import (
	"context"
	"net/http"
	"testing"
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// 第四批 4（浏览器验收第 10 条）：本地证书验签失败、状态「未激活」时，授权页还展示旧证书那次回连存下的
// 「售后服务」（在线更新可用 / 购买插件可以 / 8 折）。没有一份验过签的证书，就不给 service；
// 「授权不可用」（吊销、域名不符等，证书本身验过签）照旧给最后一次记录。
func TestServiceHiddenWithoutVerifiedCert(t *testing.T) {
	k := newOSSKit(t)
	path := t.TempDir() + "/license.json"
	m := k.manager(t, "cloud.example.com", path)
	tok := k.token(t, licensecore.Payload{Jti: "v1", Edition: "standard", Domain: "cloud.example.com",
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix(), Features: []string{"wechat"}})
	svc := `{"tier":"standard","tier_name":"标准版","license_service":"active","until":1798675200,` +
		`"sites_max":1,"sites_used":1,"can_update":true,"can_buy_plugin":true,"official_discount_bp":8000}`
	fs := &fakeServer{resp: `{"ok":true,"token":"` + tok + `","service":` + svc + `}`}
	m.httpClient = &http.Client{Transport: fs}
	if err := m.Activate(context.Background(), "v1"); err != nil {
		t.Fatal(err)
	}
	if m.Status().Service == nil {
		t.Fatal("前提：激活后应有 service")
	}

	// 换了公钥重启：本地证书验签失败 → 未激活，不能再拿旧 service 说「在线更新可用 / 购买插件可以」
	other := newOSSKit(t)
	bad := other.manager(t, "cloud.example.com", path)
	st := bad.Status()
	if st.State != StateUnlicensed {
		t.Fatalf("前提：验签失败应是未激活: %+v", st)
	}
	if st.Service != nil {
		t.Fatalf("没有验过签的证书时不该给售后服务: %+v", st.Service)
	}

	// 域名不符（证书验过签，只是对不上本站）：授权不可用，照旧给最后一次记录
	moved := k.manager(t, "other.example.com", path)
	if st := moved.Status(); st.State != StateUnavailable || st.Service == nil || st.Service.TierName != "标准版" {
		t.Fatalf("域名不符应是授权不可用、保留最后一次的售后服务: %+v / %+v", st, st.Service)
	}

	// 吊销：同上
	fs.resp = `{"ok":false,"revoked":true,"message":"授权已被吊销"}`
	_ = m.Refresh(context.Background())
	if st := m.Status(); st.State != StateUnavailable || st.Service == nil || st.Service.TierName != "标准版" {
		t.Fatalf("吊销后应是授权不可用、保留最后一次的售后服务: %+v / %+v", st, st.Service)
	}
}
