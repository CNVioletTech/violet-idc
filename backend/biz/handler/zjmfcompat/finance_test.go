package zjmfcompat

import "testing"

// 参考值由真 PHP（魔方 create_sign 同样的 ksort + json_encode + md5 大写）算出。
func TestFinanceSign(t *testing.T) {
	const token = "b8a74d41dae69dbdef104298ba2b8695"
	if got := financeSign(`20`, "AbC123", token); got != "02E1A0E85AFDD76908FDE9BDFADB206A" {
		t.Fatalf("int id: %s", got)
	}
	if got := financeSign(`"20"`, "AbC123", token); got != "65ADAC709EDFD45C450243ED7B3D61DF" {
		t.Fatalf("string id: %s", got)
	}
	if got := financeSign(`"20"`, "x", "a/b"); got != "0BAC135A4E70F82C307E8E6B4E35AD06" {
		t.Fatalf("slash escaping: %s", got)
	}
}

func TestFinanceCycles(t *testing.T) {
	for in, want := range map[string]string{"monthly": "monthly", "semiannually": "semi_annually", "Annually": "annually", "月付": "monthly", "季付": "quarterly", "bogus": ""} {
		if got := financeCycleToLocal(in); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
	if localCycleToFinance("semi_annually") != "semiannually" || localCycleToFinance("monthly") != "monthly" {
		t.Fatal("localCycleToFinance")
	}
}
