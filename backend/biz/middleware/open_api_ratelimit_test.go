package middleware

import (
	"testing"
)

// 开放 API 此前完全没有限流：下游写个循环就能打垮上游，
// 打垮的还是所有代理商共用的这套服务。
func TestAllowOpenAPICall_EnforcesQuota(t *testing.T) {
	const key = "ak_test_quota"
	allowed := 0
	for i := 0; i < 20; i++ {
		if allowOpenAPICall(key, 5) {
			allowed++
		}
	}
	if allowed != 5 {
		t.Fatalf("配额 5/min 应恰好放行 5 次，实际 %d 次", allowed)
	}
}

// 密钥之间互不影响：一个下游刷爆自己的配额，不能连累其他代理商。
func TestAllowOpenAPICall_PerKeyIsolation(t *testing.T) {
	for i := 0; i < 10; i++ {
		allowOpenAPICall("ak_noisy", 3)
	}
	if !allowOpenAPICall("ak_quiet", 3) {
		t.Fatal("另一把密钥不该被邻居的用量影响")
	}
}

// 没配额度的老密钥走全局默认，不能因为字段是 0 就一次都不放行。
func TestAllowOpenAPICall_ZeroMeansDefault(t *testing.T) {
	if !allowOpenAPICall("ak_default_quota", 0) {
		t.Fatal("rate_limit=0 应回落到全局默认配额，而不是拒绝所有请求")
	}
}
