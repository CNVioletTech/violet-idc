package provisioner

// #100 第 4 项（#40 调研第四节第 1 条）：魔方云插件用登录拿到的令牌、非登录请求回 401 时，清掉令牌、重登一次再重放；
// 重放后还是 401 就报「账号或密码错」。配了固定 access_token 的保持现状（原样把 401 交给调用方，不登录）。
//
// 假上游用进程内的 RoundTripper（mofangTransport）接到 http.Handler 上，不起 TCP 端口、不连任何真实上游。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bytedance/sonic"
)

// handlerTransport 把请求直接交给 http.Handler（进程内，不起 TCP 端口）。魔方云插件经 mofangTransport、
// mfapi 的客户端（V10、老财务）经 Client.Transport 用它。
type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	in := r.Clone(r.Context())
	in.RequestURI = r.URL.RequestURI()
	if in.Body == nil {
		in.Body = http.NoBody
	}
	t.h.ServeHTTP(w, in)
	resp := w.Result()
	resp.Request = r
	return resp, nil
}

// fakeMofangKick 假魔方云：每次登录发一个新令牌（tok-1、tok-2…），只认最新那个——旧令牌一律 401，
// 模拟「别处新登录把旧令牌顶掉」。badPassword=true 时登录照样成功，但发出去的令牌也不认（重放后仍 401）。
type fakeMofangKick struct {
	mu          sync.Mutex
	logins      int
	current     string
	badPassword bool
	calls       []string
}

func (f *fakeMofangKick) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tok := r.Header.Get("access-token")
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/login") {
		f.logins++
		f.current = fmt.Sprintf("tok-%d", f.logins)
		f.calls = append(f.calls, "login")
		_, _ = w.Write([]byte(`"` + f.current + `"`))
		return
	}
	var body map[string]any
	if r.Body != nil {
		_ = sonic.ConfigDefault.NewDecoder(r.Body).Decode(&body)
	}
	f.calls = append(f.calls, fmt.Sprintf("%s %s token=%s body=%v", r.Method, r.URL.Path, tok, body))
	if f.badPassword || tok != f.current {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
		return
	}
	_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"香港"}]}`))
}

// kick 别处新登录了一次：当前令牌换掉，插件手里的旧令牌作废
func (f *fakeMofangKick) kick() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins++
	f.current = fmt.Sprintf("tok-%d", f.logins)
}

func withFakeMofang(t *testing.T, f http.Handler) {
	t.Helper()
	prev := mofangTransport
	mofangTransport = handlerTransport{f}
	t.Cleanup(func() { mofangTransport = prev })
}

func TestMofangReloginOn401(t *testing.T) {
	ctx := context.Background()
	cfg := map[string]string{"base_url": "http://mofang.invalid/AbCd", "username": "admin", "password": "right"}

	t.Run("令牌被顶掉：重登一次再重放", func(t *testing.T) {
		f := &fakeMofangKick{}
		withFakeMofang(t, f)
		p := (&mofangPlugin{}).WithConfig(cfg).(*mofangPlugin)
		if _, st, err := p.httpDo(ctx, http.MethodGet, "v1/areas", nil); err != nil || st != 200 {
			t.Fatalf("第一次请求 status=%d err=%v", st, err)
		}
		f.kick()
		// 创建类请求同样重放（401 是上游在处理请求之前拒的，不会重复建机器），请求体原样带上
		data, st, err := p.httpDo(ctx, http.MethodPost, "v1/clouds", map[string]any{"hostname": "web1"})
		t.Logf("上游收到：%v", f.calls)
		if err != nil || st != 200 || !strings.Contains(string(data), "香港") {
			t.Fatalf("令牌被顶掉后应重登并重放成功，得到 status=%d err=%v body=%s", st, err, data)
		}
		if f.logins != 3 { // 第一次登录 + 别处顶号 + 重登
			t.Fatalf("应只重登一次，上游一共登录 %d 次", f.logins)
		}
		last := f.calls[len(f.calls)-1]
		if !strings.Contains(last, "POST /AbCd/v1/clouds token=tok-3") || !strings.Contains(last, "hostname:web1") {
			t.Fatalf("重放应带新令牌和原请求体，得到 %q", last)
		}
		// 新令牌缓存住了：再请求不再登录
		if _, st, err := p.httpDo(ctx, http.MethodGet, "v1/areas", nil); err != nil || st != 200 || f.logins != 3 {
			t.Fatalf("重登后的令牌应缓存复用，status=%d err=%v logins=%d", st, err, f.logins)
		}
	})

	t.Run("重放后还是 401：报账号或密码错", func(t *testing.T) {
		f := &fakeMofangKick{badPassword: true}
		withFakeMofang(t, f)
		p := (&mofangPlugin{}).WithConfig(cfg).(*mofangPlugin)
		_, _, err := p.httpDo(ctx, http.MethodGet, "v1/areas", nil)
		t.Logf("上游收到：%v；err=%v", f.calls, err)
		if err == nil || !strings.Contains(err.Error(), "账号或密码") {
			t.Fatalf("重放后仍 401 应报账号或密码错，得到 err=%v", err)
		}
		if f.logins != 2 {
			t.Fatalf("应只重登一次，上游一共登录 %d 次", f.logins)
		}
	})

	t.Run("配了固定 access_token：不登录，401 原样交给调用方", func(t *testing.T) {
		f := &fakeMofangKick{current: "fixed-ok"}
		withFakeMofang(t, f)
		fixed := map[string]string{"base_url": "http://mofang.invalid/AbCd", "access_token": "fixed-stale"}
		p := (&mofangPlugin{}).WithConfig(fixed).(*mofangPlugin)
		_, st, err := p.httpDo(ctx, http.MethodGet, "v1/areas", nil)
		if err != nil || st != http.StatusUnauthorized || f.logins != 0 {
			t.Fatalf("固定令牌应保持现状：status=401、不登录，得到 status=%d err=%v logins=%d", st, err, f.logins)
		}
	})
}
