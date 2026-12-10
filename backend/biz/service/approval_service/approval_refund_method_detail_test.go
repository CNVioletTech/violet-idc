package approval_service_test

// 审批详情直接给退款方式（v26-polish A2）：GET /admin/approvals/refund/:id 的 biz.refund_method，
// 口径和退款列表的 refund_method 一样——申请时另存的那份；老单待审时读 remark；处理过的老单为空串。
// 以前审批详情里没有，前端得另外调原退款接口取。

import (
	"fmt"
	"testing"
)

func TestApprovalDetailGivesRefundMethod(t *testing.T) {
	f := setup(t)
	a := f.superAdmin()
	detailMethod := func(id int64) (string, bool) {
		t.Helper()
		r := f.call(a, "GET", fmt.Sprintf("/api/v1/admin/approvals/refund/%d", id), nil)
		if !r.Success {
			t.Fatalf("审批详情: %+v", r)
		}
		biz, _ := r.Data["biz"].(map[string]any)
		v, ok := biz["refund_method"].(string)
		return v, ok
	}

	// 新单：申请时另存在 extra.refund_method
	r1 := f.refund("3")
	if m, ok := detailMethod(r1); !ok || m != "original" {
		t.Fatalf("新退款单的退款方式应是 original，得到 %q（有这个键：%v）", m, ok)
	}
	// 另存的那份被审批备注盖不掉：remark 改成审批意见后照旧
	f.exec(`UPDATE refunds SET remark = '审批意见：退到 balance' WHERE id = $1`, r1)
	if m, _ := detailMethod(r1); m != "original" {
		t.Fatalf("remark 被改后退款方式应仍是 original，得到 %q", m)
	}

	// 老单（没有 extra.refund_method）待审：remark 里就是退款方式
	r2 := f.refund("4")
	f.exec(`UPDATE refunds SET extra = COALESCE(extra, '{}'::jsonb) - 'refund_method', remark = 'balance' WHERE id = $1`, r2)
	if m, _ := detailMethod(r2); m != "balance" {
		t.Fatalf("待审老单应从 remark 取到 balance，得到 %q", m)
	}
	// 老单已驳回（status 4）：remark 是驳回原因，退款方式查不到，空串
	f.exec(`UPDATE refunds SET status = 4, remark = '不符合退款条件' WHERE id = $1`, r2)
	if m, ok := detailMethod(r2); !ok || m != "" {
		t.Fatalf("处理过的老单退款方式应为空串，得到 %q（有这个键：%v）", m, ok)
	}
}
