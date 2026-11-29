package usage_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/usage"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/proto"
)

// usageTestFixture 在 DB 中插入完整链路: user → tenant → category → resource_type → product → service_instance → 5 usage_records (跨多个周期)
// 返回 cleanup 闭包, 调用方在 t.Cleanup 中调用。
type usageTestFixture struct {
	UserID            int64
	TenantID          int64
	ProductID         int64
	ServiceInstanceID int64
	UsageIDs          []int64
	BasePeriod        time.Time
}

func setupUsageFixture(t *testing.T) *usageTestFixture {
	t.Helper()
	pool := globals.DB.Pool
	ctx := context.Background()
	ts := time.Now().UnixNano()

	fx := &usageTestFixture{}

	if err := pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
		fmt.Sprintf("usvc_user_%d", ts),
	).Scan(&fx.UserID); err != nil {
		t.Fatalf("insert user failed: %v", err)
	}

	if err := pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		fx.UserID, fmt.Sprintf("usvc_tenant_%d", ts),
	).Scan(&fx.TenantID); err != nil {
		t.Fatalf("insert tenant failed: %v", err)
	}

	var crtID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1, 'CRT', 'seed', 0, 1) RETURNING id`,
		fmt.Sprintf("usvc_crt_%d", ts),
	).Scan(&crtID); err != nil {
		t.Fatalf("insert crt failed: %v", err)
	}

	var catID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, sort_order, status) VALUES ('Cat', $1, 0, 1) RETURNING id`,
		fmt.Sprintf("usvc_cat_%d", ts),
	).Scan(&catID); err != nil {
		t.Fatalf("insert category failed: %v", err)
	}

	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee,
		                      min_purchase_quantity, max_purchase_quantity, auto_provision, sort_order, status)
		 VALUES ($1, $2, 'Prod', $3, '["postpaid"]'::jsonb, 0, 1, 999, true, 0, 1) RETURNING id`,
		catID, crtID, fmt.Sprintf("usvc_prod_%d", ts),
	).Scan(&fx.ProductID); err != nil {
		t.Fatalf("insert product failed: %v", err)
	}

	if err := pool.QueryRow(ctx,
		`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, current_price)
		 VALUES ($1, $2, $3, '{}'::jsonb, 1, 'postpaid', 0) RETURNING id`,
		fx.TenantID, fx.ProductID, fmt.Sprintf("usvc_si_%d", ts),
	).Scan(&fx.ServiceInstanceID); err != nil {
		t.Fatalf("insert service_instance failed: %v", err)
	}

	// 5 条 usage_records, 跨多个 period: 0h / 6h / 12h / 18h / 24h
	fx.BasePeriod = time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	periods := []int{0, 6, 12, 18, 24}
	for i, h := range periods {
		start := fx.BasePeriod.Add(time.Duration(h) * time.Hour)
		end := start.Add(time.Hour)
		var id int64
		metric := "cpu_hours"
		if i%2 == 0 {
			metric = "bandwidth_gb"
		}
		if err := pool.QueryRow(ctx,
			`INSERT INTO usage_records (service_instance_id, metric_name, metric_value, unit,
			                           billing_period_start, billing_period_end, billed, source, recorded_at, created_at)
			 VALUES ($1, $2, $3, 'unit', $4, $5, false, 'metering_api', $6, $6) RETURNING id`,
			fx.ServiceInstanceID, metric, fmt.Sprintf("%d.000000", (i+1)*10), start, end, time.Now(),
		).Scan(&id); err != nil {
			t.Fatalf("insert usage_record %d: %v", i, err)
		}
		fx.UsageIDs = append(fx.UsageIDs, id)
	}

	t.Cleanup(func() {
		// 出账任务会给这个租户生成账单，而账单对 tenants 有外键 ——
		// 不先清掉，删租户就会静默失败，残留数据会污染后续测试。
		testsupport.PurgeTenant(t, ctx, pool, fx.TenantID)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, fx.ProductID)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crtID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.UserID)
	})
	return fx
}

func TestUsageService_AdminListUsageRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	fx := setupUsageFixture(t)

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	// 按 tenant_id 过滤, 应能看到 5 条
	req := &usage.AdminListUsageRecordReq{
		Page:     1,
		Limit:    50,
		TenantId: &fx.TenantID,
	}
	resp, retCode := s.AdminListUsageRecord(ctx, c, req)
	if retCode != code.UsageQuerySuccess {
		t.Errorf("AdminListUsageRecord code want=%d got=%d", code.UsageQuerySuccess, retCode)
	}
	if resp.Count != 5 {
		t.Errorf("AdminListUsageRecord count want=5 got=%d", resp.Count)
	}

	// 按 service_instance_id 过滤 + 时间区间 (前 18 小时)
	startStr := fx.BasePeriod.Format("2006-01-02 15:04:05")
	endStr := fx.BasePeriod.Add(13 * time.Hour).Format("2006-01-02 15:04:05")
	req2 := &usage.AdminListUsageRecordReq{
		Page:              1,
		Limit:             50,
		ServiceInstanceId: &fx.ServiceInstanceID,
		StartTime:         &startStr,
		EndTime:           &endStr,
	}
	resp2, _ := s.AdminListUsageRecord(ctx, c, req2)
	// 周期落入 [base, base+13h] 的: 0h/+1h, 6h/+7h, 12h/+13h => 3 条
	if resp2.Count != 3 {
		t.Errorf("AdminListUsageRecord ranged count want=3 got=%d", resp2.Count)
	}

	// 非法时间区间 (start > end)
	bad1 := "2030-01-01 00:00:00"
	bad2 := "2020-01-01 00:00:00"
	badReq := &usage.AdminListUsageRecordReq{
		Page:      1,
		Limit:     10,
		StartTime: &bad1,
		EndTime:   &bad2,
	}
	if _, retCode := s.AdminListUsageRecord(ctx, c, badReq); retCode != code.UsageInvalidDateRange {
		t.Errorf("expected UsageInvalidDateRange got=%d", retCode)
	}
}

func TestUsageService_AdminCreateUsageRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	fx := setupUsageFixture(t)

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	manualStart := time.Now().Truncate(time.Hour).Format("2006-01-02 15:04:05")
	manualEnd := time.Now().Add(time.Hour).Truncate(time.Hour).Format("2006-01-02 15:04:05")

	// 正常路径: cpu_hours
	req := &usage.AdminCreateUsageRecordReq{
		ServiceInstanceId: fx.ServiceInstanceID,
		MetricCode:        "cpu_hours",
		MetricName:        "CPU Hours",
		UsageValue:        "5.500000",
		Unit:              "core_hour",
		UsageStart:        manualStart,
		UsageEnd:          manualEnd,
	}
	if resp, retCode := s.AdminCreateUsageRecord(ctx, c, req); retCode != code.UsageSuccess {
		t.Errorf("AdminCreateUsageRecord want=%d got=%d resp=%+v", code.UsageSuccess, retCode, resp)
	}

	// 用 proto.Clone 而不是 `bad := *req`：这些 Req 结构体内嵌
	// protoimpl.MessageState（含 sync.Mutex），按值拷贝会连锁一起复制，go vet 报错。
	cloneReq := func() *usage.AdminCreateUsageRecordReq {
		return proto.Clone(req).(*usage.AdminCreateUsageRecordReq)
	}

	// 非法 metric_code
	bad := cloneReq()
	bad.MetricCode = "unknown_metric"
	if _, retCode := s.AdminCreateUsageRecord(ctx, c, bad); retCode != code.InvalidMetricCode {
		t.Errorf("expected InvalidMetricCode got=%d", retCode)
	}

	// 不存在的 service_instance
	bad2 := cloneReq()
	bad2.ServiceInstanceId = 0
	if _, retCode := s.AdminCreateUsageRecord(ctx, c, bad2); retCode != code.InvalidServiceInstance {
		t.Errorf("expected InvalidServiceInstance got=%d", retCode)
	}

	// 非法时间区间: start >= end
	bad3 := cloneReq()
	bad3.UsageStart = manualEnd
	bad3.UsageEnd = manualStart
	if _, retCode := s.AdminCreateUsageRecord(ctx, c, bad3); retCode != code.InvalidUsagePeriod {
		t.Errorf("expected InvalidUsagePeriod got=%d", retCode)
	}
}

func TestUsageService_ListUsageRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	fx := setupUsageFixture(t)

	ctx := context.Background()
	c := app.NewContext(1)
	c.Set("tenant_id", fx.TenantID)

	s := Get()

	// 查询自己的所有用量
	req := &usage.ListUsageRecordReq{
		Page:              1,
		Limit:             50,
		ServiceInstanceId: &fx.ServiceInstanceID,
	}
	resp, retCode := s.ListUsageRecord(ctx, c, req)
	if retCode != code.UsageQuerySuccess {
		t.Errorf("ListUsageRecord code want=%d got=%d", code.UsageQuerySuccess, retCode)
	}
	if resp.Count != 5 {
		t.Errorf("ListUsageRecord count want=5 got=%d", resp.Count)
	}

	// 校验排序: period_start DESC
	if len(resp.List) >= 2 {
		if resp.List[0].UsageStart < resp.List[1].UsageStart {
			t.Errorf("ListUsageRecord not ordered by period_start DESC: %s vs %s",
				resp.List[0].UsageStart, resp.List[1].UsageStart)
		}
	}

	// 按 metric_code 过滤
	bw := "bandwidth_gb"
	req2 := &usage.ListUsageRecordReq{
		Page:              1,
		Limit:             50,
		ServiceInstanceId: &fx.ServiceInstanceID,
		MetricCode:        &bw,
	}
	resp2, _ := s.ListUsageRecord(ctx, c, req2)
	// fixture: i=0/2/4 → bandwidth_gb (3 条)
	if resp2.Count != 3 {
		t.Errorf("ListUsageRecord bandwidth_gb count want=3 got=%d", resp2.Count)
	}
	for _, item := range resp2.List {
		if item.MetricCode != "bandwidth_gb" {
			t.Errorf("expected metric_code=bandwidth_gb got=%s", item.MetricCode)
		}
	}

	// 非法时间区间
	a := "2030-01-01 00:00:00"
	b := "2020-01-01 00:00:00"
	bad := &usage.ListUsageRecordReq{
		Page:      1,
		Limit:     10,
		StartTime: &a,
		EndTime:   &b,
	}
	if _, retCode := s.ListUsageRecord(ctx, c, bad); retCode != code.UsageInvalidDateRange {
		t.Errorf("expected UsageInvalidDateRange got=%d", retCode)
	}
}
