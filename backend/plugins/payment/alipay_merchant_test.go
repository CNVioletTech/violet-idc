package payment

import "testing"

// TestAlipayMerchantMatches 覆盖回调收款方身份校验。
//
// 这道校验挡的是"签名合法但收款方不是我们"：证书模式下校验的是支付宝证书链，
// 另一商户的合法回调同样签得过，不比对 app_id 就只剩单号命中 + 金额一致这一道防线。
func TestAlipayMerchantMatches(t *testing.T) {
	cases := []struct {
		name       string
		wantAppID  string
		appID      string
		authAppID  string
		wantResult bool
	}{
		{"直连模式命中", "2021001", "2021001", "", true},
		{"直连模式不匹配（他人商户）", "2021001", "9999999", "", false},
		{"ISV 模式取 auth_app_id 命中", "2021001", "2088isv", "2021001", true},
		{"ISV 模式 auth_app_id 不匹配", "2021001", "2088isv", "9999999", false},
		{"auth_app_id 为空回落 app_id", "2021001", "2021001", "  ", true},
		{"两侧带空白仍应命中", " 2021001 ", "2021001  ", "", true},
		{"未配置商户号则放行（由验签兜底）", "", "9999999", "", true},
		{"回调未带任何 app_id 视为不匹配", "2021001", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := alipayMerchantMatches(c.wantAppID, c.appID, c.authAppID); got != c.wantResult {
				t.Errorf("alipayMerchantMatches(%q, %q, %q) = %v, want %v",
					c.wantAppID, c.appID, c.authAppID, got, c.wantResult)
			}
		})
	}
}
