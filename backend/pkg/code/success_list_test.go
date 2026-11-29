package code

import (
	"slices"
	"testing"
)

func TestLoggedFailureCode(t *testing.T) {
	for _, c := range []int32{0, Success, ServiceInstanceSuccess, AssetSuccess} {
		if got := LoggedFailureCode(c); got != 0 {
			t.Errorf("成功码 %d 应归一为 0，得到 %d", c, got)
		}
	}
	if got := LoggedFailureCode(400); got != 400 {
		t.Errorf("失败码应原样，得到 %d", got)
	}
	list := SuccessCodeList()
	if !slices.Contains(list, 0) || !slices.Contains(list, int32(ServiceInstanceSuccess)) || slices.Contains(list, 400) {
		t.Errorf("SuccessCodeList 不对: %v", list)
	}
}
