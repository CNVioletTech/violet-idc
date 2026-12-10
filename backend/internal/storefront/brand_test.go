package storefront

import (
	"strings"
	"testing"
)

// 手机 390 宽时长站名把页头撑出横向滚动：站名单独包一层、可以缩并显示省略号，全名放 title。
func TestBrandLongNameShrinks(t *testing.T) {
	sh := fixtureShell()
	sh.Site.Name = "示例长站名云计算服务器托管与增值业务综合服务平台"
	html := render(t, "home", &Page{Shell: sh, Home: fixtureHome()})
	want := `<a class="brand" href="/" title="示例长站名云计算服务器托管与增值业务综合服务平台"><span class="mark">示</span><span class="bn">示例长站名云计算服务器托管与增值业务综合服务平台</span></a>`
	if !strings.Contains(html, want) {
		t.Errorf("页头站名的结构不对，应包含 %s", want)
	}
	assetOnce.Do(loadAssets)
	a, ok := assets["css/site.css"]
	if !ok {
		t.Fatal("取不到 site.css")
	}
	css := a.data
	for _, rule := range []string{
		".brand{font-size:17px;gap:8px;flex:0 1 auto;min-width:0}",
		".brand .bn{overflow:hidden;text-overflow:ellipsis;min-width:0}",
		".nav .right{margin-left:auto;gap:12px;flex:none}",
	} {
		if !strings.Contains(string(css), rule) {
			t.Errorf("site.css 缺少 %s", rule)
		}
	}
}
