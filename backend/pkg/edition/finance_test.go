package edition

import "testing"

func TestFinanceHas(t *testing.T) {
	for _, k := range []string{FinanceApprovalRefund, FinanceApprovalWithdrawal, FinanceApprovalOffline, FinanceApprovalFapiao, FinanceApprovalMultiStep, FinanceReconcile} {
		if !FinanceHas(k) {
			t.Errorf("%s 应该有（只有一个版本，登记了的全部都有）", k)
		}
	}
	if FinanceHas("finance.no_such_thing") {
		t.Error("没登记的键应一律 false")
	}
	if len(FinanceCapabilities()) != 6 {
		t.Errorf("功能表应有 6 项，得到 %v", FinanceCapabilities())
	}
}
