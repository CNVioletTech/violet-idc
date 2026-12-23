package utils

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func TestPublicBaseURL(t *testing.T) {
	cases := []struct {
		host, proto, want string
	}{
		{"smart.example.com", "https", "https://smart.example.com"},
		{"smart.example.com", "", "http://smart.example.com"},
		{"smart.example.com", "HTTPS", "https://smart.example.com"},
		{"smart.example.com", "gopher", "http://smart.example.com"}, // 非法值按明文
		{"", "https", ""},
	}
	for _, tc := range cases {
		c := app.NewContext(0)
		c.Request.SetHost(tc.host)
		if tc.proto != "" {
			c.Request.Header.Set("X-Forwarded-Proto", tc.proto)
		}
		if got := PublicBaseURL(c); got != tc.want {
			t.Errorf("host=%q proto=%q: got %q want %q", tc.host, tc.proto, got, tc.want)
		}
	}
}

// 回调地址的域名取配置文件里的本站域名（APP_LICENSE_DOMAIN），不看请求的 Host：
// 登录客户伪造 Host 不能把回调地址指到外站（cr-1210 N2）。没配本站域名就给空串，由插件拒绝下单。
func TestPaymentNotifyURL(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })
	globals.Cfg = &config.Config{}

	c := app.NewContext(0)
	c.Request.SetHost("evil.example")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	if got := PaymentNotifyURL(c, "wechat"); got != "" {
		t.Fatalf("没配本站域名时不该按 Host 推导，得到 %q", got)
	}

	globals.Cfg.License.Domain = " Smart.Example.com "
	if got, want := PaymentNotifyURL(c, "Alipay"), "https://smart.example.com/api/v1/payments/alipay/notify"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := PaymentNotifyURL(c, ""); got != "" {
		t.Fatalf("empty method should yield empty url, got %q", got)
	}
	c2 := app.NewContext(0)
	c2.Request.SetHost("smart.example.com")
	if got, want := PaymentNotifyURL(c2, "epay"), "http://smart.example.com/api/v1/payments/epay/notify"; got != want {
		t.Fatalf("协议仍按反代头 / 连接判断：got %q want %q", got, want)
	}
	globals.Cfg = nil
	if got := PaymentNotifyURL(c, "wechat"); got != "" {
		t.Fatalf("配置没加载时给空串，得到 %q", got)
	}
}

// APP_LICENSE_DOMAIN 写成通配（授权证书可以是 *.example.com）或多个域名时拼不出能用的回调地址，当没配处理：
// 回空串，让插件拒绝下单并说明（cr-1210 pay-N2，复核-pay 问题 4）。
func TestPaymentNotifyURL_WildcardOrMultipleDomainTreatedAsUnset(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })
	globals.Cfg = &config.Config{}
	c := app.NewContext(0)
	c.Request.SetHost("idc.example.com")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	for _, d := range []string{"*.example.com", "idc.example.com,www.example.com", "idc.example.com www.example.com",
		"idc.example.com;www.example.com", "*"} {
		globals.Cfg.License.Domain = d
		if got := PaymentNotifyURL(c, "wechat"); got != "" {
			t.Fatalf("APP_LICENSE_DOMAIN=%q 拼不出能用的地址，应当没配（空串），得到 %q", d, got)
		}
	}
	for d, want := range map[string]string{
		"https://idc.example.com/console": "https://idc.example.com/api/v1/payments/wechat/notify",
		"IDC.example.com:8443":            "https://idc.example.com/api/v1/payments/wechat/notify",
	} {
		globals.Cfg.License.Domain = d
		if got := PaymentNotifyURL(c, "wechat"); got != want {
			t.Fatalf("APP_LICENSE_DOMAIN=%q：got %q want %q", d, got, want)
		}
	}
}

// 本站域名和这次付款请求实际访问的域名不一致：仍按本站域名拼（不用 Host），只打一条告警日志，同一对域名一小时内只打一次。
func TestPaymentNotifyURL_DomainMismatchLogsOnce(t *testing.T) {
	prev := globals.Cfg
	t.Cleanup(func() { globals.Cfg = prev })
	globals.Cfg = &config.Config{}
	globals.Cfg.License.Domain = "idc.example.com"
	var buf bytes.Buffer
	hlog.SetOutput(&buf)
	t.Cleanup(func() { hlog.SetOutput(os.Stderr) })

	c := app.NewContext(0)
	c.Request.SetHost("pay.other-example.com:8443")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	for i := 0; i < 3; i++ {
		if got := PaymentNotifyURL(c, "wechat"); got != "https://idc.example.com/api/v1/payments/wechat/notify" {
			t.Fatalf("不一致时仍按本站域名拼，得到 %q", got)
		}
	}
	logs := buf.String()
	if n := strings.Count(logs, "pay.other-example.com"); n != 1 {
		t.Fatalf("不一致应只告警一次（同一对域名去重），出现 %d 次：%s", n, logs)
	}
	if !strings.Contains(logs, "idc.example.com") || !strings.Contains(logs, "APP_LICENSE_DOMAIN") {
		t.Fatalf("告警要写明按哪个域名拼、去哪改：%s", logs)
	}
	// 一致时不告警
	buf.Reset()
	c2 := app.NewContext(0)
	c2.Request.SetHost("idc.example.com")
	PaymentNotifyURL(c2, "alipay")
	if strings.Contains(buf.String(), "APP_LICENSE_DOMAIN") {
		t.Fatalf("域名一致不该告警：%s", buf.String())
	}
}

func TestPaymentReturnURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.example/console/pay/1/result":    "https://a.example/console/pay/1/result",
		" https://a.example/market?mk_return=back ": "https://a.example/market?mk_return=back",
		"http://a.example/p?a=1&b=2":                "http://a.example/p?a=1%26b=2",
		"https://a.example/&x=1":                    "https://a.example/%26x=1",
		"":                                          "", "/console/pay": "", "javascript:alert(1)": "", "https:///x": "", "https://a.example/a b": "", "https://a.example/\x00": "", "https://a.example/付款": "",
		"https://a.example/" + strings.Repeat("a", 1100): "",
	} {
		if got := PaymentReturnURL(in); got != want {
			t.Errorf("PaymentReturnURL(%q) = %q，应是 %q", in, got, want)
		}
	}
}
