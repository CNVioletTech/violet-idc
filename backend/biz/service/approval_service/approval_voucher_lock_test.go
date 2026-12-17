package approval_service_test

// 安全检查第 7 条：线下入款有了审批进度以后，客户不能再换付款凭证（审到一半换掉，前面步骤核对的就不是同一张凭证了）。
// 商业版（要配成多步才会有「审到一半」）。

import (
	"fmt"
	"testing"

	"Printf/backend_template/pkg/code"
)

func TestVoucherLockedOnceReviewStarted(t *testing.T) {
	f := setup(t)
	r1, r2 := f.role("财务专员", finAuthorities...), f.role("财务主管", finAuthorities...)
	a1 := f.admin(r1)
	f.setFlow("offline_payment", twoSteps(r1, r2), false)
	o := f.offline("60")
	no := f.scalar(`SELECT payment_no FROM payments WHERE id = $1`, o)
	cu := f.customer()
	path := "/api/v1/payments/" + no + "/voucher"

	mustOK(t, "审之前客户传凭证", f.call(cu, "POST", path, map[string]any{"voucher_url": "https://files.example.com/v1.png"}))
	mustOK(t, "审之前客户换凭证", f.call(cu, "POST", path, map[string]any{"voucher_url": "https://files.example.com/v2.png"}))
	mustOK(t, "第 1 步通过", f.call(a1, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/approve", o), map[string]any{"comment": "流水核对过"}))

	r := f.call(cu, "POST", path, map[string]any{"voucher_url": "https://files.example.com/v3.png"})
	mustCode(t, "审到一半客户换凭证", r, code.PaymentVoucherLocked)
	if got := f.scalar(`SELECT callback_data->>'voucher_url' FROM payments WHERE id = $1`, o); got != "https://files.example.com/v2.png" {
		t.Fatalf("审到一半凭证不能被换掉，得到 %q", got)
	}
}
