package httpx

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 第一次超时、第二次成功：正是"CDN 里挑中半死节点"的形状。
func TestDoRetry_SecondAttemptSucceeds(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			time.Sleep(300 * time.Millisecond) // 让客户端超时
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := &http.Client{Timeout: 100 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := DoRetry(c, req, 3)
	if err != nil {
		t.Fatalf("重试后仍失败: %v", err)
	}
	resp.Body.Close()
	if n < 2 {
		t.Fatalf("应该重试过, 服务端只收到 %d 次", n)
	}
}

// 带请求体（授权激活是 POST）时，重试必须重放完整的请求体。
func TestDoRetry_ReplaysBody(t *testing.T) {
	var n int
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		buf := new(bytes.Buffer)
		buf.ReadFrom(r.Body)
		got = append(got, buf.String())
		if n == 1 {
			time.Sleep(300 * time.Millisecond)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := &http.Client{Timeout: 100 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}}
	req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader([]byte(`{"license_id":"x"}`)))
	resp, err := DoRetry(c, req, 3)
	if err != nil {
		t.Fatalf("重试后仍失败: %v", err)
	}
	resp.Body.Close()
	for i, b := range got {
		if b != `{"license_id":"x"}` {
			t.Errorf("第 %d 次收到的请求体不完整: %q", i+1, b)
		}
	}
}

// 服务器给了响应（哪怕 500）就不该重试：那是对端的判断，重试只会放大它的负载。
func TestDoRetry_NoRetryOnServerError(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := DoRetry(&http.Client{}, req, 3)
	if err != nil {
		t.Fatalf("不该返回错误: %v", err)
	}
	resp.Body.Close()
	if n != 1 {
		t.Fatalf("5xx 不该重试, 服务端收到 %d 次", n)
	}
}

// 调用方取消时立刻停手，不要把剩下的重试跑完。
func TestDoRetry_StopsOnCanceledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	start := time.Now()
	if _, err := DoRetry(&http.Client{Timeout: time.Second}, req, 5); err == nil {
		t.Fatal("应当返回错误")
	} else if !errors.Is(err, context.DeadlineExceeded) && time.Since(start) > 900*time.Millisecond {
		t.Fatalf("取消后仍在重试，耗时 %v", time.Since(start))
	}
}

// 克隆默认 Transport 而不是新起一个：代理配置丢了的话，
// 只在"必须走代理才能出网"的客户环境里才会暴露，而那时已经装到现场了。
func TestNoKeepAliveTransport_KeepsDefaults(t *testing.T) {
	tr := NoKeepAliveTransport()
	if !tr.DisableKeepAlives {
		t.Error("应关闭连接复用")
	}
	if tr.Proxy == nil {
		t.Error("丢了 Proxy：客户机器上的 HTTP_PROXY/HTTPS_PROXY 会被忽略")
	}
	if tr.TLSHandshakeTimeout == 0 {
		t.Error("丢了 TLS 握手超时")
	}
	// 不能影响全局默认 Transport
	if http.DefaultTransport.(*http.Transport).DisableKeepAlives {
		t.Error("改到全局 DefaultTransport 上了")
	}
}
