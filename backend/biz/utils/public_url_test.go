package utils

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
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

func TestPaymentNotifyURL(t *testing.T) {
	c := app.NewContext(0)
	c.Request.SetHost("smart.example.com")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	if got, want := PaymentNotifyURL(c, "Alipay"), "https://smart.example.com/api/v1/payments/alipay/notify"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := PaymentNotifyURL(c, ""); got != "" {
		t.Fatalf("empty method should yield empty url, got %q", got)
	}
}
