package middleware

import "testing"

// 敏感读清单必须按路径段匹配：裸 Contains 会把 /console-logs 这类
// 名字带前缀、语义完全不同的只读接口一并拒掉。
func TestIsSensitiveReadMatchesSegments(t *testing.T) {
	sensitive := []string{
		"/api/v1/vm-ops/12/console",
		"/api/v1/vm-ops/12/console/",
		"/api/v1/vm-ops/12/console/token",
		"/api/v1/vm-ops/12/ssl/certificate",
		"/api/v1/vm-ops/12/ssl/download",
		"/api/v1/service-instances/12/credentials",
		"/api/v1/domains/12/auth-code",
	}
	for _, p := range sensitive {
		if !isSensitiveRead(p) {
			t.Errorf("%s 应被判为敏感读", p)
		}
	}
	benign := []string{
		"/api/v1/vm-ops/12/console-logs",
		"/api/v1/vm-ops/12/console-history",
		"/api/v1/vm-ops/12/ssl/certificates-summary",
		"/api/v1/orders",
		"/api/v1/domains/12",
	}
	for _, p := range benign {
		if isSensitiveRead(p) {
			t.Errorf("%s 不该被判为敏感读", p)
		}
	}
}
