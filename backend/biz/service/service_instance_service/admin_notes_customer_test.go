package service_instance_service

// 安全检查（第三步一期）低危 2 的实例那一半：实例的管理员备注（service_instances.admin_notes，接口字段 remark：
// 管理端编辑弹窗的「备注」、管理员暂停时填的原因）不给客户看——客户端实例详情、列表返回空串，
// 开放接口 /api/open/v1/instances、/instances/:id 复用的是同一组 handler；管理端照旧返回。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

const secretInstanceNotes = "管理员暂停：欠费三次、内部备注-NOTE-SECRET"

func TestInstanceAdminNotesHiddenFromCustomer(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("sfinstnotes")
	p := f.Product("manual", nil, "8.00")
	si := instanceOn(f, tid, p, 0, 0, `{}`)
	f.Exec(`UPDATE service_instances SET admin_notes = $2 WHERE id = $1`, si, secretInstanceNotes)

	noNotes := func(what string, info *service_instance.ServiceInstanceInfo) {
		t.Helper()
		raw, _ := sonic.MarshalString(info)
		t.Logf("%s：remark=%q", what, info.GetRemark())
		if info.GetRemark() != "" || strings.Contains(raw, "NOTE-SECRET") {
			t.Errorf("%s：客户不该看到管理员备注，得到 remark=%q", what, info.GetRemark())
		}
	}
	find := func(list []*service_instance.ServiceInstanceInfo) *service_instance.ServiceInstanceInfo {
		for _, x := range list {
			if x.GetId() == si {
				return x
			}
		}
		t.Fatalf("列表里没有实例 %d", si)
		return nil
	}

	// 客户端：实例详情（所有者 / 受限子账号两条路径）、列表
	owner := f.Req(uid, tid)
	owner.Set("tenant_role", "owner")
	readonly := f.Req(uid, tid)
	readonly.Set("tenant_role", "readonly")
	for _, v := range []struct {
		name string
		c    *app.RequestContext
	}{{"所有者", owner}, {"只读子账号", readonly}} {
		info, rc := Get().GetServiceInstance(f.Ctx, v.c, &service_instance.GetServiceInstanceReq{Id: si})
		if rc != code.Success {
			t.Fatalf("%s 实例详情 %d", v.name, rc)
		}
		noNotes("客户实例详情（"+v.name+"）", info)
	}
	list, rc := Get().ListServiceInstance(f.Ctx, owner, &service_instance.ListServiceInstanceReq{})
	if rc != code.Success {
		t.Fatalf("实例列表 %d", rc)
	}
	noNotes("客户实例列表", find(list.List))

	// 管理端照旧能看到
	admin := app.NewContext(0)
	ainfo, rc := Get().AdminGetServiceInstance(f.Ctx, admin, &service_instance.AdminGetServiceInstanceReq{Id: si})
	if rc != code.Success || ainfo.GetRemark() != secretInstanceNotes {
		t.Fatalf("管理端实例详情应照旧带备注，得到 rc=%d remark=%q", rc, ainfo.GetRemark())
	}
	alist, rc := Get().AdminListServiceInstance(f.Ctx, admin, &service_instance.AdminListServiceInstanceReq{TenantId: &tid})
	if rc != code.Success {
		t.Fatalf("管理端实例列表 %d", rc)
	}
	if x := find(alist.List); x.GetRemark() != secretInstanceNotes {
		t.Fatalf("管理端实例列表应照旧带备注，得到 %q", x.GetRemark())
	}
}
