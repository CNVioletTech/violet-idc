package provisioner

// Smart 进货插件的机器操作（#127）里，两套真站对不出来的情况：上游版本旧、上游的上游只给控制台网页、
// 重装失败 / 等不到结果。假上游在进程内，不连任何真实上游。两套站连起来的用例在 zjmfcompat 包。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// vmUpstream 按「方法 路径」给固定回包，没登记的一律 404（老版本上游就是这样）。
func vmUpstream(t *testing.T, routes map[string]func(body map[string]any) (int, any)) (*upstreamPlugin, *[]string) {
	t.Helper()
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		k := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/open/v1/instances/501")
		*calls = append(*calls, strings.TrimSpace(k+" "+string(raw)))
		h, ok := routes[k]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`404 page not found`))
			return
		}
		var body map[string]any
		_ = sonic.Unmarshal(raw, &body)
		status, data := h(body)
		resp := map[string]any{"code": 10000, "success": true, "data": data}
		if status != 200 {
			resp = map[string]any{"code": status, "success": false, "message": fmt.Sprint(data)}
		}
		if status < 1000 {
			w.WriteHeader(status)
		}
		b, _ := sonic.Marshal(resp)
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return newTestUpstream(srv.URL), calls
}

func fixed(data any) func(map[string]any) (int, any) {
	return func(map[string]any) (int, any) { return 200, data }
}

var up501 = plugin.ResourceRef{ExternalID: "501"}

func TestUpstreamVM_OldUpstream(t *testing.T) {
	p, _ := vmUpstream(t, map[string]func(map[string]any) (int, any){
		"GET ": fixed(map[string]any{"id": 501, "status": 1, "expire_at": "2027-01-01 00:00:00", "extra": map[string]any{
			"access": map[string]any{"main_ip": "203.0.113.5", "username": "root", "password": "Boot12345", "panel_url": "https://panel.example.com", "vmid": 9}}}),
	})
	ctx := context.Background()
	if caps, _ := p.InstanceCapabilities(ctx, up501); len(caps) != 0 {
		t.Errorf("老上游应当什么都不支持：%v", caps)
	}
	st, err := p.QueryStatus(ctx, up501)
	if err != nil || st.Status != "running" || st.UpstreamExpiry == nil {
		t.Errorf("老上游的状态应照旧：%+v %v", st, err)
	}
	info, err := p.Describe(ctx, up501)
	if err != nil || info.PowerStatus != plugin.PowerOn || info.UpstreamExpiry == nil {
		t.Fatalf("老上游的资料应照旧能拉：%+v %v", info, err)
	}
	// 老上游只有开通时那份，每次同步都写会盖掉后来改过的密码和手填的资料
	if len(info.Access) != 0 {
		t.Errorf("取不到现值时不该更新接入信息：%v", info.Access)
	}
	if err := p.Power(ctx, up501, plugin.PowerStop); err == nil || !strings.Contains(err.Error(), "上游版本过旧") {
		t.Errorf("老上游应说明不支持：%v", err)
	}
	if _, err := p.ConsoleTarget(ctx, up501); err == nil {
		t.Error("老上游没有控制台接口")
	}
}

func TestUpstreamVM_ErrorsAreReadable(t *testing.T) {
	p, _ := vmUpstream(t, map[string]func(map[string]any) (int, any){
		"POST /power": func(map[string]any) (int, any) { return 403, "scope denied: requires manage" },
		"POST /reset-password": func(b map[string]any) (int, any) {
			if b["confirm"] != "RESET" {
				return 400, "缺确认串"
			}
			return 68203, "实例当前状态不能操作"
		},
		"POST /console": func(map[string]any) (int, any) { return 502, "<html>bad gateway up.example.com</html>" },
	})
	err := p.Power(context.Background(), up501, plugin.PowerStart)
	if err == nil || !strings.Contains(err.Error(), "管理资源") {
		t.Errorf("缺权限要说清楚：%v", err)
	}
	if _, err = p.SetPassword(context.Background(), up501, "K0abCD12xyz"); err == nil || err.Error() != "实例当前状态不能操作" {
		t.Errorf("上游的原话应原样带到、不带接口路径：%v", err)
	}
	// 网关报错、连不上：不带上游地址、接口路径和上游实例号
	_, gw := p.ConsoleTarget(context.Background(), up501)
	down := newTestUpstream("http://127.0.0.1:1").Power(context.Background(), up501, plugin.PowerStart)
	for _, err := range []error{gw, down} {
		if err == nil || strings.ContainsAny(err.Error(), "/<") || strings.Contains(err.Error(), "501") || !strings.Contains(err.Error(), "稍后再试") {
			t.Errorf("连不上上游的说法：%v", err)
		}
	}
}

