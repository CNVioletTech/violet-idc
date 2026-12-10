package webassets

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

// 「先登录管理员、再开客户的支付结果页 404」不是后端回的：/console/ 下不是真实文件的地址
// （含 /console/pay/<单号>/result 这种多级路径）一律回 index.html，交给前端路由。
// 后端不看登录身份，404 是前端按管理员身份注册路由、没有客户的 /pay/:orderNo/result 造成的。
func TestSPAFallbackForPayResult(t *testing.T) {
	index := &entry{data: []byte("<!doctype html><div id=app></div>"), ctype: "text/html; charset=utf-8", etag: `"x"`}
	ld := func(name string) *entry {
		if name == "console/index.html" {
			return index
		}
		return nil
	}
	for _, rel := range []string{"pay/2026120800001/result", "pay/2026120800001", "buy/126"} {
		c := app.NewContext(0)
		c.Request.SetRequestURI("/console/" + rel)
		serveSPA(c, "console", rel, ld, nil)
		if got := c.Response.StatusCode(); got != 200 {
			t.Fatalf("/console/%s 应回 index.html（200），得 %d", rel, got)
		}
		if string(c.Response.Body()) != string(index.data) {
			t.Fatalf("/console/%s 回的不是 index.html: %q", rel, c.Response.Body())
		}
	}
}
