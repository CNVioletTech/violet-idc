package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"Printf/backend_template/biz/middleware"

	"github.com/cloudwego/hertz/pkg/app"
	hertzserver "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/hertz-contrib/cors"
)

// 站点自己列了跨域允许的请求头时，要把 X-Smart-Actor 补进去；写了 * 或已经列了的不动。
func TestCorsAllowHeaders(t *testing.T) {
	if got := corsAllowHeaders([]string{"*"}); !slices.Equal(got, []string{"*"}) {
		t.Fatalf("* 不用补: %v", got)
	}
	own := []string{"Content-Type", "X-Requested-With"}
	got := corsAllowHeaders(own)
	if !slices.Equal(got, []string{"Content-Type", "X-Requested-With", middleware.ActorHeader}) {
		t.Fatalf("自己列了清单的要补上: %v", got)
	}
	if len(own) != 2 {
		t.Fatalf("不能改到配置本身: %v", own)
	}
	listed := []string{"Content-Type", " x-smart-actor "}
	if got := corsAllowHeaders(listed); !slices.Equal(got, listed) {
		t.Fatalf("已经列了的不重复加: %v", got)
	}
	if got := corsAllowHeaders(nil); !slices.Equal(got, []string{middleware.ActorHeader}) {
		t.Fatalf("空清单也补上: %v", got)
	}
}

// 跨域暴露的响应头要把 X-Smart-Actor-Mismatch 补进去，让 Blob 下载 409 时浏览器也能读到该头。
func TestCorsExposeHeaders(t *testing.T) {
	if got := corsExposeHeaders([]string{"*"}); !slices.Equal(got, []string{"*"}) {
		t.Fatalf("* 不用补: %v", got)
	}
	own := []string{"Content-Length"}
	got := corsExposeHeaders(own)
	if !slices.Equal(got, []string{"Content-Length", middleware.ActorMismatchHeader}) {
		t.Fatalf("默认清单要补上 X-Smart-Actor-Mismatch: %v", got)
	}
	if len(own) != 1 {
		t.Fatalf("不能改到配置本身: %v", own)
	}
	listed := []string{"Content-Length", " x-smart-actor-mismatch "}
	if got := corsExposeHeaders(listed); !slices.Equal(got, listed) {
		t.Fatalf("已经列了的不重复加: %v", got)
	}
	if got := corsExposeHeaders(nil); !slices.Equal(got, []string{middleware.ActorMismatchHeader}) {
		t.Fatalf("空清单也补上: %v", got)
	}
}

// 端到端验证：经过与 server.New 相同的 CORS 配置，跨域响应的 Access-Control-Expose-Headers 含 X-Smart-Actor-Mismatch。
func TestCorsExposeHeaders_InHertzMiddleware(t *testing.T) {
	h := hertzserver.Default()
	h.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"https://console.example.com"},
		AllowMethods:     []string{"GET", "POST"},
		AllowHeaders:     corsAllowHeaders([]string{"Content-Type", "X-Requested-With"}),
		ExposeHeaders:    corsExposeHeaders([]string{"Content-Length"}),
		AllowCredentials: true,
	}))
	h.GET("/download", func(_ context.Context, c *app.RequestContext) {
		c.Header(middleware.ActorMismatchHeader, "1")
		c.String(http.StatusConflict, "mismatch")
	})

	w := ut.PerformRequest(h.Engine, "GET", "/download", nil,
		ut.Header{Key: "Origin", Value: "https://console.example.com"},
	)
	if w.Code != http.StatusConflict {
		t.Fatalf("期望 409，实际 %d", w.Code)
	}
	expose := w.Header().Get("Access-Control-Expose-Headers")
	if !strings.Contains(strings.ToLower(expose), strings.ToLower(middleware.ActorMismatchHeader)) {
		t.Fatalf("Access-Control-Expose-Headers 缺少 %s，实际 %q", middleware.ActorMismatchHeader, expose)
	}
}
