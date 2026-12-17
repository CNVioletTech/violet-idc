package zjmfcompat

// #100 第 2 项：下游对接系统（魔方兼容接口的主机暂停、财务 provision suspend）请求暂停，
// 客户看到「你的对接系统请求暂停了这台实例」，下游带了原因就接在后面；拼好的内部备注照旧只进 admin_notes。

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestDownstreamSuspendReason(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("sfdownsus")
	p := f.Product("manual", nil, "8.00")
	newInst := func() int64 {
		return f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
			current_price, purchased_at, expires_at, billing_status)
			VALUES ($1, $2, '下游暂停测试', '{}'::jsonb, 1, 'prepaid', 'monthly', 10, NOW(), NOW() + interval '20 days', 'normal') RETURNING id`, tid, p)
	}
	view := func(si int64) *service_instance.ServiceInstanceInfo {
		t.Helper()
		info, rc := service_instance_service.Get().AdminGetServiceInstance(context.Background(), app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: si})
		if rc != code.Success {
			t.Fatalf("实例详情 %d", rc)
		}
		return info
	}

	withReason := newInst()
	if rc := suspendHost(f.Ctx, app.NewContext(0), &hostRef{InstanceID: withReason, Status: 1}, "客户欠费 [due]", "客户欠费"); rc != code.Success {
		t.Fatalf("下游暂停 %d", rc)
	}
	info := view(withReason)
	t.Logf("带原因：suspend_reason=%q remark=%q", info.GetSuspendReason(), info.GetRemark())
	if want := suspendreason.TextDownstream + "：客户欠费"; info.GetSuspendReason() != want || info.GetRemark() != "客户欠费 [due]" {
		t.Errorf("应是 suspend_reason=%q、内部备注照旧，得到 suspend_reason=%q remark=%q", want, info.GetSuspendReason(), info.GetRemark())
	}

	noReason := newInst()
	if rc := suspendHost(f.Ctx, app.NewContext(0), &hostRef{InstanceID: noReason, Status: 1}, "下游暂停", ""); rc != code.Success {
		t.Fatalf("下游暂停 %d", rc)
	}
	if got := view(noReason).GetSuspendReason(); got != suspendreason.TextDownstream {
		t.Errorf("没带原因应是 %q，得到 %q", suspendreason.TextDownstream, got)
	}
}
