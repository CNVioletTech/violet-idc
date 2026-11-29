package tenantmsg

import (
	"encoding/json"
	"testing"
)

func TestNormalizeBalanceAlert(t *testing.T) {
	ok := map[string]string{
		"": "0.00", "  ": "0.00", "0": "0.00", "100": "100.00", "100.5": "100.50",
		" 99.99 ": "99.99", "9999999999.99": "9999999999.99",
	}
	for in, want := range ok {
		if got, pass := normalizeBalanceAlert(in); !pass || got != want {
			t.Errorf("%q → (%q,%v)，want (%q,true)", in, got, pass, want)
		}
	}
	for _, in := range []string{"-1", "abc", "1.234", "10000000000", "1e3x", "NaN"} {
		if got, pass := normalizeBalanceAlert(in); pass {
			t.Errorf("%q 应该被拒绝，却得到 %q", in, got)
		}
	}
}

func TestSonicNumber(t *testing.T) {
	for body, want := range map[string]string{
		`{"threshold":"100.50"}`: "100.50",
		`{"threshold":100.5}`:    "100.5",
		`{"threshold":null}`:     "",
		`{}`:                     "",
	} {
		var b struct {
			Threshold sonicNumber `json:"threshold"`
		}
		if err := json.Unmarshal([]byte(body), &b); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if string(b.Threshold) != want {
			t.Errorf("%s → %q，want %q", body, b.Threshold, want)
		}
	}
}
