package approval_service_test

// 社区版：没有多步配置（固定 1 步、不限角色），库里留着的多步配置不生效；没有开票这一类、没有配置接口
// （多步配置的实现只在商业版的 flow_pro.go，社区版构建里是 flow_community.go 的桩）。

import (
	"fmt"
	"testing"

	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestCommunityIgnoresStoredMultiStep(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务专员", finAuthorities...))
	other := f.role("别的角色", "admin:refunds:get")
	// 比如从商业版换回社区版：库里还留着两步、而且第一步只给别的角色
	f.setFlow("refund", fmt.Sprintf(`[{"name":"初审","role_ids":[%d]},{"name":"复核","role_ids":[%d]}]`, other, other), false)

	rf := f.refund("30")
	res := f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", rf), nil)
	mustOK(t, "社区版审批中心通过", res)
	if res.Data["finished"] != true || res.Data["total_steps"].(float64) != 1 {
		t.Fatalf("社区版应 1 步直接执行: %v", res.Data)
	}
	if s, b := f.status("refunds", rf), f.balance(); s != 3 || !eqAmt(b, "1000") {
		t.Fatalf("应已退款：状态 %d 余额 %s", s, b)
	}
	rf2 := f.refund("20")
	mustOK(t, "社区版原接口照旧", f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", rf2), nil))

	mustCode(t, "社区版没有开票这一类", f.call(a, "POST", "/api/v1/admin/approvals/fapiao/1/approve", nil), code.ApprovalTypeUnknown)
	// 社区版没有多步配置：配置接口不注册，源码里也没有读、存多步配置的实现（flow_community.go 是桩）
	sa := f.superAdmin()
	for _, m := range [][2]string{{"GET", "/api/v1/admin/approval-flows"}, {"PUT", "/api/v1/admin/approval-flows/refund"}} {
		w := ut.PerformRequest(f.h.Engine, m[0], m[1], nil, ut.Header{Key: "Authorization", Value: "Bearer " + sa.token})
		if w.Code != 404 {
			t.Fatalf("社区版不应有 %s %s，得到 HTTP %d", m[0], m[1], w.Code)
		}
	}
	l := f.call(f.superAdmin(), "GET", "/api/v1/admin/approvals", nil)
	mustOK(t, "列表", l)
	if types := l.Data["types"].([]any); len(types) != 3 {
		t.Fatalf("社区版应有退款、提现、线下入款 3 类，得到 %v", types)
	}
}
