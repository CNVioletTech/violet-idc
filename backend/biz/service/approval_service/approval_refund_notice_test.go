package approval_service_test

// 审批中心里的退款提示（pay-24）：对公转账收的钱选了原路退回，审批前详情里就说清要自己打款，通过后结果里再说一次。

import (
	"fmt"
	"strings"
	"testing"
)

func noticeText(v any) string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		m, _ := x.(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v", m["key"], m["message"]))
	}
	return strings.Join(out, "\n")
}

func TestApprovalRefund_ManualPayoutNotice(t *testing.T) {
	f := setup(t)
	boss := f.superAdmin()
	for _, via := range []string{"审批中心", "原接口"} {
		t.Run(via, func(t *testing.T) {
			id := f.offlinePaidRefund("7", "original")
			path := fmt.Sprintf("/api/v1/admin/approvals/refund/%d", id)
			d := f.call(boss, "GET", path, nil)
			mustOK(t, "审批前详情", d)
			biz, _ := d.Data["biz"].(map[string]any)
			if s := noticeText(biz["notices"]); !strings.Contains(s, "manual_payout:") || !strings.Contains(s, "自己打款 7.00") {
				t.Errorf("审批前就应提示要自己打款多少钱：%q", s)
			}
			if via == "审批中心" {
				r := f.call(boss, "POST", path+"/approve", map[string]any{"comment": "同意"})
				mustOK(t, "通过", r)
				if s := noticeText(r.Data["notices"]); !strings.Contains(s, "manual_payout:") {
					t.Errorf("通过的结果里应提示要自己打款：%v", r.Data)
				}
			} else {
				r := f.call(boss, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", id), nil)
				if !r.Success || r.Code != 60847 {
					t.Errorf("原接口应回成功码 60847，得到 %d %v", r.Code, r.Success)
				}
				if n := f.int(`SELECT COUNT(*) FROM approval_records WHERE biz_type = 'refund' AND biz_id = $1 AND action = 'approve'`, id); n != 1 {
					t.Errorf("60847 也是成功，审批记录应照写 1 条，得到 %d", n)
				}
			}
			d = f.call(boss, "GET", path, nil)
			biz, _ = d.Data["biz"].(map[string]any)
			if s := noticeText(biz["notices"]); !strings.Contains(s, "manual_payout:") {
				t.Errorf("通过以后详情里还应看得到：%q", s)
			}
		})
	}
	// 对照：退到余额，没有提示
	id := f.offlinePaidRefund("8", "balance")
	path := fmt.Sprintf("/api/v1/admin/approvals/refund/%d", id)
	biz, _ := f.call(boss, "GET", path, nil).Data["biz"].(map[string]any)
	r := f.call(boss, "POST", path+"/approve", nil)
	mustOK(t, "退到余额通过", r)
	if s := noticeText(biz["notices"]) + noticeText(r.Data["notices"]); s != "" {
		t.Errorf("退到余额不该有提示：%q", s)
	}
}
