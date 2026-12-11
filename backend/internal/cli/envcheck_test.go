package cli

// envcheck 也要提醒：配置文件没填本站域名（APP_LICENSE_DOMAIN）时，支付插件里没填「异步回调地址」的渠道会拒绝下单
// （cr-1210 pay-N2，回调地址不再按请求的 Host 推导）。只是提醒，不让部署失败：插件里填了回调地址就用不上本站域名。

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runEnvCheck(t *testing.T, content string) (rc int, stdout, stderr string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "backend.env")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	ro, wo, _ := os.Pipe()
	re, we, _ := os.Pipe()
	os.Stdout, os.Stderr = wo, we
	rc = EnvCheck([]string{p})
	wo.Close()
	we.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	o, _ := io.ReadAll(ro)
	e, _ := io.ReadAll(re)
	return rc, string(o), string(e)
}

const envBase = "APP_PROJECT_ENV=production\nAPP_SECURITY_JWT_SECRET=x\nAPP_SECURITY_JWT_ADMIN_SECRET=y\n"

func TestEnvCheck_WarnsWhenLicenseDomainEmpty(t *testing.T) {
	for _, content := range []string{envBase + "APP_LICENSE_DOMAIN=\n", envBase} {
		rc, _, stderr := runEnvCheck(t, content)
		if rc != 0 {
			t.Fatalf("只是提醒，不该让检查失败：rc=%d %s", rc, stderr)
		}
		for _, want := range []string{"APP_LICENSE_DOMAIN", "异步回调地址", "插件管理", "/api/v1/payments/"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("没填本站域名时应提醒去哪填、填什么（缺「%s」）：%q", want, stderr)
			}
		}
	}
	rc, _, stderr := runEnvCheck(t, envBase+"APP_LICENSE_DOMAIN=cloud.example.com\n")
	if rc != 0 || strings.Contains(stderr, "APP_LICENSE_DOMAIN") {
		t.Fatalf("填了本站域名不该提醒：rc=%d %q", rc, stderr)
	}
}

func TestEnvCheck_WarnsWhenLicenseDomainIsWildcard(t *testing.T) {
	for _, d := range []string{"*.example.com", "idc.example.com,www.example.com"} {
		rc, _, stderr := runEnvCheck(t, envBase+"APP_LICENSE_DOMAIN="+d+"\n")
		if rc != 0 || !strings.Contains(stderr, "APP_LICENSE_DOMAIN") || !strings.Contains(stderr, "通配") {
			t.Fatalf("APP_LICENSE_DOMAIN=%s 拼不出回调地址，应提醒：rc=%d %q", d, rc, stderr)
		}
	}
}
