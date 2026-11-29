package plugin

import (
	"reflect"
	"testing"
)

func TestNormalizeAccess_Aliases(t *testing.T) {
	in := map[string]any{
		"mainip":       "1.2.3.4",
		"osuser":       "root",
		"rootpassword": "s3cret",
		"port":         "3389",
		"ci_password":  "ignored-because-rootpassword-wins?",
		"node":         "pve1",
		"extra_ips":    "5.6.7.8, 9.9.9.9",
	}
	out := NormalizeAccess(in)
	if got := AccessString(out, AccessMainIP); got != "1.2.3.4" {
		t.Fatalf("main_ip = %q", got)
	}
	if got := AccessString(out, AccessUsername); got != "root" {
		t.Fatalf("username = %q", got)
	}
	// 两个别名都映射到 password：先到先得，落选的别名原样保留（不丢信息）
	pw := AccessString(out, AccessPassword)
	if pw != "s3cret" && pw != "ignored-because-rootpassword-wins?" {
		t.Fatalf("password = %q", pw)
	}
	if got := AccessInt(out, AccessPort); got != 3389 {
		t.Fatalf("port = %d", got)
	}
	if got := out["node"]; got != "pve1" {
		t.Fatalf("non-alias key must be preserved, got %v", got)
	}
	if got := AccessStrings(out, AccessIPs); !reflect.DeepEqual(got, []string{"5.6.7.8", "9.9.9.9"}) {
		t.Fatalf("ips = %v", got)
	}
}

func TestNormalizeAccess_CanonicalWins(t *testing.T) {
	out := NormalizeAccess(map[string]any{"main_ip": "10.0.0.1", "mainip": "9.9.9.9"})
	if got := AccessString(out, AccessMainIP); got != "10.0.0.1" {
		t.Fatalf("canonical key must not be overridden by alias, got %q", got)
	}
	if got := out["mainip"]; got != "9.9.9.9" {
		t.Fatalf("losing alias must be kept as-is, got %v", got)
	}
}

func TestNormalizeAccess_NilSafe(t *testing.T) {
	out := NormalizeAccess(nil)
	if out == nil || len(out) != 0 {
		t.Fatalf("expected empty map, got %v", out)
	}
	if AccessString(nil, AccessMainIP) != "" || AccessInt(nil, AccessPort) != 0 || AccessStrings(nil, AccessIPs) != nil {
		t.Fatal("nil access must be safe")
	}
}
