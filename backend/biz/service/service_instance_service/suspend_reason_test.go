package service_instance_service

// #100 第 2 项：「暂停原因」给客户和代理商看。
//   - 管理员暂停：后台弹窗的「给客户看的说明」（customer_reason，选填）和管理员内部备注（reason → admin_notes）分开，
//     客户只看到前者，没填看到通用文案；内部备注照旧只在管理端 remark 里。
//   - 通用编辑把状态改成已暂停也算管理员暂停；改回别的状态、解除暂停都清掉。
//   - 实例详情、列表（客户端、开放接口复用同一组 handler；管理端也带）多一个 suspend_reason，只有 status=2 时有值。
//   - 本功能上线前就暂停的老实例没有记原因：欠费暂停按 billing_status 推断，其余给「请联系客服了解原因」，不读内部备注。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func TestSuspendReasonForCustomer(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("sfsuspend")
	p := f.Product("manual", nil, "8.00")
	owner := f.Req(uid, tid)
	owner.Set("tenant_role", "owner")
	admin := func() *app.RequestContext { c := app.NewContext(0); c.Set("admin_id", int64(7)); return c }

	customerView := func(what string, si int64) *service_instance.ServiceInstanceInfo {
		t.Helper()
		info, rc := Get().GetServiceInstance(f.Ctx, owner, &service_instance.GetServiceInstanceReq{Id: si})
		if rc != code.Success {
			t.Fatalf("%s：客户实例详情 %d", what, rc)
		}
		list, rc := Get().ListServiceInstance(f.Ctx, owner, &service_instance.ListServiceInstanceReq{})
		if rc != code.Success {
			t.Fatalf("%s：客户实例列表 %d", what, rc)
		}
		for _, x := range list.List {
			if x.GetId() == si && x.GetSuspendReason() != info.GetSuspendReason() {
				t.Errorf("%s：列表的 suspend_reason=%q 和详情 %q 不一致", what, x.GetSuspendReason(), info.GetSuspendReason())
			}
		}
		return info
	}
	adminView := func(si int64) *service_instance.ServiceInstanceInfo {
		t.Helper()
		info, rc := Get().AdminGetServiceInstance(f.Ctx, app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: si})
		if rc != code.Success {
			t.Fatalf("管理端实例详情 %d", rc)
		}
		return info
	}
	hasKey := func(si int64) bool {
		t.Helper()
		var has bool
		if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT COALESCE(extra, '{}'::jsonb) ? $2 FROM service_instances WHERE id = $1`, si, suspendreason.ExtraKey).Scan(&has); err != nil {
			t.Fatal(err)
		}
		return has
	}

	// 1. 管理员暂停：内部备注 + 给客户看的说明
	si := instanceOn(f, tid, p, 0, 0, `{}`)
	if got := customerView("运行中", si).GetSuspendReason(); got != "" {
		t.Fatalf("运行中的实例 suspend_reason 应为空，得到 %q", got)
	}
	internal, forCustomer := "内部备注-SUSPEND-SECRET：客户三次投诉滥发", "  检测到异常流量，已暂停，请联系客服处理  "
	if _, rc := Get().AdminSuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{
		Id: si, Reason: &internal, CustomerReason: &forCustomer,
	}); rc != code.Success {
		t.Fatalf("管理员暂停 %d", rc)
	}
	info := customerView("管理员暂停（填了说明）", si)
	raw, _ := sonic.MarshalString(info)
	t.Logf("客户看到：status=%d suspend_reason=%q remark=%q", info.GetStatus(), info.GetSuspendReason(), info.GetRemark())
	if info.GetSuspendReason() != strings.TrimSpace(forCustomer) {
		t.Errorf("客户应看到管理员填的说明，得到 %q", info.GetSuspendReason())
	}
	if info.GetRemark() != "" || strings.Contains(raw, "SUSPEND-SECRET") {
		t.Errorf("管理员内部备注不该给客户：%s", raw)
	}
	a := adminView(si)
	if a.GetRemark() != internal || a.GetSuspendReason() != strings.TrimSpace(forCustomer) {
		t.Errorf("管理端应照旧看到内部备注、也看到给客户的说明，得到 remark=%q suspend_reason=%q", a.GetRemark(), a.GetSuspendReason())
	}

	// 2. 解除暂停：清掉
	if _, rc := Get().AdminUnsuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si}); rc != code.Success {
		t.Fatalf("解除暂停 %d", rc)
	}
	if got := customerView("解除暂停后", si).GetSuspendReason(); got != "" || hasKey(si) {
		t.Errorf("解除暂停后应清掉，得到 suspend_reason=%q extra 里还有=%v", got, hasKey(si))
	}

	// 3. 管理员暂停没填说明：通用文案（内部备注照样不给）
	if _, rc := Get().AdminSuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si, Reason: &internal}); rc != code.Success {
		t.Fatalf("管理员暂停 %d", rc)
	}
	if got := customerView("管理员暂停（没填说明）", si).GetSuspendReason(); got != suspendreason.TextAdmin {
		t.Errorf("没填说明应是通用文案 %q，得到 %q", suspendreason.TextAdmin, got)
	}
	_, _ = Get().AdminUnsuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si})

	// 4. 说明超过 200 字：拒绝，不暂停
	long := strings.Repeat("长", suspendreason.MaxTextLen+1)
	if _, rc := Get().AdminSuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si, CustomerReason: &long}); rc != code.InvalidRequest {
		t.Errorf("超过 %d 字应回参数错误，得到 %d", suspendreason.MaxTextLen, rc)
	}
	if st := customerView("超长说明被拒后", si).GetStatus(); st != 1 {
		t.Errorf("超长说明被拒时不该暂停，状态 %d", st)
	}

	// 5. 通用编辑把状态改成已暂停 = 管理员暂停；改回运行中清掉
	two, one := int32(2), int32(1)
	if _, rc := Get().AdminUpdateServiceInstance(f.Ctx, admin(), &service_instance.AdminUpdateServiceInstanceReq{Id: si, Status: &two}); rc != code.Success {
		t.Fatalf("编辑改状态 %d", rc)
	}
	if got := customerView("编辑改成已暂停", si).GetSuspendReason(); got != suspendreason.TextAdmin {
		t.Errorf("编辑改成已暂停应是通用文案，得到 %q", got)
	}
	if _, rc := Get().AdminUpdateServiceInstance(f.Ctx, admin(), &service_instance.AdminUpdateServiceInstanceReq{Id: si, Status: &one}); rc != code.Success {
		t.Fatalf("编辑改状态 %d", rc)
	}
	if got := customerView("编辑改回运行中", si).GetSuspendReason(); got != "" || hasKey(si) {
		t.Errorf("编辑改回运行中应清掉，得到 %q，extra 里还有=%v", got, hasKey(si))
	}

	// 5b. 内部备注只填空白：当没传，不覆盖原来的管理员备注；有字的照旧去首尾空白后写进去
	f.Exec(`UPDATE service_instances SET admin_notes = '运营原来的备注' WHERE id = $1`, si)
	blank := "   \t  "
	if _, rc := Get().AdminSuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si, Reason: &blank}); rc != code.Success {
		t.Fatalf("管理员暂停（内部备注全是空白）%d", rc)
	}
	if got := adminView(si).GetRemark(); got != "运营原来的备注" {
		t.Errorf("内部备注全是空白应当没传、不覆盖原来的备注，得到 %q", got)
	}
	_, _ = Get().AdminUnsuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si})
	padded := "  客户投诉滥发  "
	if _, rc := Get().AdminSuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si, Reason: &padded}); rc != code.Success {
		t.Fatalf("管理员暂停 %d", rc)
	}
	if got := adminView(si).GetRemark(); got != "客户投诉滥发" {
		t.Errorf("内部备注应去首尾空白后写进去，得到 %q", got)
	}
	_, _ = Get().AdminUnsuspendServiceInstance(f.Ctx, admin(), &service_instance.AdminActionServiceInstanceReq{Id: si})

	// 6. 本功能上线前就暂停的老实例（库里没记原因）：按 billing_status 推断，不读内部备注
	f.Exec(`UPDATE service_instances SET status = 2, billing_status = 'grace_period', admin_notes = $2 WHERE id = $1`, si, internal)
	if got := customerView("老实例（欠费暂停）", si).GetSuspendReason(); got != suspendreason.TextOverdue {
		t.Errorf("老的欠费暂停应推断成 %q，得到 %q", suspendreason.TextOverdue, got)
	}
	f.Exec(`UPDATE service_instances SET billing_status = 'normal' WHERE id = $1`, si)
	if got := customerView("老实例（不知道原因）", si).GetSuspendReason(); got != suspendreason.TextUnknown {
		t.Errorf("不知道原因的老实例应是 %q，得到 %q", suspendreason.TextUnknown, got)
	}
}
