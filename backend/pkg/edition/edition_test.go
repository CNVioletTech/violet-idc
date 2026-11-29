package edition

import "testing"

func TestEditionConsistent(t *testing.T) {
	switch Name() {
	case Pro:
		if IsCommunity() || !PaidPlugins() || VersionLabel("2.5.0.0") != "2.5.0.0" || Label() != "商业版" {
			t.Fatalf("商业版构建的标识不一致: %s %v %v %q", Name(), IsCommunity(), PaidPlugins(), VersionLabel("2.5.0.0"))
		}
		if PackageName("2.5.0.0") != "smart-pro-2.5.0.0" {
			t.Fatalf("包名 %q", PackageName("2.5.0.0"))
		}
	case Community:
		if !IsCommunity() || VersionLabel("2.5.0.0") != "2.5.0.0 社区版" || Label() != "社区版" {
			t.Fatalf("社区版构建的标识不一致: %q", VersionLabel("2.5.0.0"))
		}
		if PackageName("2.5.0.0") != "smart-community-2.5.0.0" {
			t.Fatalf("包名 %q", PackageName("2.5.0.0"))
		}
	default:
		t.Fatalf("未知构建 %q", Name())
	}
}
