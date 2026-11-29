package service_instance_service

import "testing"

func TestIPAssigned(t *testing.T) {
	extra := []string{"203.0.113.11", " 203.0.113.12/25 ", "not-an-ip", ""}
	v6 := []string{"2001:DB8::10/64"}
	cases := []struct {
		name string
		ip   string
		want bool
	}{
		{"清单里的地址", "203.0.113.11", true},
		{"清单项带掩码和空格", "203.0.113.12", true},
		{"IPv6 写法不同", "2001:db8:0:0:0:0:0:10", true},
		{"不在清单里", "203.0.113.13", false},
		{"同网段别人的地址", "203.0.113.1", false},
		{"不是 IP", "203.0.113", false},
		{"空串", "", false},
	}
	for _, c := range cases {
		if got := ipAssigned(c.ip, extra, v6); got != c.want {
			t.Errorf("%s: ipAssigned(%q) = %v, want %v", c.name, c.ip, got, c.want)
		}
	}
	if ipAssigned("203.0.113.11") {
		t.Error("没有清单时应当拒绝")
	}
	if ipAssigned("203.0.113.11", nil, []string{}) {
		t.Error("空清单时应当拒绝")
	}
}
