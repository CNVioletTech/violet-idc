package updater

// 管理端检查更新接口给前端的字段（新控制台后台「新版本发布」弹窗、在线更新页靠它们显示）：
//
//	GET /api/v1/admin/update/check → data.info / data.latest 里原样带着授权服务器给的
//	published_at（发布时间）、security（安全补发）、notes（更新说明全文，含「—— 以下是」之后的历史）；
//	GET /api/v1/admin/update/badge → product_update、latest_version（弹窗先看它，有新版本才去问 check）。
//
// 假的授权服务器照授权服务器 internal/httpapi/update.go 的 answerUpdate 回（字段名、时间格式一样），
// 更新说明用 2.5.0.3 线上发布记录的原文。不起端口（这个环境连不上测试自己起的 TCP 服务）：
// 假服务器是真的 http.Server，挂在内存里的 net.Pipe 上，请求照样走 selfupdate.Checker 的真代码。

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/selfupdate"

	"github.com/bytedance/sonic"
	hconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

// fakeRelease 授权服务器上的一条已发布记录。
type fakeRelease struct {
	version, notes, publishedAt, minVersion string
	security                                bool
}

// fakeAuthServer 照 answerUpdate 回：客户端版本比发布记录旧就给整条记录，否则 has_update=false。
func fakeAuthServer(rel fakeRelease, seen *[]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		*seen = append(*seen, r.URL.Path+"?version="+q.Get("version"))
		body := map[string]any{"ok": true, "kind": "product", "slug": "", "channel": q.Get("channel"), "edition": q.Get("edition")}
		cur := q.Get("version")
		if selfupdate.Compare(rel.version, cur) <= 0 {
			body["has_update"] = false
		} else {
			for k, v := range map[string]any{
				"has_update": true, "version": rel.version,
				"url":    "https://auth.test/dl/smart-" + rel.version + ".tar.gz",
				"sha256": strings.Repeat("ab", 32), "signature": "",
				"notes": rel.notes, "min_version": rel.minVersion,
				"blocked":      rel.minVersion != "" && selfupdate.Compare(cur, rel.minVersion) < 0,
				"published_at": rel.publishedAt,
				"package":      "smart-" + rel.version, "security": rel.security, "switch_edition": false,
			} {
				body[k] = v
			}
		}
		raw, _ := sonic.Marshal(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
}

// pipeListener 不占端口的监听：每次「拨号」给一对 net.Pipe，另一头交给 http.Server。
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { close(l.done); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.UnixAddr{Name: "pipe", Net: "pipe"} }

func (l *pipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.conns <- c2:
		return c1, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// useUpdateServer 让程序连更新服务器的请求都交给 h（真的 http.Server，只是不走网络）；当前程序版本是 cur。
func useUpdateServer(t *testing.T, h http.Handler, cur string) {
	t.Helper()
	l := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()

	oldTr, oldCfg := http.DefaultTransport, globals.Cfg
	// selfupdate.NewChecker 用的是 DefaultTransport 的克隆（httpx.NoKeepAliveTransport），
	// 克隆会带上这里的拨号函数。不走代理（本机配了代理环境变量时会把请求送去代理）；
	// 拨上来的连接直接当作已经握好手的 TLS 连接用，里面跑的是明文 HTTP/1.1。
	tr := oldTr.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = l.dial
	tr.DialTLSContext = l.dial
	http.DefaultTransport = tr
	globals.Cfg = &config.Config{
		// local：测试构建没注入发布公钥，只告警不拦（和 selfupdate/check_edition_test.go 一样）
		Project: config.ProjectConfig{Version: cur, Env: "local"},
		License: config.LicenseConfig{ServerURL: "https://auth.test", Product: "smart"},
		Update:  config.UpdateConfig{Channel: "stable"},
	}
	badgeMu.Lock()
	badgeCache = badgeInfo{}
	badgeMu.Unlock()
	t.Cleanup(func() {
		http.DefaultTransport, globals.Cfg = oldTr, oldCfg
		_ = srv.Close()
		badgeMu.Lock()
		badgeCache = badgeInfo{}
		badgeMu.Unlock()
	})
}

func getJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	r := route.NewEngine(hconfig.NewOptions(nil))
	r.GET("/api/v1/admin/update/check", Check)
	r.GET("/api/v1/admin/update/badge", Badge)
	w := ut.PerformRequest(r, http.MethodGet, path, nil)
	resp := w.Result()
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("%s: HTTP %d %s", path, resp.StatusCode(), resp.Body())
	}
	var out struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	if err := sonic.Unmarshal(resp.Body(), &out); err != nil || !out.Success {
		t.Fatalf("%s: 返回不对 %v %s", path, err, resp.Body())
	}
	return out.Data
}

