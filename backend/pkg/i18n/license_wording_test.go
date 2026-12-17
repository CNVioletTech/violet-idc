package i18n

import (
	"strings"
	"testing"
)

// 71003（收费插件启用被拒）换成 2.6.3.0 的口径：授权只管收费插件和在线更新，不再说「授权版本不包含该功能」
// （只有一个版本了）。英文不夹中文标点（联调问题 #6）。
func TestLicenseNoFeatureWording(t *testing.T) {
	zh := T("zh", "71003", nil)
	if !strings.Contains(zh, "授权只管收费插件和在线更新") || !strings.Contains(zh, "授权不可用") || strings.Contains(zh, "版本") {
		t.Fatalf("中文说法不对: %q", zh)
	}
	en := T("en", "71003", nil)
	if !strings.Contains(en, "only covers paid plugins and online updates") || strings.Contains(en, "edition") {
		t.Fatalf("英文说法不对: %q", en)
	}
	if strings.ContainsAny(en, "：，；（）。、「」") {
		t.Fatalf("英文里不能有中文标点: %q", en)
	}
}
