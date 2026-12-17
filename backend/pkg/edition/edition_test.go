package edition

import "testing"

func TestEditionConsistent(t *testing.T) {
	if Name() != "oss" {
		t.Fatalf("上报的版本值必须是 oss，得到 %q", Name())
	}
	if Label() != "" || VersionLabel("2.6.3.0") != "2.6.3.0" {
		t.Fatalf("不再显示版名：%q %q", Label(), VersionLabel("2.6.3.0"))
	}
	if PackageName("2.6.3.0") != "smart-2.6.3.0" {
		t.Fatalf("包名 %q", PackageName("2.6.3.0"))
	}
}

// 老前端靠这些键决定藏不藏页面：一个都不能少、不能是 false；经典版固定 false。
func TestFeaturesAllOn(t *testing.T) {
	f := Features()
	want := []string{
		"domain", "mail", "access_key", "instance_transfer", "upstream", "migration", "reseller", "channel",
		"membership", "referral", "realname", "fapiao", "contract", "risk", "analytics", "oem_webhook",
		"tenant_limit", "approval_flow",
	}
	for _, k := range want {
		if !f[k] {
			t.Errorf("features.%s 应为 true", k)
		}
	}
	if v, ok := f["classic_console"]; !ok || v {
		t.Errorf("features.classic_console 应存在且为 false，得到 %v %v", v, ok)
	}
	if len(f) != len(want)+1 {
		t.Errorf("features 应有 %d 个键，得到 %d：%v", len(want)+1, len(f), f)
	}
	f["domain"] = false
	if !Features()["domain"] {
		t.Error("Features 每次应返回新的一份")
	}
}
