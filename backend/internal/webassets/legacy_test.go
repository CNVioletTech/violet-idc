package webassets

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

func legacyReq(uri, cookie string) *app.RequestContext {
	c := app.NewContext(0)
	c.Request.SetRequestURI(uri)
	c.Request.Header.SetMethod("GET")
	if cookie != "" {
		c.Request.Header.SetCookie(legacyUICookie, cookie)
	}
	return c
}

func location(c *app.RequestContext) string { return string(c.Response.Header.Peek("Location")) }

// 经典版拿掉后，旧的 /classic/ 地址一律跳到 /console/ 下同一路径。
func TestClassicRedirectsToConsole(t *testing.T) {
	cases := map[string]string{
		"/classic":                               "/console/",
		"/classic/":                              "/console/",
		"/classic/e/abcd1234":                    "/console/e/abcd1234",
		"/classic/register?ref=abc":              "/console/register?ref=abc",
		"/classic/market/buy/3?ui=classic&x=1":   "/console/market/buy/3?x=1",
		"/classic/sys/console-ui?ui=new":         "/console/",
		"/classic//evil.example.com/%2e%2e/x":    "/console/x",
		"/classic/user/profile?redirect=%2Fa%2F": "/console/user/profile?redirect=%2Fa%2F",
	}
	for uri, want := range cases {
		c := legacyReq(uri, "classic")
		Handler()(context.Background(), c)
		if code := c.Response.StatusCode(); code != 302 {
			t.Errorf("%s: 应 302，得到 %d", uri, code)
			continue
		}
		got := location(c)
		if got != want {
			t.Errorf("%s: 跳到 %q，应为 %q", uri, got, want)
		}
		// 只能跳站内 /console/ 下，不能被拼成站外地址
		if !strings.HasPrefix(got, "/console/") || strings.HasPrefix(got, "//") {
			t.Errorf("%s: 跳转目标必须在 /console/ 下: %q", uri, got)
		}
		if ck := string(c.Response.Header.FullCookie()); !strings.Contains(ck, legacyUICookie+"=") {
			t.Errorf("%s: 应清掉旧的控制台选择 Cookie: %q", uri, ck)
		}
	}
}

// 经典版自己的带哈希静态资源没有对应物：404，不跳。
func TestClassicHashedAssetIs404(t *testing.T) {
	c := legacyReq("/classic/assets/index-abc123.js", "")
	Handler()(context.Background(), c)
	if code := c.Response.StatusCode(); code != 404 || location(c) != "" {
		t.Fatalf("经典版的静态资源应 404: %d %q", code, location(c))
	}
}

// /classic 开头但不是经典版前缀的路径不受影响（不跳）。
func TestClassicPrefixIsExact(t *testing.T) {
	c := legacyReq("/classical-music", "")
	if redirectClassic(c, "/classical-music") {
		t.Fatal("/classical-music 不是经典版地址，不该跳")
	}
}

// 新控制台的地址不因为带着旧 Cookie 或 ?ui= 而跳走。
func TestConsoleIgnoresLegacyChoice(t *testing.T) {
	c := legacyReq("/console/billing?ui=classic", "classic")
	Handler()(context.Background(), c)
	if location(c) != "" {
		t.Fatalf("/console/ 下的地址不该再跳: %q", location(c))
	}
}

// 原「控制台版本」页的地址跳到控制台首页。
func TestOldSwitchPageRedirectsHome(t *testing.T) {
	for _, uri := range []string{"/console/sys/console-ui", "/console/sys/console-ui/", "/console/sys/console-ui?ui=auto"} {
		c := legacyReq(uri, "new")
		Handler()(context.Background(), c)
		if c.Response.StatusCode() != 302 || location(c) != "/console/" {
			t.Errorf("%s: 应 302 到 /console/，得到 %d %q", uri, c.Response.StatusCode(), location(c))
		}
	}
	// 别的 /console/sys/… 不受影响
	c := legacyReq("/console/sys/console-ui-other", "")
	Handler()(context.Background(), c)
	if location(c) != "" {
		t.Errorf("不该跳: %q", location(c))
	}
}