// 重装后取资料：只要给客户看的那几项。
func TestUpstreamVM_Describe(t *testing.T) {
	p, _ := vmUpstream(t, map[string]func(map[string]any) (int, any){
		"GET ": fixed(map[string]any{"status": 1, "extra": map[string]any{
			"access": map[string]any{"username": "root", "password": "Boot12345", "panel_url": "https://panel.example.com", "vmid": 9}}}),
		"GET /host": fixed(map[string]any{"main_ip": "203.0.113.5", "password": "Now12345", "power_status": "off", "panel_url": "https://panel.example.com"}),
	})
	info, err := p.Describe(context.Background(), up501)
	if err != nil || info.PowerStatus != plugin.PowerOff {
		t.Fatalf("%+v %v", info, err)
	}
	if a := info.Access; a["main_ip"] != "203.0.113.5" || a["username"] != "root" || a["password"] != "Now12345" || a["panel_url"] != nil || a["vmid"] != nil {
		t.Errorf("接入信息：%v", a)
	}
}

func TestUpstreamVM_Console(t *testing.T) {
	ret := ""
	p, _ := vmUpstream(t, map[string]func(map[string]any) (int, any){
		"POST /console": func(map[string]any) (int, any) { return 200, map[string]any{"console_url": ret} },
	})
	tok := strings.Repeat("ab", 24)
	ret = "/console/novnc/console.html?name=x&password=a%2Bb&token=" + tok
	got, err := p.ConsoleTarget(context.Background(), up501)
	if err != nil || !strings.HasPrefix(got.URL, "ws://127.0.0.1:") || !strings.HasSuffix(got.URL, "/api/v1/console/ws/"+tok) || got.Password != "a+b" || got.PageURL != "" {
		t.Errorf("%+v %v", got, err)
	}
	ret = "https://vnc.example.com/page?x=1"
	if got, err = p.ConsoleTarget(context.Background(), up501); err != nil || got.PageURL != ret || got.URL != "" {
		t.Errorf("上游只给网页时应原样打开：%+v %v", got, err)
	}
	for _, bad := range []string{"", "javascript:alert(1)", "/console/novnc/console.html", "/x?token=../../admin", "ftp://vnc.example.com/"} {
		ret = bad
		if got, err := p.ConsoleTarget(context.Background(), up501); err == nil {
			t.Errorf("%q 不该当成控制台地址：%+v", bad, got)
		}
	}
}

func TestUpstreamVM_Reinstall(t *testing.T) {
	poll, wait := upstreamReinstallPoll, upstreamReinstallWait
	upstreamReinstallPoll, upstreamReinstallWait = 5*time.Millisecond, 300*time.Millisecond
	defer func() { upstreamReinstallPoll, upstreamReinstallWait = poll, wait }()

	reads, accepted := 0, true
	inst := func(int) (int, any) { return 200, map[string]any{"status": 0} }
	p, calls := vmUpstream(t, map[string]func(map[string]any) (int, any){
		"POST /reinstall": func(b map[string]any) (int, any) {
			if b["confirm"] != "REINSTALL" || b["async"] != true || b["image_id"] != "9001" {
				return 400, "参数不对"
			}
			if !accepted {
				return 200, map[string]any{"access": map[string]any{"password": "Sync12345"}}
			}
			return 200, map[string]any{"accepted": true}
		},
		"GET ":      func(map[string]any) (int, any) { reads++; return inst(reads) },
		"GET /host": fixed(map[string]any{"main_ip": "203.0.113.9", "extra_ips": []string{"203.0.113.10"}, "password": "New12345", "power_status": "on", "port": 22}),
	})
	run := func() (*plugin.ProvisionResult, error) {
		reads = 0
		return p.Reinstall(context.Background(), up501, "9001", plugin.ProvisionRequest{})
	}
	// 中间读失败一次也不要紧
	inst = func(n int) (int, any) {
		switch n {
		case 1:
			return 200, map[string]any{"status": 0, "extra": map[string]any{"reinstalling_at": "x"}}
		case 2:
			return 502, "bad gateway"
		}
		return 200, map[string]any{"status": 1}
	}
	res, err := run()
	if err != nil || res.ExternalID != "501" || res.AccessInfo["password"] != "New12345" || res.AccessInfo["power_status"] != nil || reads != 3 {
		t.Errorf("%+v %v 读了 %d 次", res, err, reads)
	}
	inst = func(int) (int, any) {
		return 200, map[string]any{"status": 0, "extra": map[string]any{"reinstall_failed": true}}
	}
	if _, err = run(); err == nil || !strings.Contains(err.Error(), "重装系统失败") {
		t.Errorf("上游失败：%v", err)
	}
	inst = func(int) (int, any) { return 200, map[string]any{"status": 2} }
	if _, err = run(); err == nil || !strings.Contains(err.Error(), "被上游暂停") {
		t.Errorf("上游停机：%v", err)
	}
	accepted, *calls = false, nil
	if res, err = run(); err != nil || res.AccessInfo["password"] != "Sync12345" || len(*calls) != 1 {
		t.Errorf("同步做完的上游不用再等：%+v %v %v", res, err, *calls)
	}
	// 放最后：到点时可能还有一次查询在路上，假上游会晚一点才记下它，混进后面的断言
	accepted = true
	inst = func(int) (int, any) { return 200, map[string]any{"status": 0} }
	if _, err = run(); !errors.Is(err, plugin.ErrReinstallUnsettled) {
		t.Errorf("一直没结果，应留给对账任务跟进：%v", err)
	}
}

