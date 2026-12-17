package selfupdate

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// 查更新的请求与拒绝（接口约定第 3 节）。不起真端口：本机回环在 CI 里不一定通。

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
	c := NewChecker("https://auth.example.com", "smart", "stable", "2.6.3.0")
	c.LocalDev = true // 测试构建没注入发布公钥：local 口径只告警
	c.Edition = edition
	c.Domain, c.MachineID, c.LicenseID = "cloud.example.com", "MC-1", "0123456789abcdef0123456789abcdef"
	c.client = &http.Client{Transport: rt}
	return c
}

// 主程序查更新：报 oss，带域名、机器码；授权码只走请求头。
func TestCheckerOSSRequest(t *testing.T) {
	rt := &captureRT{resp: `{"ok":true,"has_update":true,"edition":"oss","license_edition":"community","switch_edition":false,
		"package":"smart-2.6.3.1","version":"2.6.3.1","url":"https://auth.example.com/dl/x.tar.gz",
		"sha256":"` + strings.Repeat("a", 64) + `","signature":"","security":true,"kind":"product"}`}
	info, err := newTestChecker("oss", rt).Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	q := rt.req.URL.Query()
	if q.Get("edition") != "oss" || q.Get("domain") != "cloud.example.com" || q.Get("machine_id") != "MC-1" {
		t.Fatalf("查询参数不对: %s", rt.req.URL.RawQuery)
	}
	if strings.Contains(rt.req.URL.RawQuery, "0123456789abcdef") {
		t.Fatal("授权码不能放进查询串")
	}
	if rt.req.Header.Get("X-License-Id") != "0123456789abcdef0123456789abcdef" {
		t.Fatal("授权码应走 X-License-Id 请求头")
	}
	if !info.HasUpdate || info.Edition != "oss" || info.LicenseEdition != "community" ||
		info.Package != "smart-2.6.3.1" || !info.Security {
		t.Fatalf("字段没解析出来: %+v", info)
	}
}

// 没激活的站点也照常发请求，只是不带授权码（好让服务端回领取链接）。
func TestCheckerWithoutLicenseStillAsks(t *testing.T) {
	rt := &captureRT{resp: `{"ok":false,"code":"license_required","message":"在线更新需要授权码",
		"claim_url":"https://www.example.com/console/store/me/community"}`}
	c := newTestChecker("oss", rt)
	c.LicenseID = ""
	_, err := c.Check(context.Background())
	if rt.req == nil || rt.req.URL.Query().Get("edition") != "oss" {
		t.Fatal("没激活也应发出查更新请求")
	}
	if _, ok := rt.req.Header["X-License-Id"]; ok {
		t.Fatal("没有授权码时不该带 X-License-Id 请求头")
	}
	var ce *CheckError
	if !errors.As(err, &ce) || ce.Code != CodeLicenseRequired || ce.ClaimURL == "" {
		t.Fatalf("应拿到 license_required 和领取链接: %#v", err)
	}
}

// 查插件包的检查器什么都不设：请求里不带 edition、域名、机器码、授权码（和从前一样）。
func TestCheckerBareRequestUnchanged(t *testing.T) {
	rt := &captureRT{resp: `{"ok":true,"has_update":false}`}
	c := NewChecker("https://auth.example.com", "smart", "stable", "2.6.3.0")
	c.LocalDev = true
	c.client = &http.Client{Transport: rt}
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	q := rt.req.URL.Query()
	if _, ok := q["edition"]; ok || q.Get("domain") != "" || q.Get("machine_id") != "" {
		t.Fatalf("什么都没设时不该多带参数: %s", rt.req.URL.RawQuery)
	}
	if rt.req.Header.Get("X-License-Id") != "" {
		t.Fatal("什么都没设时不该带授权码")
	}
}

func TestCheckerErrorCodes(t *testing.T) {
	rt := &captureRT{resp: `{"ok":false,"code":"domain_mismatch","message":"授权绑定的是 a.example.com",
		"licensed_domain":"a.example.com","claim_url":"https://www.example.com/console/store/me/community"}`}
	_, err := newTestChecker("oss", rt).Check(context.Background())
	var ce *CheckError
	if !errors.As(err, &ce) || ce.Code != CodeDomainMismatch || ce.LicensedDomain != "a.example.com" ||
		ce.ClaimURL == "" || err.Error() != "授权绑定的是 a.example.com" {
		t.Fatalf("错误码没解析出来: %#v", err)
	}

	// 售后服务到期：带续费链接和 service 对象
	rt.resp = `{"ok":false,"code":"service_expired","message":"售后服务已到期",
		"renew_url":"https://www.example.com/account/service","service":{"tier":"community","license_service":"expired"}}`
	_, err = newTestChecker("oss", rt).Check(context.Background())
	if !errors.As(err, &ce) || ce.Code != CodeServiceExpired || ce.RenewURL != "https://www.example.com/account/service" ||
		!strings.Contains(string(ce.Service), `"license_service":"expired"`) {
		t.Fatalf("service_expired 没解析出来: %#v", err)
	}

	// 老服务器不带 code：错误文案与从前一样就是 message
	rt.resp = `{"ok":false,"message":"产品不存在"}`
	_, err = newTestChecker("oss", rt).Check(context.Background())
	if err == nil || err.Error() != "产品不存在" {
		t.Fatalf("老格式错误: %v", err)
	}
}
