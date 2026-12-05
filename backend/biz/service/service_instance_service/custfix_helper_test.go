package service_instance_service

import "Printf/backend_template/biz/service/custfix"

// instanceOn 给租户建一台运行中的包月实例（2.5.0.3 热修用；main 上同名函数在 route_gate_test.go，多了挂线路）。
// 参数表和 main 一致，route / zone 在 2.5.0.x 上只能传 0：这一版没有线路。
func instanceOn(f *custfix.Fix, tenantID, productID, route, zone int64, specs string) int64 {
	f.T.Helper()
	if route != 0 || zone != 0 {
		f.T.Fatalf("instanceOn: 2.5.0.x 没有线路 / 可用区，route、zone 只能传 0（收到 %d、%d）", route, zone)
	}
	return f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		current_price, purchased_at, expires_at, current_cycle_start, current_cycle_end, billing_status)
		VALUES ($1, $2, '客户字段测试实例', $3::jsonb, 1, 'prepaid', 'monthly', 10, NOW(), NOW() + interval '20 days',
		        NOW() - interval '10 days', NOW() + interval '20 days', 'normal') RETURNING id`, tenantID, productID, specs)
}
