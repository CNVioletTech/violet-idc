package accesskey_service

import (
	"context"
	"testing"

	"Printf/backend_template/pkg/code"
)

func TestNormalizeConsoleBase(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "  ": "",
		"vnc.example.com":              "https://vnc.example.com",
		" https://VNC.Example.com/ ":   "https://vnc.example.com",
		"http://vnc.example.com:8080":  "http://vnc.example.com:8080",
		"203.0.113.9:8443":             "https://203.0.113.9:8443",
		"https://控制台.example.com":      "!",
		"https://vnc.example.com/path": "!",
		"https://vnc.example.com?a=1":  "!",
		"https://vnc.example.com#x":    "!",
		"https://u:p@vnc.example.com":  "!",
		"ftp://vnc.example.com":        "!",
		"javascript:alert(1)":          "!",
		"vnc example.com":              "!",
		"https://":                     "!",
	} {
		got, ok := NormalizeConsoleBase(in)
		if want == "!" {
			if ok {
				t.Errorf("%q 应拒绝，得到 %q", in, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("%q → %q %v，应为 %q", in, got, ok, want)
		}
	}
}

// 老版本后台页面不会传控制台域名：不传就不动它；传空串才是清掉；填错了整次不保存。
func TestSaveSettings_ConsoleDomain(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()
	before := GetSettings(ctx)
	defer func() { SaveSettings(ctx, before) }()
	str := func(s string) *string { return &s }
	check := func(what string, wantMax int, wantURL string) {
		t.Helper()
		got := GetSettings(ctx)
		if got.MaxPerTenant != wantMax || *got.DownstreamConsoleURL != wantURL {
			t.Errorf("%s：%d %q", what, got.MaxPerTenant, *got.DownstreamConsoleURL)
		}
	}
	if rc := SaveSettings(ctx, Settings{MaxPerTenant: 30, DownstreamConsoleURL: str("vnc.example.com")}); rc != code.Success {
		t.Fatal(rc)
	}
	check("两项一起存", 30, "https://vnc.example.com")
	if rc := SaveSettings(ctx, Settings{MaxPerTenant: 31}); rc != code.Success {
		t.Fatal(rc)
	}
	check("不传域名", 31, "https://vnc.example.com")
	if rc := SaveSettings(ctx, Settings{MaxPerTenant: 32, DownstreamConsoleURL: str("https://a.example.com/x")}); rc != code.AccessKeyConsoleURLInvalid {
		t.Errorf("填错应报格式不对：%d", rc)
	}
	check("填错整次不存", 31, "https://vnc.example.com")
	if rc := SaveSettings(ctx, Settings{MaxPerTenant: 31, DownstreamConsoleURL: str("")}); rc != code.Success {
		t.Fatal(rc)
	}
	check("清掉", 31, "")
}
