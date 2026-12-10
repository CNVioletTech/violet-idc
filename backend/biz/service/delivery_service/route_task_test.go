package delivery_service

// 开通任务带地域 / 可用区 / 线路（第三步一期）：列表和详情都带，待人工的任务里直接看到客户选的线路。

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
)

func TestTaskCarriesPlacement(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("task")
	region := f.Region("华南")
	zone := f.Zone(region, "广州一区", 0)
	r := f.Route(zone, "CN2 GIA", nil)
	p := f.Product("manual", nil, "10.00")
	si := f.ID(`INSERT INTO service_instances (tenant_id, product_id, domain_id, name, specs, status, billing_type, billing_cycle, current_price, billing_status)
		VALUES ($1, $2, $3, '待人工实例', '{}'::jsonb, 0, 'prepaid', 'monthly', 10, 'normal') RETURNING id`, tid, p, zone)
	f.Exec(`INSERT INTO service_instance_routes (service_instance_id, route_id, zone_id) VALUES ($1, $2, $3)`, si, r, zone)
	plain := f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price, billing_status)
		VALUES ($1, $2, '老实例', '{}'::jsonb, 0, 'prepaid', 'monthly', 10, 'normal') RETURNING id`, tid, p)
	// 待人工：失败且次数用尽
	tk := f.ID(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts, last_error)
		VALUES ($1, $2, 'provision', 'failed', 5, 5, '测试') RETURNING id`, si, tid)
	tk2 := f.ID(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts, last_error)
		VALUES ($1, $2, 'provision', 'failed', 5, 5, '测试') RETURNING id`, plain, tid)
	f.Later(fmt.Sprintf(`DELETE FROM provision_tasks WHERE id IN (%d, %d)`, tk, tk2))

	list, _, _, fl := ListTasks(f.Ctx, TaskFilter{TenantID: tid, Stage: StageManual})
	if fl != nil || len(list) != 2 {
		t.Fatalf("待人工应有 2 条: %+v %+v", list, fl)
	}
	for _, it := range list {
		switch it.ServiceInstanceID {
		case si:
			if it.RouteID != r || it.RouteName != "CN2 GIA" || it.DomainID != zone || it.DomainName != "广州一区" || it.RegionName != "华南" {
				t.Fatalf("待人工任务应带 华南 / 广州一区 / CN2 GIA: %+v", it)
			}
		case plain:
			if it.RouteID != 0 || it.RouteName != "" || it.DomainID != 0 || it.RegionName != "" {
				t.Fatalf("没归线路、没选可用区的实例不该有这些字段: %+v", it)
			}
		}
	}
	d, fl := GetTask(f.Ctx, tk)
	if fl != nil || d.RouteName != "CN2 GIA" || d.DomainName != "广州一区" || d.RegionID != region {
		t.Fatalf("任务详情也要带: %+v %+v", d, fl)
	}
}
