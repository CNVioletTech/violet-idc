package app

import (
	"context"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

// 入口地址带版本段（sitecms.TemplateURL），同一目录的文件要照样找得到；老地址不受影响
func TestTemplatePathRewrite(t *testing.T) {
	for in, want := range map[string]string{
		"/templates/_v/1761700000/shop/default-v2/index.html": "/shop/default-v2/index.html",
		"/templates/_v/1761700000/shop/default-v2/shop.css":   "/shop/default-v2/shop.css",
		"/templates/shop/default-v2/index.html":               "/shop/default-v2/index.html",
		"/templates/_v/":                                      "/_v/", // 没有版本号后面的段：原样交给 FS（404）
	} {
		c := app.NewContext(0)
		c.Request.SetRequestURI(in)
		if got := string(templatePathRewrite(c)); got != want {
			t.Errorf("templatePathRewrite(%q) = %q, want %q", in, got, want)
		}
	}
}

// 模板文件必须每次回源核对：以前不给缓存头，CDN / 浏览器会一直给第一次上传的那份
func TestTemplateNoCache(t *testing.T) {
	c := app.NewContext(0)
	templateNoCache()(context.Background(), c)
	if got := string(c.Response.Header.Peek("Cache-Control")); got != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", got)
	}
}