func notes2503(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/notes-2.5.0.3-pro.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCheckPassesPublishedAtSecurityNotes(t *testing.T) {
	notes := notes2503(t)
	var seen []string
	useUpdateServer(t, fakeAuthServer(fakeRelease{
		version: "2.5.0.3", notes: notes, publishedAt: "2026-12-04 10:03:42", security: true,
	}, &seen), "2.5.0.2")

	data := getJSON(t, "/api/v1/admin/update/check")
	if data["version"] != "2.5.0.2" || data["enabled"] != true {
		t.Fatalf("当前版本 / enabled 不对: %v", data)
	}
	for _, key := range []string{"info", "latest"} {
		info, _ := data[key].(map[string]any)
		if info == nil {
			t.Fatalf("没有 %s: %v", key, data)
		}
		if info["has_update"] != true || info["version"] != "2.5.0.3" {
			t.Fatalf("%s 的版本不对: %v", key, info)
		}
		if info["published_at"] != "2026-12-04 10:03:42" {
			t.Fatalf("%s.published_at 没原样带给前端: %v", key, info["published_at"])
		}
		if info["security"] != true {
			t.Fatalf("%s.security（安全补发）没带给前端: %v", key, info["security"])
		}
		// 全文原样，包括「—— 以下是 2.5.0.2 的内容 ——」之后的历史（在线更新页的完整更新日志要用）
		got, _ := info["notes"].(string)
		if got != notes {
			t.Fatalf("%s.notes 没原样带给前端，长度 %d，应为 %d", key, len(got), len(notes))
		}
		if !strings.Contains(got, "—— 以下是 2.5.0.2 的内容 ——") {
			t.Fatalf("%s.notes 丢了历史部分", key)
		}
	}
	// 有新版本时只问一次授权服务器
	if len(seen) != 1 {
		t.Fatalf("应只问一次授权服务器: %v", seen)
	}
}

func TestCheckSecurityFalseStaysFalsy(t *testing.T) {
	var seen []string
	useUpdateServer(t, fakeAuthServer(fakeRelease{
		version: "2.5.0.3", notes: "【问题修复】\n1. 修好了。", publishedAt: "2026-12-04 10:03:42",
	}, &seen), "2.5.0.2")
	info := getJSON(t, "/api/v1/admin/update/check")["info"].(map[string]any)
	// security 是 omitempty：不是安全补发时不带这个键，前端按「没有」= 否处理
	if v, ok := info["security"]; ok && v != false {
		t.Fatalf("不是安全补发时 security 应为空或 false: %v", v)
	}
	if info["published_at"] != "2026-12-04 10:03:42" || info["notes"] != "【问题修复】\n1. 修好了。" {
		t.Fatalf("发布时间 / 更新说明不对: %v", info)
	}
}

func TestCheckAlreadyLatestStillGivesLatestNotes(t *testing.T) {
	notes := notes2503(t)
	var seen []string
	useUpdateServer(t, fakeAuthServer(fakeRelease{
		version: "2.5.0.3", notes: notes, publishedAt: "2026-12-04 10:03:42", security: true,
	}, &seen), "2.5.0.3")
	data := getJSON(t, "/api/v1/admin/update/check")
	info := data["info"].(map[string]any)
	if info["has_update"] != false {
		t.Fatalf("已是最新时 has_update 应为 false: %v", info)
	}
	latest, _ := data["latest"].(map[string]any)
	if latest == nil || latest["version"] != "2.5.0.3" || latest["notes"] != notes ||
		latest["published_at"] != "2026-12-04 10:03:42" || latest["security"] != true {
		t.Fatalf("已是最新时 latest 应带这一版的说明、发布时间、安全补发: %v", latest)
	}
	// 第二次是以 0.0.0 去问的（拿通道里最新那一条的说明）
	if len(seen) != 2 || !strings.HasSuffix(seen[1], "version=0.0.0") {
		t.Fatalf("应先按当前版本问、再以 0.0.0 问一次: %v", seen)
	}
}

func TestBadgeTellsPopupWhichVersion(t *testing.T) {
	var seen []string
	useUpdateServer(t, fakeAuthServer(fakeRelease{
		version: "2.5.0.3", notes: "【问题修复】\n1. 修好了。", publishedAt: "2026-12-04 10:03:42",
	}, &seen), "2.5.0.2")
	b := getJSON(t, "/api/v1/admin/update/badge")
	if b["product_update"] != true || b["latest_version"] != "2.5.0.3" || b["version"] != "2.5.0.2" {
		t.Fatalf("角标应说有新版本 2.5.0.3: %v", b)
	}
	// 15 分钟内再问不再连授权服务器
	n := len(seen)
	_ = getJSON(t, "/api/v1/admin/update/badge")
	if len(seen) != n {
		t.Fatalf("角标应走缓存: %v", seen)
	}
}

func TestBadgeBlockedIsNotProductUpdate(t *testing.T) {
	var seen []string
	useUpdateServer(t, fakeAuthServer(fakeRelease{
		version: "2.5.0.3", notes: "x", publishedAt: "2026-12-04 10:03:42", minVersion: "2.5.0.0",
	}, &seen), "2.4.0.1")
	b := getJSON(t, "/api/v1/admin/update/badge")
	// 版本过低不能直升：角标不报「有新版本」，弹窗也就不弹（在线更新页会说明要先升到哪个版本）
	if b["product_update"] != false || b["latest_version"] != "2.5.0.3" {
		t.Fatalf("版本过低时 product_update 应为 false: %v", b)
	}
}

// performCheck 调一次检查更新接口，返回原始响应体（不要求成功）。
func performCheck() []byte {
	r := route.NewEngine(hconfig.NewOptions(nil))
	r.GET("/api/v1/admin/update/check", Check)
	return ut.PerformRequest(r, http.MethodGet, "/api/v1/admin/update/check", nil).Result().Body()
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
