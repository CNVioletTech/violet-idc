package oauth

import (
	"strings"
	"testing"
)

// 令牌交换失败时把整个响应体打进日志，等于把 access_token 复制进日志系统。
func TestRedactBodyStripsTokens(t *testing.T) {
	body := []byte(`{"access_token":"gho_secret123","refresh_token":"r_secret","scope":"read:user","token_type":"bearer"}`)
	got := redactBody(body)
	for _, leaked := range []string{"gho_secret123", "r_secret"} {
		if strings.Contains(got, leaked) {
			t.Errorf("令牌泄进日志: %s", got)
		}
	}
	// 排障需要的非敏感字段要留着，否则日志等于没打
	if !strings.Contains(got, "read:user") || !strings.Contains(got, "bearer") {
		t.Errorf("非敏感字段被剥掉了: %s", got)
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Errorf("未标记脱敏位置: %s", got)
	}
}

// 对端回的可能是几十 KB 的 HTML 错误页，不截断会把日志盘写满。
func TestRedactBodyTruncates(t *testing.T) {
	got := redactBody([]byte(strings.Repeat("x", maxLoggedBodyLen*4)))
	if len([]rune(got)) > maxLoggedBodyLen+len("...(truncated)") {
		t.Errorf("未截断，长度 %d", len([]rune(got)))
	}
	if !strings.HasSuffix(got, "...(truncated)") {
		t.Errorf("未标记截断: %q", got[len(got)-40:])
	}
}

// 先剥后截：反过来的话被截在中间的令牌照样泄露，而正则再也认不出它。
func TestRedactBodyStripsBeforeTruncating(t *testing.T) {
	padding := strings.Repeat("p", maxLoggedBodyLen)
	body := []byte(`{"pad":"` + padding + `","access_token":"tail_secret"}`)
	if got := redactBody(body); strings.Contains(got, "tail_secret") {
		t.Errorf("截断位置之后的令牌泄露: %s", got)
	}
}

func TestRedactBodyEmpty(t *testing.T) {
	if got := redactBody(nil); got != "(empty)" {
		t.Errorf("空响应体 = %q", got)
	}
}
