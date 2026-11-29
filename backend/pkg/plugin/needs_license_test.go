package plugin

import "testing"

func TestNeedsLicense(t *testing.T) {
	old := PaidLookup
	defer func() { PaidLookup = old }()

	paidMf := Manifest{Name: "usdt", RequiresLicense: true} // epay 已进免费名单，换一个仍付费的
	// 用 webhook 而不是 alipay：alipay 在内置免费名单里，市场说什么都不会变成付费
	freeMf := Manifest{Name: "webhook"}

	// 市场没接上：用二进制里的默认值
	PaidLookup = nil
	if !NeedsLicense(paidMf) || NeedsLicense(freeMf) {
		t.Fatal("没有市场时应按 Manifest.RequiresLicense 判定")
	}

	// 市场只能单向加严：能把免费的升成付费，不能把付费的降成免费。
	// 目录是客户可替换的明文 JSON，双向采信等于把付费闸门交给客户。
	PaidLookup = func(slug string) (bool, bool) {
		switch slug {
		case "epay":
			return false, true // 市场（或冒充市场的人）把它改成免费
		case "webhook":
			return true, true // 市场把它改成付费
		}
		return false, false
	}
	if !NeedsLicense(paidMf) {
		t.Error("清单里标了付费的插件，市场说免费也不能放行")
	}
	if !NeedsLicense(freeMf) {
		t.Error("市场标为付费时应要授权")
	}

	// 市场里查不到这个插件：仍回退到默认值
	if !NeedsLicense(Manifest{Name: "unknown", RequiresLicense: true}) {
		t.Error("市场查不到时应回退到 Manifest")
	}
	if NeedsLicense(Manifest{Name: "unknown2"}) {
		t.Error("市场查不到且清单未标价时不该要授权")
	}
}
