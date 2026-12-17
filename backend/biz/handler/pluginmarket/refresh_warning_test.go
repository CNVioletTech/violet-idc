package pluginmarket

// 联调问题 #5：插件市场点「刷新」时顺带回连授权服务器。授权被吊销（服务器连得上、明确拒绝）时，
// 原来一律说「未能连上授权服务器」，还和「插件市场暂时不可达」挂在同一条 warning 里——目录其实是新拉的。
// 现在分开：被拒说被拒（放 license_warning），连不上才说连不上，没激活不提示；warning 只管目录。

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/market"
)

func TestRefreshWarningTellsRejectedFromUnreachable(t *testing.T) {
	logged := 0
	logf := func(error) { logged++ }

	if w := refreshWarning(nil, logf); w != "" {
		t.Fatalf("成功不提示: %q", w)
	}
	if w := refreshWarning(license.ErrNotActivated, logf); w != "" {
		t.Fatalf("没激活没什么可刷新的，不提示: %q", w)
	}

	for _, err := range []error{
		&license.RejectedError{Message: "授权已被吊销。", Revoked: true},
		&license.RejectedError{Message: "域名与授权不符"},
	} {
		w := refreshWarning(err, logf)
		if !strings.Contains(w, "授权服务器拒绝了本站的授权") || !strings.Contains(w, "系统授权") {
			t.Fatalf("被拒要说被拒、给去处：%q", w)
		}
		if strings.Contains(w, "连上") || strings.Contains(w, "连不上") {
			t.Fatalf("被拒不能说成连不上：%q", w)
		}
		if !strings.Contains(w, strings.TrimRight(err.Error(), "。")) || strings.Contains(w, "。）") {
			t.Fatalf("带上服务器给的原因（去掉句号再放进括号）：%q", w)
		}
	}
	if w := refreshWarning(&license.RejectedError{}, logf); !strings.Contains(w, "没有说原因") {
		t.Fatalf("服务器没给原因也要说清是被拒：%q", w)
	}

	for _, err := range []error{
		errors.New("dial tcp: i/o timeout"),
		&net.OpError{Op: "dial", Err: errors.New("connection refused")},
	} {
		if w := refreshWarning(err, logf); !strings.Contains(w, "未能连上授权服务器") {
			t.Fatalf("网络问题才说连不上：%q", w)
		}
	}
	if logged != 5 {
		t.Fatalf("失败都要记日志（不含成功、没激活），记了 %d 次", logged)
	}
}

// rejectingAuth 授权服务器连得上：回连明确说吊销，插件目录照常给（公开目录）。
type rejectingAuth struct{ fakeAuth }

func (a *rejectingAuth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/license/activate" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "revoked": true, "message": "授权已被吊销"})
		return
	}
	a.fakeAuth.ServeHTTP(w, r)
}

func TestMarketRefreshWhenLicenseRevokedSaysRejected(t *testing.T) {
	a := &rejectingAuth{}
	l := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{Handler: a, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	oldTr := http.DefaultTransport
	tr := oldTr.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext, tr.DialTLSContext = l.dial, l.dial
	http.DefaultTransport = tr
	// 市场客户端和授权管理器建的时候都克隆 DefaultTransport：两边都连到上面这个进程内的「授权服务器」
	Init(market.New("https://auth.test", "smart"))
	useLicense(t, "idc.example.com")
	http.DefaultTransport = oldTr
	t.Cleanup(func() {
		_ = srv.Close()
		client = nil
	})

	data := getMarket(t, "/api/v1/admin/plugin-market?refresh=1", "")
	lw, _ := data["license_warning"].(string)
	if !strings.Contains(lw, "授权服务器拒绝了本站的授权") || !strings.Contains(lw, "授权已被吊销") {
		t.Fatalf("license_warning 要说是被拒（带原因）：%q", lw)
	}
	if strings.Contains(lw, "未能连上") {
		t.Fatalf("授权服务器连得上，不能说成连不上：%q", lw)
	}
	if w, _ := data["warning"].(string); w != "" {
		t.Fatalf("目录是新拉的，warning（「插件市场暂时不可达」那条）应为空：%q", w)
	}
	if st := license.Global().Status(); st.State != license.StateUnavailable {
		t.Fatalf("被吊销后授权应不可用，得到 %s", st.State)
	}
	if list, _ := data["list"].([]any); len(list) != 1 {
		t.Fatalf("目录照常列出：%v", data["list"])
	}
}
