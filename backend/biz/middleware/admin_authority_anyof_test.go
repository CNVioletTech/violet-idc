package middleware

import "testing"

func TestAuthorityAnyOf(t *testing.T) {
	const a = "admin:test-anyof:get"
	RegisterAuthorityAnyOf(a, "admin:old-a:get", "", a, "admin:old-b:get")
	t.Cleanup(func() { delete(adminAuthorityAnyOf, a) })
	if got := AuthorityAlternatives(a); len(got) != 2 {
		t.Fatalf("空串和自身不登记: %v", got)
	}
	if !anyAlternativeAllowed(map[string]bool{"admin:old-b:get": true}, a) {
		t.Fatal("有替代点应放行")
	}
	if anyAlternativeAllowed(map[string]bool{"admin:other:get": true}, a) {
		t.Fatal("没有替代点不应放行")
	}
	if anyAlternativeAllowed(map[string]bool{"admin:old-a:get": true}, "admin:unregistered:get") {
		t.Fatal("没登记替代点的权限点不受影响")
	}
}
