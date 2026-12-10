package approval_service_test

// 安全检查第 9 条：客户端支付记录接口（GET /api/v1/payments）原样返回 remark 和 extra。remark 里有内部文字
// （确认收款的备注、驳回时追加的说明），extra 是内部扩展字段。现在只返回客户该看到的字段，驳回原因单独的
// reject_reason 照旧。两个版本都跑。

import (
	"fmt"
	"testing"
)

func TestClientPaymentsHideInternalFields(t *testing.T) {
	f := setup(t)
	sa := f.superAdmin()
	o := f.offline("45")
	f.exec(`UPDATE payments SET remark = '内部：疑似刷单，别理', extra = '{"internal_note": "x"}'::jsonb WHERE id = $1`, o)
	mustOK(t, "驳回线下入款", f.call(sa, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/reject", o),
		map[string]any{"comment": "银行流水里没有这笔转账"}))

	r := f.call(f.customer(), "GET", "/api/v1/payments?pay_method=offline&page=1&limit=50", nil)
	mustOK(t, "客户的支付记录", r)
	var found map[string]any
	for _, it := range r.Data["list"].([]any) {
		m := it.(map[string]any)
		for _, k := range []string{"remark", "extra"} {
			if _, has := m[k]; has {
				t.Fatalf("客户端支付记录不应返回 %s：%v", k, m)
			}
		}
		if m["id"] == float64(o) {
			found = m
		}
	}
	if found == nil {
		t.Fatalf("客户的支付记录里应有这张被驳回的支付单")
	}
	if found["reject_reason"] != "银行流水里没有这笔转账" || found["payment_no"] == "" || found["status"] != float64(3) || found["amount"] == nil {
		t.Fatalf("客户该看到的字段要在：%v", found)
	}
}
