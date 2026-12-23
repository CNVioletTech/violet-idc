package service_instance_service

// #100 第 5 项：实例 extra 里的凭据和管理员内部信息不给客户看——
//   - upstream_token：数据迁移来的实例，老系统下单时给上游的推送令牌（凭据）；
//   - raw、suspend_reason、suspend_type、module：数据迁移带来的老系统原始行、老系统暂停原因原文、老系统的开通模块；
//   - endpoint_id：开通用的接入点编号（平台内部配置）；
//   - last_renew：管理员后台手工续费的记录（原因是管理员自己填的）；
//   - terminate_error、reinstall_failed_reason：退订 / 重装失败时渠道的原话（可能带上游地址）；
//   - reinstall_mark_failed*：重装收尾写库失败的内部标记。
// 客户端实例详情、列表（开放接口 /api/open/v1/instances 复用同一组 handler）去掉这些键，其余照旧；管理端照旧全给。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

const internalExtraJSON = `{
  "upstream_token": "UPTOKEN-SECRET-123", "raw": {"notes": "老系统内部备注 RAW-SECRET", "amount": "88.00"},
  "suspend_reason": "老系统管理员写的 SUSP-SECRET", "suspend_type": "uncategorised", "module": "dcimcloud",
  "endpoint_id": 12, "last_renew": {"at": "2026-12-01T10:00:00+08:00", "reason": "补偿客户 RENEW-SECRET", "periods": 1, "billing_cycle": "monthly"},
  "terminate_error": "Post \"http://10.0.0.8:8080/v1/clouds\": TERM-SECRET", "reinstall_failed_reason": "上游 http://10.0.0.8 REINSTALL-SECRET",
  "reinstall_mark_failed": "true", "reinstall_mark_failed_at": "2026-12-01 10:00:00", "reinstall_mark_failed_what": "收尾",
  "reinstall_mark_failed_reason": "pool closed MARK-SECRET",
  "provisioner": "mofang", "external_id": "10482", "access": {"main_ip": "203.0.113.24", "username": "root"},
  "custom_fields": {"hostname": "web1"}, "pending_specs": {"cpu": 2}, "pending_price": "8.00", "pending_since": "2026-12-01T10:00:00+08:00",
  "reinstalling_at": "2026-12-01 10:00:00", "reinstall_failed": true, "reinstall_failed_at": "2026-12-01 10:00:00",
  "terminate_failed": true, "terminate_failed_at": "2026-12-01T10:00:00+08:00",
  "source": "mofang3", "source_id": 451, "source_status": "Active", "first_payment": "10.00",
  "overdue_since": "2026-12-01T10:00:00+08:00", "hourly_spent": {"2026-12": "1.00"}, "traffic_over_month": "2026-11",
  "suspension": {"code": "admin", "at": "2026-12-01T10:00:00+08:00"}, "overdue_causes": {"invoice": true},
  "legacy_suspend": true, "upstream_first_noticed": "2026-12-01T10:00:00+08:00", "overdue_retain_from": "2026-12-01T10:00:00+08:00"
}`

func TestInstanceInternalExtraHiddenFromCustomer(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("sfinstextra")
	p := f.Product("manual", nil, "8.00")
	si := instanceOn(f, tid, p, 0, 0, `{}`)
	f.Exec(`UPDATE service_instances SET extra = $2::jsonb WHERE id = $1`, si, internalExtraJSON)

	hidden := []string{"upstream_token", "raw", "suspend_reason", "suspend_type", "module", "endpoint_id", "last_renew",
		"terminate_error", "reinstall_failed_reason", "reinstall_mark_failed", "reinstall_mark_failed_at",
		"reinstall_mark_failed_what", "reinstall_mark_failed_reason", "overdue_causes", "legacy_suspend", "overdue_retain_from",
		"upstream_first_noticed"}
	kept := []string{"provisioner", "external_id", "access", "custom_fields", "pending_specs", "pending_price", "pending_since",
		"reinstalling_at", "reinstall_failed", "reinstall_failed_at", "terminate_failed", "terminate_failed_at",
		"source", "source_id", "source_status", "first_payment", "overdue_since", "hourly_spent", "traffic_over_month", "suspension"}

	checkCustomer := func(what string, info *service_instance.ServiceInstanceInfo) {
		t.Helper()
		extra := info.GetExtra().AsMap()
		raw, _ := sonic.MarshalString(info)
		for _, k := range hidden {
			if _, ok := extra[k]; ok {
				t.Errorf("%s：客户不该看到 extra.%s", what, k)
			}
		}
		if strings.Contains(raw, "SECRET") || strings.Contains(raw, "10.0.0.8") {
			t.Errorf("%s：响应里还有凭据或内部信息：%s", what, raw)
		}
		for _, k := range kept {
			if _, ok := extra[k]; !ok {
				t.Errorf("%s：extra.%s 应照旧返回", what, k)
			}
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

	// 客户端：所有者 / 只读子账号的详情、列表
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
		checkCustomer("客户实例详情（"+v.name+"）", info)
	}
	list, rc := Get().ListServiceInstance(f.Ctx, owner, &service_instance.ListServiceInstanceReq{})
	if rc != code.Success {
		t.Fatalf("实例列表 %d", rc)
	}
	checkCustomer("客户实例列表", find(list.List))

	// 管理端照旧全给
	checkAdmin := func(what string, info *service_instance.ServiceInstanceInfo) {
		t.Helper()
		extra := info.GetExtra().AsMap()
		for _, k := range append(append([]string{}, hidden...), kept...) {
			if _, ok := extra[k]; !ok {
				t.Errorf("%s：extra.%s 应照旧返回", what, k)
			}
		}
	}
	ainfo, rc := Get().AdminGetServiceInstance(f.Ctx, app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: si})
	if rc != code.Success {
		t.Fatalf("管理端实例详情 %d", rc)
	}
	checkAdmin("管理端实例详情", ainfo)
	alist, rc := Get().AdminListServiceInstance(f.Ctx, app.NewContext(0), &service_instance.AdminListServiceInstanceReq{TenantId: &tid})
	if rc != code.Success {
		t.Fatalf("管理端实例列表 %d", rc)
	}
	checkAdmin("管理端实例列表", find(alist.List))
}
