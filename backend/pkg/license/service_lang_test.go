package license

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// 英文界面显示英文档位名（接口约定 11.2）：授权服务器回连时两种语言都给（tier_names），
// Smart 存下来，给前端时按看的人的语言挑 tier_name，tier_names 原样带着。
func TestServiceTierNameForLang(t *testing.T) {
	s := ParseService(json.RawMessage(`{"tier":"enterprise","tier_name":"企业版",` +
		`"tier_names":{"zh-CN":"企业版","en-US":"Enterprise"},"license_service":"active"}`))
	if s == nil || s.TierNames["en-US"] != "Enterprise" || s.TierNames["zh-CN"] != "企业版" {
		t.Fatalf("tier_names 要读进来: %+v", s)
	}
	for lang, want := range map[string]string{
		"en": "Enterprise", "en-US": "Enterprise", "en_GB": "Enterprise", "EN": "Enterprise",
		"zh": "企业版", "zh-CN": "企业版", "": "企业版", "ja": "企业版",
	} {
		if got := s.ForLang(lang).TierName; got != want {
			t.Errorf("lang=%q：档位名应为 %q，得到 %q", lang, want, got)
		}
	}
	en := s.ForLang("en")
	if s.TierName != "企业版" {
		t.Fatal("ForLang 不能改原对象（它是授权管理器里存着的那份）")
	}
	en.TierNames["en-US"] = "x"
	if s.TierNames["en-US"] != "Enterprise" {
		t.Fatal("ForLang 返回的副本和原对象不能共用 tier_names")
	}
	if en.Tier != "enterprise" || en.LicenseService != "active" {
		t.Fatalf("别的字段原样: %+v", en)
	}

	// 老授权服务器没给 tier_names、或者没有这种语言：tier_name 保持服务器给的原样
	old := ParseService(json.RawMessage(`{"tier":"standard","tier_name":"标准版"}`))
	if old.ForLang("en").TierName != "标准版" {
		t.Fatal("没给 tier_names 时 tier_name 不动")
	}
	onlyZh := ParseService(json.RawMessage(`{"tier":"standard","tier_name":"标准版","tier_names":{"zh-CN":"标准版","en-US":""}}`))
	if onlyZh.ForLang("en").TierName != "标准版" {
		t.Fatal("英文名是空的时退回 tier_name")
	}
	var none *Service
	if none.ForLang("en") != nil {
		t.Fatal("没有 service 时还是 nil")
	}
}

// tier_names 跟着 service 一起落盘，重启后英文界面照样是英文档位名。
func TestServiceTierNamesPersist(t *testing.T) {
	k := newOSSKit(t)
	path := t.TempDir() + "/license.json"
	m := k.manager(t, "cloud.example.com", path)
	tok := k.token(t, licensecore.Payload{Jti: "s2", Edition: "standard", Domain: "cloud.example.com",
		Exp: time.Now().Add(14 * 24 * time.Hour).Unix()})
	svc := `{"tier":"standard","tier_name":"标准版","tier_names":{"zh-CN":"标准版","en-US":"Standard"},"license_service":"active"}`
	m.httpClient = &http.Client{Transport: &fakeServer{resp: `{"ok":true,"token":"` + tok + `","service":` + svc + `}`}}
	if err := m.Activate(context.Background(), "s2"); err != nil {
		t.Fatal(err)
	}
	m2 := k.manager(t, "cloud.example.com", path)
	s := m2.Status().Service
	if s == nil || s.TierNames["en-US"] != "Standard" || s.ForLang("en").TierName != "Standard" {
		t.Fatalf("tier_names 应落盘、重启后还在: %+v", s)
	}
}
