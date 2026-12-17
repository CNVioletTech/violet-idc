package licensing

// GET /api/v1/admin/license/status 的出参是和前端那路约好的（接口约定 10.1 / 10.2）：
// 顶层 service（和 status.service 同一个对象）、顶层 claim_url（授权服务器给过才有，本程序不写死）、
// 授权不可用的状态名叫 unavailable。前端只认这几个位置，挪了地方授权页就显示不出来。

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/licensecore"

	"github.com/bytedance/sonic"
	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

func getStatus(t *testing.T) map[string]any {
	t.Helper()
	return getStatusLang(t, "")
}

// getStatusLang 带 Accept-Language 请求（前端按界面语言发 zh / en）。
func getStatusLang(t *testing.T, lang string) map[string]any {
	t.Helper()
	r := route.NewEngine(hconfig.NewOptions(nil))
	r.GET("/api/v1/admin/license/status", Status)
	var hdr []ut.Header
	if lang != "" {
		hdr = append(hdr, ut.Header{Key: "Accept-Language", Value: lang})
	}
	resp := ut.PerformRequest(r, http.MethodGet, "/api/v1/admin/license/status", nil, hdr...).Result()
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("HTTP %d %s", resp.StatusCode(), resp.Body())
	}
	var out struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	if err := sonic.Unmarshal(resp.Body(), &out); err != nil || !out.Success {
		t.Fatalf("返回不对 %v %s", err, resp.Body())
	}
	return out.Data
}

// 没启用授权（从源码自己编、没配公钥）：照样给出 service / claim_url 两个键，前端不用判断键在不在。
// claim_url 只认服务端给过的 http / https 链接。
func TestStatusTopLevelKeysWithoutManager(t *testing.T) {
	license.SetGlobal(nil)
	data := getStatus(t)
	if data["enabled"] != false || data["edition"] != "oss" || data["community"] != true {
		t.Fatalf("没启用授权时的基本信息不对: %v", data)
	}
	for _, k := range []string{"service", "claim_url", "suspended_plugins"} {
		if _, ok := data[k]; !ok {
			t.Errorf("顶层应有 %s: %v", k, data)
		}
	}
	if data["service"] != nil {
		t.Errorf("没启用授权时 service 应为 null: %v", data["service"])
	}
	if data["claim_url"] != "" {
		t.Errorf("授权服务器没给过领取链接时 claim_url 应为空串: %v", data["claim_url"])
	}

	license.RememberClaimURL("javascript:alert(1)")
	if got := getStatus(t)["claim_url"]; got != "" {
		t.Errorf("非 http / https 的领取链接不该透给前端: %v", got)
	}
	license.RememberClaimURL("https://www.example.com/console/store/me/community")
	if got := getStatus(t)["claim_url"]; got != "https://www.example.com/console/store/me/community" {
		t.Errorf("服务端给过领取链接后 claim_url 应是它: %v", got)
	}
}

// 有证书时：顶层 service 和 status.service 是同一个对象；域名对不上时状态名是 unavailable（不是 readonly / update_off）。
func TestStatusTopLevelServiceAndUnavailable(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := licensecore.Sign(licensecore.Payload{Jti: "s1", Product: "smart", Edition: "standard",
		Domain: "cloud.example.com", Iat: time.Now().Add(-time.Hour).Unix(),
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix(), Features: []string{"wechat"}}, priv)
	if err != nil {
		t.Fatal(err)
	}
	// 落盘格式就是 pkg/license 自己写的 license.json：证书 + 最近一次回连 + 授权服务器给的 service
	state, _ := json.Marshal(map[string]any{
		"token": tok, "last_checkin": time.Now().Unix(),
		"service": map[string]any{"tier": "standard", "tier_name": "标准版", "license_service": "active",
			"until": 1798675200, "sites_max": 1, "sites_used": 1, "can_update": true, "can_buy_plugin": true,
			"official_discount_bp": 8000, "renew_url": "https://www.example.com/account/service",
			"tier_names": map[string]any{"zh-CN": "标准版", "en-US": "Standard"}},
	})
	path := filepath.Join(t.TempDir(), "license.json")
	if err := os.WriteFile(path, state, 0o600); err != nil {
		t.Fatal(err)
	}
	open := func(domain string) {
		m, err := license.New(license.Options{Product: "smart", PublicKey: base64.StdEncoding.EncodeToString(pub),
			ServerURL: "https://auth.example.com", Domain: domain, Version: "2.6.3.0", StatePath: path})
		if err != nil {
			t.Fatal(err)
		}
		license.SetGlobal(m)
	}
	t.Cleanup(func() { license.SetGlobal(nil) })

	open("cloud.example.com")
	data := getStatus(t)
	st, _ := data["status"].(map[string]any)
	if data["enabled"] != true || st == nil || st["state"] != "active" || data["degraded"] != false {
		t.Fatalf("证书有效时应为 active: %v", data)
	}
	svc, _ := data["service"].(map[string]any)
	if svc == nil || svc["tier_name"] != "标准版" || svc["official_discount_bp"] != float64(8000) ||
		svc["renew_url"] != "https://www.example.com/account/service" {
		t.Fatalf("顶层 service 不对: %v", data["service"])
	}
	if !reflect.DeepEqual(svc, st["service"]) {
		t.Fatalf("顶层 service 应和 status.service 一样:\n顶层 %v\nstatus %v", svc, st["service"])
	}
	// 英文界面（前端发 Accept-Language: en）：档位名给英文，两处都一样；tier_names 原样带着（接口约定 11.2）
	data = getStatusLang(t, "en")
	st, _ = data["status"].(map[string]any)
	svc, _ = data["service"].(map[string]any)
	if svc == nil || svc["tier_name"] != "Standard" || !reflect.DeepEqual(svc, st["service"]) {
		t.Fatalf("英文界面档位名应为 Standard（顶层和 status.service 一样）: %v / %v", svc, st["service"])
	}
	if names, _ := svc["tier_names"].(map[string]any); names["zh-CN"] != "标准版" || names["en-US"] != "Standard" {
		t.Fatalf("tier_names 应原样带给前端: %v", svc)
	}
	if svc, _ := getStatusLang(t, "zh-CN,zh;q=0.9")["service"].(map[string]any); svc["tier_name"] != "标准版" {
		t.Fatalf("中文界面档位名应为 标准版: %v", svc)
	}

	open("other.example.com")
	data = getStatus(t)
	st, _ = data["status"].(map[string]any)
	if st == nil || st["state"] != "unavailable" || data["degraded"] != true {
		t.Fatalf("域名对不上时状态名应为 unavailable: %v", data["status"])
	}
	if svc, _ := data["service"].(map[string]any); svc == nil || svc["tier_name"] != "标准版" {
		t.Fatalf("授权不可用时也照样给 service（只用来显示）: %v", data["service"])
	}
}
