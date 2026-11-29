package selfupdate

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// 更新检查的社区版契约（docs/smart-community-update.md 第 3 节）。不起真端口：本机回环在 CI 里不一定通。

type captureRT struct {
	req  *http.Request
	resp string
}

func (c *captureRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.req = r
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(c.resp)), Request: r,
		Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

func newTestChecker(edition string, rt *captureRT) *Checker {
	c := NewChecker("https://auth.example.com", "smart", "stable", "2.5.0.0")
	c.LocalDev = true // 测试构建没注入发布公钥：local 口径只告警
	c.Edition = edition
	c.Domain, c.MachineID, c.LicenseID = "cloud.example.com", "MC-1", "0123456789abcdef0123456789abcdef"
	c.client = &http.Client{Transport: rt}
	return c
}

func TestCheckerCommunityRequest(t *testing.T) {
	rt := &captureRT{resp: `{"ok":true,"has_update":true,"edition":"pro","license_edition":"pro","switch_edition":true,
		"package":"smart-pro-2.5.0.0","version":"2.5.0.0","url":"https://auth.example.com/dl/x.tar.gz",
		"sha256":"` + strings.Repeat("a", 64) + `","signature":"","security":true,"kind":"product",
		"community":{"pro_latest":"2.7.0.3","max_feature":"2.5","first_release":"2.5.0.0"}}`}
	info, err := newTestChecker("community", rt).Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	q := rt.req.URL.Query()
	if q.Get("edition") != "community" || q.Get("domain") != "cloud.example.com" || q.Get("machine_id") != "MC-1" {
		t.Fatalf("社区版查询参数不对: %s", rt.req.URL.RawQuery)
	}
	if strings.Contains(rt.req.URL.RawQuery, "0123456789abcdef") {
		t.Fatal("授权码不能放进查询串")
	}
	if rt.req.Header.Get("X-License-Id") != "0123456789abcdef0123456789abcdef" {
		t.Fatal("授权码应走 X-License-Id 请求头")
	}
	// 同版本号、switch_edition=true：照样算有更新（换成商业版的包）
	if !info.HasUpdate || !info.SwitchEdition || info.Edition != "pro" || info.Package != "smart-pro-2.5.0.0" ||
		!info.Security || info.Community == nil || info.Community.ProLatest != "2.7.0.3" {
		t.Fatalf("新增字段没解析出来: %+v", info)
	}
}

func TestCheckerProRequestUnchanged(t *testing.T) {
	rt := &captureRT{resp: `{"ok":true,"has_update":false}`}
	if _, err := newTestChecker("pro", rt).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	q := rt.req.URL.Query()
	if q.Get("edition") != "pro" || q.Get("domain") != "" || q.Get("machine_id") != "" {
		t.Fatalf("商业版只多一个 edition=pro: %s", rt.req.URL.RawQuery)
	}
	if rt.req.Header.Get("X-License-Id") != "" {
		t.Fatal("商业版更新检查不带授权码")
	}
}

func TestCheckerErrorCodes(t *testing.T) {
	rt := &captureRT{resp: `{"ok":false,"code":"domain_mismatch","message":"授权绑定的是 a.example.com",
		"licensed_domain":"a.example.com","claim_url":"https://www.example.com/console/store/me/community"}`}
	_, err := newTestChecker("community", rt).Check(context.Background())
	var ce *CheckError
	if !errors.As(err, &ce) || ce.Code != CodeDomainMismatch || ce.LicensedDomain != "a.example.com" ||
		ce.ClaimURL == "" || err.Error() != "授权绑定的是 a.example.com" {
		t.Fatalf("错误码没解析出来: %#v", err)
	}
	// 老服务器不带 code：错误文案与从前一样就是 message
	rt.resp = `{"ok":false,"message":"产品不存在"}`
	_, err = newTestChecker("pro", rt).Check(context.Background())
	if err == nil || err.Error() != "产品不存在" {
		t.Fatalf("老格式错误: %v", err)
	}
}
