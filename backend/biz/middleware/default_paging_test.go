package middleware

import (
	"context"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestDefaultPaging(t *testing.T) {
	run := func(method, uri string) *app.RequestContext {
		c := app.NewContext(0)
		c.Request.Header.SetMethod(method)
		c.Request.SetRequestURI(uri)
		c.SetHandlers(app.HandlersChain{DefaultPaging(), func(context.Context, *app.RequestContext) {}})
		c.Next(context.Background())
		return c
	}
	c := run("GET", "/api/v1/orders")
	if got := string(c.QueryArgs().Peek("page")); got != "1" {
		t.Fatalf("缺 page 应补 1，得到 %q", got)
	}
	if got := string(c.QueryArgs().Peek("limit")); got != "20" {
		t.Fatalf("缺 limit 应补 20，得到 %q", got)
	}
	c = run("GET", "/api/v1/orders?page=3&limit=5")
	if string(c.QueryArgs().Peek("page")) != "3" || string(c.QueryArgs().Peek("limit")) != "5" {
		t.Fatal("显式传的分页不能被覆盖")
	}
	c = run("POST", "/api/v1/orders")
	if c.QueryArgs().Has("page") {
		t.Fatal("非 GET 不该补分页")
	}

	// 支付网关回调的查询参数是签过名的原文，补了分页验签就过不去（需求表 #5：易支付付完不到账）
	for _, uri := range []string{
		"/api/v1/payments/epay/notify?pid=1001&money=1.00&sign=x",
		"/api/v1/payments/some_ext/notify?a=1",
	} {
		c = run("GET", uri)
		if c.QueryArgs().Has("page") || c.QueryArgs().Has("limit") {
			t.Fatalf("%s：支付回调不该被补分页参数，得到 %s", uri, c.QueryArgs().String())
		}
	}
	// 只放过回调本身，长得像的列表接口照常补
	c = run("GET", "/api/v1/payments")
	if string(c.QueryArgs().Peek("page")) != "1" {
		t.Fatal("支付记录列表仍应补默认分页")
	}
}
