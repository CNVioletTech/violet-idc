package storefront

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 页面里的站内链接是线上地址（/products.html、/#solutions、/news/3.html…），本地直接打开文件时
// 浏览器会把它们当成磁盘根目录。预览时改成指向同目录下的预览文件，才能点着逛。
var rePreviewHref = regexp.MustCompile(`href="(/[^"]*)"`)

func previewHref(u string) string {
	path, frag := u, ""
	if i := strings.IndexAny(u, "#?"); i >= 0 {
		path, frag = u[:i], u[i:]
	}
	if strings.HasPrefix(frag, "?") { // 查询参数在本地文件上没意义，只留锚点
		if j := strings.Index(frag, "#"); j >= 0 {
			frag = frag[j:]
		} else {
			frag = ""
		}
	}
	switch {
	case path == "/":
		return "home.html" + frag
	case path == "/products.html", path == "/news.html", path == "/about.html":
		return path[1:] + frag
	case path == "/act" || path == "/act/":
		return "act.html" + frag
	case path == "/help" || path == "/help/":
		return "help.html" + frag
	case strings.HasPrefix(path, "/solution/"):
		return "solution.html" + frag
	case strings.HasPrefix(path, "/news/"):
		return "article.html" + frag
	case strings.HasPrefix(path, "/help/"):
		return "help-article.html" + frag
	case strings.HasPrefix(path, "/_sf/"):
		return path[1:] + frag
	}
	// 控制台、选购页这些要起服务才有：预览里点了不动
	return "#"
}

// DumpForPreview 把一个渲染好的页面连同内置静态资源写到目录里，直接用浏览器打开文件就能看。
// 只给测试和本地预览用：线上页面里的资源地址是 /_sf/…，这里改成相对路径。
func DumpForPreview(dir, name string, html []byte) error {
	out := strings.ReplaceAll(string(html), `"`+AssetPrefix, `"_sf/`)
	out = strings.ReplaceAll(out, `url(`+AssetPrefix, `url(_sf/`)
	out = rePreviewHref.ReplaceAllStringFunc(out, func(m string) string {
		return `href="` + previewHref(rePreviewHref.FindStringSubmatch(m)[1]) + `"`
	})
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(out), 0o644); err != nil {
		return err
	}
	assetOnce.Do(loadAssets)
	for rel, a := range assets {
		p := filepath.Join(dir, "_sf", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, a.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
