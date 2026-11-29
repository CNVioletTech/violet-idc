package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
)

// TestUsageRepo_Seed 完整链路: 1 user → 1 tenant → 1 category → 1 resource_type → 1 product
//
//	→ 1 service_instance → 10 usage_records (cpu_hours / bandwidth_gb 跨 24 小时)
//
// 完成后通过 UsageRepo 的查询/聚合 API 校验数据可被正确读取。
// 测试结束后所有插入的数据 hard delete。
func TestUsageRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)

	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()

	// ------- 1) user -------
	username := fmt.Sprintf("usage_seed_user_%d", ts)
	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission) VALUES ($1, $2, 1, 2) RETURNING id`,
		username, "hash:disabled",
	).Scan(&userID); err != nil {
		t.Fatalf("insert user failed: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID) })

	// ------- 2) tenant -------
	tenantName := fmt.Sprintf("usage_seed_tenant_%d", ts)
	var tenantID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID); err != nil {
		t.Fatalf("insert tenant failed: %v", err)
	}
	// 租户本身由上面注册的 PurgeTenant 统一删除（t.Cleanup 后进先出，
	// PurgeTenant 注册得更晚、因而先跑，正好在删商品等之前清完租户）。

	// ------- 3) cloud_resource_type -------
	crtCode := fmt.Sprintf("usage_seed_crt_%d", ts)
	var crtID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status)
		 VALUES ($1, $2, $3, 0, 1) RETURNING id`,
		crtCode, "Usage Seed Compute", "seed",
	).Scan(&crtID); err != nil {
		t.Fatalf("insert cloud_resource_type failed: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crtID) })

	// ------- 4) product_category -------
	catCode := fmt.Sprintf("usage_seed_cat_%d", ts)
	var catID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, sort_order, status)
		 VALUES ($1, $2, 0, 1) RETURNING id`,
		"Usage Seed Cat", catCode,
	).Scan(&catID); err != nil {
		t.Fatalf("insert product_category failed: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID) })

	// ------- 5) product -------
	prodCode := fmt.Sprintf("usage_seed_prod_%d", ts)
	var productID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee,
		                      min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($1, $2, $3, $4, $5::jsonb, 0, 1, 999, true, 0, 1) RETURNING id`,
		catID, crtID, "Usage Seed Product", prodCode, `["postpaid"]`,
	).Scan(&productID); err != nil {
		t.Fatalf("insert product failed: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, productID) })

	// ------- 6) service_instance -------
	instanceName := fmt.Sprintf("usage_seed_si_%d", ts)
	var serviceInstanceID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO service_instances
			(tenant_id, product_id, name, specs, status, billing_type, current_price)
		 VALUES ($1, $2, $3, $4::jsonb, 1, 'postpaid', 0) RETURNING id`,
		tenantID, productID, instanceName, `{}`,
	).Scan(&serviceInstanceID); err != nil {
		t.Fatalf("insert service_instance failed: %v", err)
	}
	// 租户及其下挂数据（用量/实例/账单…）统一交给 PurgeTenant。
	// 这里原先只删用量和实例，出账任务给该租户生成的账单没人管，
	// 于是后面那句删 tenants 被外键挡住、错误又被吞掉，残留至今。
	t.Cleanup(func() { testsupport.PurgeTenant(t, ctx, pool, tenantID) })

	// ------- 7) usage_records: 10 条, cpu_hours / bandwidth_gb 横跨 24 小时 -------
	base := time.Now().Add(-24 * time.Hour).Truncate(time.Hour)
	type rec struct {
		metric string
		unit   string
		value  string
		hour   int
	}
	records := []rec{
		// cpu_hours: 5 条
		{"cpu_hours", "core_hour", "1.500000", 0},
		{"cpu_hours", "core_hour", "2.000000", 4},
		{"cpu_hours", "core_hour", "1.250000", 8},
		{"cpu_hours", "core_hour", "0.750000", 12},
		{"cpu_hours", "core_hour", "3.000000", 20},
		// bandwidth_gb: 5 条
		{"bandwidth_gb", "GB", "10.500000", 1},
		{"bandwidth_gb", "GB", "20.000000", 5},
		{"bandwidth_gb", "GB", "5.250000", 9},
		{"bandwidth_gb", "GB", "15.750000", 13},
		{"bandwidth_gb", "GB", "8.000000", 21},
	}
	insertedIDs := make([]int64, 0, len(records))
	for _, r := range records {
		start := base.Add(time.Duration(r.hour) * time.Hour)
		end := start.Add(time.Hour)
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO usage_records
				(service_instance_id, metric_name, metric_value, unit,
				 billing_period_start, billing_period_end, billed, source, recorded_at, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, false, 'metering_api', $7, $7) RETURNING id`,
			serviceInstanceID, r.metric, r.value, r.unit, start, end, time.Now(),
		).Scan(&id); err != nil {
			t.Fatalf("insert usage_record (%s @ +%dh) failed: %v", r.metric, r.hour, err)
		}
		insertedIDs = append(insertedIDs, id)
	}

	// ------- 8) 校验 COUNT -------
	var n int64
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM usage_records WHERE service_instance_id = $1`, serviceInstanceID,
	).Scan(&n); err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if n != int64(len(records)) {
		t.Errorf("expected %d usage_records got %d", len(records), n)
	}

	// ------- 9) UsageRepo: ListUsageRecord 查全部 -------
	r := NewUsageRepo()
	listRes := r.ListUsageRecord(ctx, &ListUsageRecordReq{
		Page:              1,
		Limit:             100,
		ServiceInstanceId: &serviceInstanceID,
	})
	if listRes == nil || listRes.Count != int64(len(records)) {
		t.Errorf("ListUsageRecord expected count=%d got %+v", len(records), listRes)
	}

	// ------- 10) ListUsageRecord 按 metric_code 过滤 -------
	cpu := "cpu_hours"
	cpuRes := r.ListUsageRecord(ctx, &ListUsageRecordReq{
		Page:              1,
		Limit:             100,
		ServiceInstanceId: &serviceInstanceID,
		MetricCode:        &cpu,
	})
	if cpuRes == nil || cpuRes.Count != 5 {
		t.Errorf("ListUsageRecord cpu_hours expected count=5 got %+v", cpuRes)
	}

	// ------- 11) ListUsageRecord 时间过滤 (前 12 小时) -------
	startStr := base.Format("2006-01-02 15:04:05")
	endStr := base.Add(12 * time.Hour).Format("2006-01-02 15:04:05")
	rangedRes := r.ListUsageRecord(ctx, &ListUsageRecordReq{
		Page:              1,
		Limit:             100,
		ServiceInstanceId: &serviceInstanceID,
		StartTime:         &startStr,
		EndTime:           &endStr,
	})
	if rangedRes == nil {
		t.Fatalf("ListUsageRecord ranged returned nil")
	}
	// 0h, 1h, 4h, 5h, 8h, 9h 的记录, 6 条 (period_end <= base+12h)
	if rangedRes.Count != 6 {
		t.Errorf("expected 6 records in first 12h window got %d", rangedRes.Count)
	}

	// ------- 12) AdminListUsageRecord with tenant filter -------
	adminRes := r.AdminListUsageRecord(ctx, &AdminListUsageRecordReq{
		Page:     1,
		Limit:    100,
		TenantId: &tenantID,
	})
	if adminRes == nil || adminRes.Count != int64(len(records)) {
		t.Errorf("AdminListUsageRecord tenant_id expected count=%d got %+v", len(records), adminRes)
	}

	// ------- 13) SummaryByServiceInstance 聚合 -------
	periodEnd := base.Add(24 * time.Hour)
	summary := r.SummaryByServiceInstance(ctx, &SummaryByServiceInstanceReq{
		ServiceInstanceId: serviceInstanceID,
		PeriodStart:       base,
		PeriodEnd:         periodEnd.Add(time.Hour), // 包含最后一条记录
	})
	if summary == nil || len(summary.Metrics) != 2 {
		t.Fatalf("SummaryByServiceInstance expected 2 metric groups got %+v", summary)
	}
	for _, m := range summary.Metrics {
		switch m.MetricCode {
		case "cpu_hours":
			if m.RecordCount != 5 {
				t.Errorf("cpu_hours record_count want 5 got %d", m.RecordCount)
			}
			// sum: 1.5 + 2 + 1.25 + 0.75 + 3 = 8.5
			if m.TotalQuantity != "8.5" {
				t.Errorf("cpu_hours total_quantity want 8.5 got %q", m.TotalQuantity)
			}
			if m.UnbilledCount != 5 {
				t.Errorf("cpu_hours unbilled_count want 5 got %d", m.UnbilledCount)
			}
		case "bandwidth_gb":
			if m.RecordCount != 5 {
				t.Errorf("bandwidth_gb record_count want 5 got %d", m.RecordCount)
			}
			// sum: 10.5 + 20 + 5.25 + 15.75 + 8 = 59.5
			if m.TotalQuantity != "59.5" {
				t.Errorf("bandwidth_gb total_quantity want 59.5 got %q", m.TotalQuantity)
			}
		default:
			t.Errorf("unexpected metric_code %q", m.MetricCode)
		}
	}

	// ------- 14) AdminCreateUsageRecord 手动录入路径 -------
	manualStart := time.Now().Truncate(time.Hour).Format("2006-01-02 15:04:05")
	manualEnd := time.Now().Add(time.Hour).Truncate(time.Hour).Format("2006-01-02 15:04:05")
	created, ok := r.AdminCreateUsageRecord(ctx, &AdminCreateUsageRecordReq{
		ServiceInstanceId: serviceInstanceID,
		MetricCode:        "requests",
		MetricName:        "API Requests",
		UsageValue:        "12345.000000",
		Unit:              "count",
		UsageStart:        manualStart,
		UsageEnd:          manualEnd,
	})
	if !ok || created == nil {
		t.Fatalf("AdminCreateUsageRecord failed")
	}
	if created.MetricName != "requests" {
		t.Errorf("AdminCreateUsageRecord metric_name want=requests got=%s", created.MetricName)
	}
	if string(created.Source) != UsageSourceManual {
		t.Errorf("AdminCreateUsageRecord source want=%s got=%s", UsageSourceManual, string(created.Source))
	}

	// ------- 15) MarkBilled -------
	if !r.MarkBilled(ctx, insertedIDs[0], 999999) {
		t.Errorf("MarkBilled failed")
	}
	if got := r.GetByID(ctx, insertedIDs[0]); got == nil || !got.Billed {
		t.Errorf("after MarkBilled expected billed=true got %+v", got)
	}
}