// 提交重装没得到肯定的答复：看一眼上游那台机器再下结论，不直接当失败。
func TestUpstreamVM_ReinstallRefused(t *testing.T) {
	poll, wait := upstreamReinstallPoll, upstreamReinstallWait
	upstreamReinstallPoll, upstreamReinstallWait = 5*time.Millisecond, 5*time.Second
	defer func() { upstreamReinstallPoll, upstreamReinstallWait = poll, wait }()
	busy := map[string]any{"status": 0, "extra": map[string]any{"reinstalling_at": "x"}}
	running := map[string]any{"status": 1}
	broken := map[string]any{"status": 0, "extra": map[string]any{"reinstall_failed": true}}

	for _, c := range []struct {
		name  string
		post  int              // 提交重装的回应
		reads []map[string]any // 依次读到的实例；nil = 读不到；读完停在最后一个
		want  error            // nil = 装好；其它按 errors.Is
		locks bool             // 普通失败
	}{
		{name: "网关超时、其实在装", post: 504, reads: []map[string]any{busy, busy, running}},
		{name: "网关超时、晚一点才开始", post: 504, reads: []map[string]any{running, busy, running}},
		{name: "网关超时、没动手", post: 504, reads: []map[string]any{running}, want: plugin.ErrReinstallNotStarted},
		{name: "明确拒绝、机器好好的", post: 429, reads: []map[string]any{running}, want: plugin.ErrReinstallNotStarted},
		{name: "提交和查看都没成", post: 502, reads: []map[string]any{nil}, want: plugin.ErrReinstallUnsettled},
		{name: "上游装坏了", post: 68205, reads: []map[string]any{broken}, locks: true},
	} {
		n := 0
		p, _ := vmUpstream(t, map[string]func(map[string]any) (int, any){
			"POST /reinstall": func(map[string]any) (int, any) { return c.post, "节点忙" },
			"GET ": func(map[string]any) (int, any) {
				i := min(n, len(c.reads)-1)
				n++
				if c.reads[i] == nil {
					return 502, "bad gateway"
				}
				return 200, c.reads[i]
			},
			"GET /host": fixed(map[string]any{"password": "New12345"}),
		})
		res, err := p.Reinstall(context.Background(), up501, "9001", plugin.ProvisionRequest{})
		switch {
		case c.locks:
			if err == nil || errors.Is(err, plugin.ErrReinstallNotStarted) || errors.Is(err, plugin.ErrReinstallUnsettled) {
				t.Errorf("%s：应按失败处理：%v", c.name, err)
			}
		case c.want == nil:
			if err != nil || res.AccessInfo["password"] != "New12345" {
				t.Errorf("%s：应等到装好：%+v %v", c.name, res, err)
			}
		case !errors.Is(err, c.want):
			t.Errorf("%s：想要 %v，得到 %v", c.name, c.want, err)
		}
	}
}
