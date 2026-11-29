package coupon_policy

import (
	"testing"

	"Printf/backend_template/biz/model/entity"
)

func TestExtScopes(t *testing.T) {
	cases := []struct {
		extra  any
		domain bool
		only   bool
	}{
		{nil, false, false},
		{map[string]any{"ext_scopes": []any{"domain"}}, true, false},
		{map[string]any{"ext_scopes": []any{"domain"}, "ext_only": true}, true, true},
		{`{"ext_scopes":["domain","mail"],"ext_only":"1"}`, true, true},
		{map[string]any{"ext_only": true}, false, false}, // 没勾业务时 ext_only 无效
		{map[string]any{"ext_scopes": "domain,mail"}, true, false},
	}
	for i, c := range cases {
		s, only := ExtScopes(&entity.CouponTemplate{Extra: c.extra})
		if s["domain"] != c.domain || only != c.only {
			t.Errorf("case %d: scopes=%v only=%v", i, s, only)
		}
	}
}
