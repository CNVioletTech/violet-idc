package oem_webhook

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 回调地址由下游自己填，不校验就是一个现成的 SSRF：
// 填云厂商元数据地址能读到主机凭证，填 127.0.0.1 能打上游自己的内部接口。
func TestCheckURL_RejectsInternalTargets(t *testing.T) {
	bad := []string{
		"http://169.254.169.254/latest/meta-data/", // 云元数据
		"http://127.0.0.1:3002/api/v1/admin/login", // 环回
		"http://10.0.0.5/hook",                     // 私有段
		"http://192.168.1.1/hook",                  // 私有段
		"http://172.16.0.9/hook",                   // 私有段
		"http://0.0.0.0/hook",                      // 未指定地址
		"http://100.100.100.200/latest/meta-data/", // 阿里云元数据（RFC6598）
		"ftp://198.51.100.7/x",                     // 非 http(s)
		"http:///nohost",                           // 缺主机名
		"not a url at all",
	}
	for _, u := range bad {
		if err := checkURL(context.Background(), u); err == nil {
			t.Errorf("应当拒绝但放行了: %s", u)
		}
	}
}

// 用字面公网 IP 而不是域名：CI/沙箱的 DNS 可能把所有域名解析到内网地址，
// 那样这个用例会假失败。
func TestCheckURL_AcceptsPublic(t *testing.T) {
	for _, u := range []string{"https://8.8.8.8/hook", "http://198.51.100.7:9000/cb"} {
		if err := checkURL(context.Background(), u); err != nil {
			t.Errorf("应当放行却拒绝了 %s: %v", u, err)
		}
	}
}

// 自建部署里上下游常在同一内网，需要一个显式开关；
// 但它必须是默认关闭的，开了就等于放弃 SSRF 防护。
func TestCheckURL_PrivateAllowedByEnv(t *testing.T) {
	if err := checkURL(context.Background(), "http://127.0.0.1:18899/hook"); err == nil {
		t.Fatal("默认必须拒绝内网地址")
	}
	t.Setenv(allowPrivateEnv, "true")
	if err := checkURL(context.Background(), "http://127.0.0.1:18899/hook"); err != nil {
		t.Fatalf("开关打开后应放行: %v", err)
	}
	os.Unsetenv(allowPrivateEnv)
}

func TestSubscribed(t *testing.T) {
	cases := []struct {
		events, event string
		want          bool
	}{
		{"*", EventInstanceActivated, true},
		{"", EventInstanceActivated, true}, // 空串按全订，不能因为漏配就一条都不发
		{"instance.activated", EventInstanceActivated, true},
		{"instance.activated,instance.expiring", EventInstanceExpiring, true},
		{" instance.activated , instance.expiring ", EventInstanceExpiring, true},
		{"instance.activated", EventInstanceSuspended, false},
		{"instance", EventInstanceActivated, false}, // 前缀不算命中
	}
	for _, c := range cases {
		if got := subscribed(c.events, c.event); got != c.want {
			t.Errorf("subscribed(%q, %q) = %v, want %v", c.events, c.event, got, c.want)
		}
	}
}

// isPrivate 的判定必须覆盖 net.IP.IsPrivate() 漏掉的保留段。
// 100.64.0.0/10 是这里最要命的一段：阿里云元数据服务在 100.100.100.200，
// 用标准库判定时它会被当成公网 IP 原样放行，一个回调地址就能读走 RAM role 凭据。
func TestIsPrivate_CoversReservedRanges(t *testing.T) {
	blocked := []string{
		"100.100.100.200", "100.64.0.1", "100.127.255.254", // RFC6598
		"192.0.0.1", "192.0.0.192", // IETF 协议专用
		"198.18.0.1", "198.19.255.255", // 基准测试网段
		"240.0.0.1", "255.255.255.255", // 保留段 / 广播
		"224.0.0.1", "239.255.255.250", "ff02::1", // 组播
		"64:ff9b::7f00:1", // NAT64 包裹的 127.0.0.1
		"2002:7f00:1::1",  // 6to4 包裹的 127.0.0.1
		// 原本就该拦住的（防回归）
		"127.0.0.1", "10.0.0.5", "192.168.1.1", "172.16.0.9",
		"169.254.169.254", "0.0.0.0",
		"::1", "fd00::1", "fe80::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("用例地址写错了: %s", s)
		}
		if !isPrivate(ip) {
			t.Errorf("应当拦截却放行了: %s", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "198.51.100.7", "203.0.113.9", "100.63.255.255", "100.128.0.1"} {
		if isPrivate(net.ParseIP(s)) {
			t.Errorf("公网地址被误拦: %s", s)
		}
	}
}

// DNS rebinding：校验时解析出公网 IP、发请求时同一个域名解析成 127.0.0.1。
// 修复后连接只会落到**校验时**那个 IP 上，本地服务一次都不该被命中。
func TestDeliver_PinsValidatedIP(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))

	var calls atomic.Int32
	orig := lookupIPAddr
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		// 第一次（校验）给公网地址，之后（若还会再解析）翻脸给环回
		if calls.Add(1) == 1 {
			return []net.IPAddr{{IP: net.ParseIP("203.0.113.9")}}, nil
		}
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	defer func() { lookupIPAddr = orig }()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	code, err := deliver(ctx, "http://rebind.example.com:"+port+"/hook", "secret", EventOrderPaid, 1, `{"a":1}`)
	if err == nil {
		t.Fatalf("请求本不该成功（钉住的是 203.0.113.9），却拿到状态码 %d", code)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("本地服务被命中 %d 次：二次解析仍然生效，IP 没有被钉死", n)
	}
}

// 反过来：解析结果本身就是环回时，校验阶段就该拒绝，连请求都不发。
func TestDeliver_RejectsPrivateResolution(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))

	orig := lookupIPAddr
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	defer func() { lookupIPAddr = orig }()

	if _, err := deliver(context.Background(), "http://evil.example.com:"+port+"/hook",
		"secret", EventOrderPaid, 1, `{}`); err == nil {
		t.Fatal("解析到环回地址必须拒绝")
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("本地服务被命中 %d 次", n)
	}
}

// 校验通过后 IP 被钉死，但请求本身照常发得出去（别把正常投递也一起挡了）。
func TestDeliver_DeliversWhenResolutionIsAllowed(t *testing.T) {
	var gotSign, gotEvent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSign.Store(r.Header.Get("X-Smart-Sign"))
		gotEvent.Store(r.Header.Get("X-Smart-Event"))
		w.WriteHeader(202)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))

	orig := lookupIPAddr
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	defer func() { lookupIPAddr = orig }()
	t.Setenv(allowPrivateEnv, "true") // 自建内网部署：显式放行内网目标

	code, err := deliver(context.Background(), "http://inner.example.com:"+port+"/hook",
		"secret", EventOrderPaid, 7, `{"x":1}`)
	if err != nil || code != 202 {
		t.Fatalf("投递应当成功: code=%d err=%v", code, err)
	}
	if s, _ := gotSign.Load().(string); s == "" {
		t.Error("签名头丢了")
	}
	if e, _ := gotEvent.Load().(string); e != EventOrderPaid {
		t.Errorf("事件名不对: %q", e)
	}
}
