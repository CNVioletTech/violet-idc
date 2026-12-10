package edition

import "testing"

func TestFinanceHas(t *testing.T) {
	for _, k := range []string{FinanceApprovalRefund, FinanceApprovalWithdrawal, FinanceApprovalOffline, FinanceReconcile} {
		if !FinanceHas(k) {
			t.Errorf("%s 两个版本都该有", k)
		}
	}
	// 开票跟着电子发票走、多步审核只给商业版：商业版有、社区版没有
	for _, k := range []string{FinanceApprovalFapiao, FinanceApprovalMultiStep} {
		if FinanceHas(k) != !IsCommunity() {
			t.Errorf("%s：社区版=%v 时 FinanceHas=%v", k, IsCommunity(), FinanceHas(k))
		}
	}
	if FinanceHas("finance.no_such_thing") {
		t.Error("没登记的键应一律 false")
	}
	if len(FinanceCapabilities()) != 6 {
		t.Errorf("功能表应有 6 项，得到 %v", FinanceCapabilities())
	}
	if Has(FeatureApprovalFlow) != !IsCommunity() {
		t.Errorf("approval_flow 应只在商业版")
	}
}
