package webassets

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

type fakeClassic struct{ files map[string]bool }

func (fakeClassic) available() bool                   { return true }
func (fakeClassic) serve(*app.RequestContext, string) {}
func (f fakeClassic) hasFile(rel string) bool         { return f.files[cleanRel(rel)] }

func uiReq(uri, cookie string) *app.RequestContext {
	c := app.NewContext(0)
	c.Request.SetRequestURI(uri)
	if cookie != "" {
		c.Request.Header.SetCookie(UICookie, cookie)
	}
	return c
}

func location(c *app.RequestContext) string { return string(c.Response.Header.Peek("Location")) }

func TestConsoleUIRouting(t *testing.T) {
	oldSPA, oldSite := classicSPA, siteUI
	defer func() { classicSPA, siteUI = oldSPA, oldSite }()
	ctx := context.Background()

	classicSPA = nil
	if routeConsoleUI(ctx, uiReq("/console/billing", ""), UINew, "billing") {
		t.Fatal("没有经典版时不该跳转")
	}

	classicSPA = fakeClassic{files: map[string]bool{"assets/app-abc.js": true}}
	site := UIClassic
	siteUI = func(context.Context) string { return site }

	// 全站经典版：新版的页面跳到经典版同一路径，查询串原样带上
	c := uiReq("/console/register?ref=abc", "")
	if !routeConsoleUI(ctx, c, UINew, "register") || location(c) != "/classic/register?ref=abc" {
		t.Fatalf("应跳到经典版: %q", location(c))
	}
	// 本浏览器选了新版：不跳
	if routeConsoleUI(ctx, uiReq("/console/register", UINew), UINew, "register") {
		t.Fatal("本浏览器选了新版就不该跳")
	}
	// ?ui=new：记住本浏览器的选择，去掉参数回到新版同一页（开关页面在经典版生效时也进得去）
	c = uiReq("/console/sys/console-ui?ui=new&x=1", "")
	if !routeConsoleUI(ctx, c, UINew, "sys/console-ui") || location(c) != "/console/sys/console-ui?x=1" {
		t.Fatalf("?ui=new 应设 Cookie 后跳回不带参数的地址: %q", location(c))
	}
	if !strings.Contains(string(c.Response.Header.FullCookie()), UICookie+"=new") {
		t.Fatalf("?ui=new 没有设 Cookie: %s", c.Response.Header.FullCookie())
	}
	// 经典版管理后台的「切换到新版控制台」（冒烟 6.2-3）：经新控制台的后台入口登录，
	// ?ui=new 去掉后 redirect 原样留给入口页，登录后回控制台版本页
	c = uiReq("/console/e/abcd1234?ui=new&redirect=%2Fsys%2Fconsole-ui", "")
	if !routeConsoleUI(ctx, c, UINew, "e/abcd1234") || location(c) != "/console/e/abcd1234?redirect=%2Fsys%2Fconsole-ui" {
		t.Fatalf("入口页 ?ui=new 应设 Cookie 后带着 redirect 跳回入口页: %q", location(c))
	}
	if !strings.Contains(string(c.Response.Header.FullCookie()), UICookie+"=new") {
		t.Fatalf("入口页 ?ui=new 没有设 Cookie: %s", c.Response.Header.FullCookie())
	}
	// 设好 Cookie 之后再来：留在新版入口页，不再被全站经典版拉回去
	if routeConsoleUI(ctx, uiReq("/console/e/abcd1234?redirect=%2Fsys%2Fconsole-ui", UINew), UINew, "e/abcd1234") {
		t.Fatal("选了新版之后入口页不该再跳")
	}
	// 经典版的静态资源照常给，不跳
	if routeConsoleUI(ctx, uiReq("/classic/assets/app-abc.js", ""), UIClassic, "assets/app-abc.js") {
		t.Fatal("静态资源不该跳")
	}

	// 全站新版：经典版页面跳回新版
	site = UINew
	c = uiReq("/classic/market/buy/3", "")
	if !routeConsoleUI(ctx, c, UIClassic, "market/buy/3") || location(c) != "/console/market/buy/3" {
		t.Fatalf("应跳回新版: %q", location(c))
	}
	// 本浏览器选了经典版：留在经典版
	if routeConsoleUI(ctx, uiReq("/classic/market/buy/3", UIClassic), UIClassic, "market/buy/3") {
		t.Fatal("本浏览器选了经典版就不该跳")
	}
	if CurrentUI(ctx, uiReq("/x", "bogus")) != UINew {
		t.Fatal("Cookie 值不认识时按全站设置")
	}
}
