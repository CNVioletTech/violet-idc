package sitecms

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

// 冒烟 B-10：品牌主色保存成功，刷新后 bootstrap 仍回旧值。后端进程内缓存写操作即失效，
// 旧值来自浏览器 HTTP 缓存（max-age=15 + stale-while-revalidate=60）。浏览器必须每次回源。
func TestBootstrapNotStaleInBrowser(t *testing.T) {
	c := app.NewContext(0)
	writeBootstrap(context.Background(), c, []byte(`{}`))
	cc := string(c.Response.Header.Peek("Cache-Control"))
	if !strings.Contains(cc, "max-age=0") || !strings.Contains(cc, "must-revalidate") {
		t.Fatalf("浏览器必须每次回源，got %q", cc)
	}
	if strings.Contains(cc, "stale-while-revalidate") || strings.Contains(cc, "max-age=15") {
		t.Fatalf("不能让浏览器拿旧副本，got %q", cc)
	}
}

// 重建跑到一半时发生了失效：这份结果不能进缓存。
func TestBootstrapGenGuardsRebuildRace(t *testing.T) {
	gen := bootstrapGen.Load()
	InvalidateBootstrap()
	if bootstrapGen.Load() == gen {
		t.Fatal("InvalidateBootstrap 必须推进 generation，否则重建中途的失效会被吞掉")
	}
}
