package updater

// 更新服务器拒绝时给前端的结构（接口约定 3.2）：所有带 code 的拒绝都是结构化结果，不是报错。

import (
	"net/http"
	"testing"
)

// rejectServer 一律按 body 拒绝，并记下收到的 edition。
func rejectServer(body string, editions *[]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*editions = append(*editions, r.URL.Query().Get("edition"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
}

func rejectBody(t *testing.T, serverBody string) (map[string]any, []string) {
	t.Helper()
	return rejectBodyPath(t, serverBody, "/api/v1/admin/update/check")
}

func rejectBodyPath(t *testing.T, serverBody, path string) (map[string]any, []string) {
	t.Helper()
	var editions []string
	useUpdateServer(t, rejectServer(serverBody, &editions), "2.6.3.0")
	data := getJSON(t, path)
	if data["enabled"] != true || data["info"] != nil {
		t.Fatalf("被拒时 enabled 应为 true、info 为空: %v", data)
	}
	if data["edition"] != "oss" || data["package"] != "smart-2.6.3.0" || data["edition_label"] != "" ||
		data["version_label"] != "2.6.3.0" {
		t.Fatalf("版本信息不对: %v", data)
	}
	e, _ := data["error"].(map[string]any)
	if e == nil {
		t.Fatalf("被拒时应带结构化的 error: %v", data)
	}
	return e, editions
}

func TestCheckLicenseRequiredIsNotAFault(t *testing.T) {
	e, editions := rejectBody(t, `{"ok":false,"code":"license_required","message":"在线更新需要授权码",
		"claim_url":"https://www.example.com/console/store/me/community"}`)
	if len(editions) == 0 || editions[0] != "oss" {
		t.Fatalf("查更新应报 edition=oss: %v", editions)
	}
	if e["code"] != "license_required" || e["not_activated"] != true ||
		e["claim_url"] != "https://www.example.com/console/store/me/community" || e["message"] != "在线更新需要授权码" {
		t.Fatalf("license_required: %v", e)
	}
}

// 授权服务器没升级完时可能还回老码：当 license_required 处理。
func TestCheckOldCommunityCodeTreatedAsLicenseRequired(t *testing.T) {
	e, _ := rejectBody(t, `{"ok":false,"code":"community_license_required","message":""}`)
	if e["code"] != "license_required" || e["not_activated"] != true {
		t.Fatalf("community_license_required 应当 license_required 处理: %v", e)
	}
	if msg, _ := e["message"].(string); msg == "" {
		t.Fatal("服务端没给说明时应有默认说法")
	}
}

func TestCheckServiceExpired(t *testing.T) {
	e, _ := rejectBody(t, `{"ok":false,"code":"service_expired","message":"",
		"renew_url":"https://www.example.com/account/service",
		"service":{"tier":"community","tier_name":"社区版","license_service":"expired","until":1798675200,
		"can_update":false,"can_buy_plugin":false,"official_discount_bp":10000,"renew_url":"https://www.example.com/account/service"}}`)
	if e["code"] != "service_expired" || e["not_activated"] != false ||
		e["renew_url"] != "https://www.example.com/account/service" {
		t.Fatalf("service_expired: %v", e)
	}
	msg, _ := e["message"].(string)
	if msg == "" {
		t.Fatal("service_expired 应有默认说法")
	}
	svc, _ := e["service"].(map[string]any)
	if svc == nil || svc["license_service"] != "expired" || svc["can_update"] != false || svc["tier_name"] != "社区版" {
		t.Fatalf("service 应原样带给前端: %v", e["service"])
	}
}

// 商业上的拒绝以前在商业版里是一条 400，现在一律结构化；链接只认 http / https。
func TestCheckRejectLinksAreSanitized(t *testing.T) {
	e, _ := rejectBody(t, `{"ok":false,"code":"license_revoked","message":"该授权已被吊销",
		"claim_url":"javascript:alert(1)","renew_url":"data:text/html,x"}`)
	if e["code"] != "license_revoked" || e["claim_url"] != "" || e["renew_url"] != "" || e["service"] != nil {
		t.Fatalf("不是 http(s) 的链接应丢掉: %v", e)
	}
}

// 老服务器不带 code 的拒绝：照旧是一条报错（没法按码分支）。
func TestCheckRejectWithoutCodeStaysError(t *testing.T) {
	var editions []string
	useUpdateServer(t, rejectServer(`{"ok":false,"message":"产品不存在"}`, &editions), "2.6.3.0")
	w := performCheck()
	if got := string(w); !contains(got, "产品不存在") || contains(got, `"success":true`) {
		t.Fatalf("不带 code 的拒绝应照旧报错: %s", got)
	}
}

// 英文界面：被拒时带的 service 档位名按语言挑（服务器给了 tier_names，接口约定 11.2）。
func TestCheckRejectServiceTierNameByLang(t *testing.T) {
	body := `{"ok":false,"code":"service_expired","message":"",
		"service":{"tier":"enterprise","tier_name":"企业版","tier_names":{"zh-CN":"企业版","en-US":"Enterprise"},
		"license_service":"expired","can_update":false,"can_buy_plugin":false,"official_discount_bp":10000}}`
	e, _ := rejectBodyPath(t, body, "/api/v1/admin/update/check?lang=en")
	svc, _ := e["service"].(map[string]any)
	if svc == nil || svc["tier_name"] != "Enterprise" {
		t.Fatalf("英文界面档位名应为 Enterprise: %v", e["service"])
	}
	if names, _ := svc["tier_names"].(map[string]any); names["zh-CN"] != "企业版" {
		t.Fatalf("tier_names 应原样带给前端: %v", svc)
	}
	e, _ = rejectBody(t, body)
	if svc, _ := e["service"].(map[string]any); svc["tier_name"] != "企业版" {
		t.Fatalf("没说语言时用中文: %v", e["service"])
	}
}
