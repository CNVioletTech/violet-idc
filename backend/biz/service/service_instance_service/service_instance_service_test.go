package service_instance_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// fixture 持有一组测试 ID
type fixture struct {
	userId         int64
	tenantId       int64
	categoryId     int64
	resourceTypeId int64
	productId      int64
	instanceId     int64
	cleanup        func()
}

// setupFixture 通过原生 SQL 准备 user→tenant→product_category→cloud_resource_type→product→service_instance
func setupFixture(t *testing.T, status int16) *fixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}

	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()

	fx := &fixture{}

	// user
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission) VALUES ($1, $2, 1, 2) RETURNING id`,
		fmt.Sprintf("si_t_user_%d", ts), "hash:disabled",
	).Scan(&fx.userId); err != nil {
		t.Skipf("setup: user insert failed (db unreachable?): %v", err)
	}

	// tenant
	if err := pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		fx.userId, fmt.Sprintf("si_t_tenant_%d", ts),
	).Scan(&fx.tenantId); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userId)
		t.Fatalf("setup: tenant insert failed: %v", err)
	}

	// product category
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, status, sort_order)
		 VALUES ($1, $2, 1, 0) RETURNING id`,
		fmt.Sprintf("si_t_cat_%d", ts), fmt.Sprintf("si_t_cat_%d", ts),
	).Scan(&fx.categoryId); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, fx.tenantId)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userId)
		t.Fatalf("setup: product_category insert failed: %v", err)
	}

	// cloud resource type
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (name, code, provisioner_type, status)
		 VALUES ($1, $2, 'noop', 1) RETURNING id`,
		fmt.Sprintf("si_t_rt_%d", ts), fmt.Sprintf("si_t_rt_%d", ts),
	).Scan(&fx.resourceTypeId); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, fx.categoryId)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, fx.tenantId)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userId)
		t.Fatalf("setup: cloud_resource_type insert failed: %v", err)
	}

	// product
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, billing_cycles,
		 setup_fee, min_purchase_quantity, max_purchase_quantity, auto_provision, status)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, 0, 1, 999, true, 1) RETURNING id`,
		fx.categoryId, fx.resourceTypeId, "si_t_product", fmt.Sprintf("si_t_p_%d", ts),
		`["prepaid"]`, `["monthly"]`,
	).Scan(&fx.productId); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, fx.resourceTypeId)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, fx.categoryId)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, fx.tenantId)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userId)
		t.Fatalf("setup: product insert failed: %v", err)
	}

	// service_instance
	now := time.Now()
	expireAt := now.AddDate(0, 1, 0)
	if err := pool.QueryRow(ctx,
		`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type,
		 billing_cycle, current_price, auto_renew, purchased_at, expires_at, next_billing_at)
		 VALUES ($1, $2, $3, $4::jsonb, $5, 'prepaid', 'monthly', '9.99', false, $6, $7, $7) RETURNING id`,
		fx.tenantId, fx.productId, fmt.Sprintf("si_t_inst_%d", ts),
		`{"cpu":2}`, status, now, expireAt,
	).Scan(&fx.instanceId); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, fx.productId)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, fx.resourceTypeId)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, fx.categoryId)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, fx.tenantId)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userId)
		t.Fatalf("setup: service_instance insert failed: %v", err)
	}

	fx.cleanup = func() {
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, fx.instanceId)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, fx.productId)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, fx.resourceTypeId)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, fx.categoryId)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, fx.tenantId)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fx.userId)
	}
	return fx
}

func TestServiceInstanceService_AdminListServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	tid := fx.tenantId
	req := &service_instance.AdminListServiceInstanceReq{Page: 1, Limit: 50, TenantId: &tid}
	resp, codeRes := s.AdminListServiceInstance(ctx, c, req)
	if codeRes != code.Success {
		t.Fatalf("AdminListServiceInstance code=%d", codeRes)
	}
	if resp == nil || resp.Count < 1 {
		t.Fatalf("expected at least 1 record, got %v", resp)
	}
}

func TestServiceInstanceService_AdminGetServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	resp, codeRes := s.AdminGetServiceInstance(ctx, c, &service_instance.AdminGetServiceInstanceReq{Id: fx.instanceId})
	if codeRes != code.Success {
		t.Fatalf("AdminGetServiceInstance code=%d", codeRes)
	}
	if resp.Id != fx.instanceId {
		t.Fatalf("expected id %d, got %d", fx.instanceId, resp.Id)
	}
}

func TestServiceInstanceService_AdminGetNotFound(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	_, codeRes := s.AdminGetServiceInstance(ctx, c, &service_instance.AdminGetServiceInstanceReq{Id: -1})
	if codeRes != code.ServiceInstanceNotFound {
		t.Fatalf("expected ServiceInstanceNotFound, got %d", codeRes)
	}
}

func TestServiceInstanceService_AdminUpdateServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	remark := "updated by test"
	req := &service_instance.AdminUpdateServiceInstanceReq{Id: fx.instanceId, Remark: &remark}
	_, codeRes := s.AdminUpdateServiceInstance(ctx, c, req)
	if codeRes != code.Success {
		t.Fatalf("AdminUpdateServiceInstance code=%d", codeRes)
	}
}

func TestServiceInstanceService_AdminSuspendUnsuspend(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	r := repo.NewServiceInstanceRepo()

	reason := "ops audit"
	_, codeRes := s.AdminSuspendServiceInstance(ctx, c, &service_instance.AdminActionServiceInstanceReq{Id: fx.instanceId, Reason: &reason})
	if codeRes != code.Success {
		t.Fatalf("AdminSuspendServiceInstance code=%d", codeRes)
	}
	got := r.AdminGetServiceInstance(ctx, fx.instanceId)
	if got == nil || got.Status != repo.ServiceInstanceStatusSuspended {
		t.Fatalf("expected status=suspended after suspend, got %+v", got)
	}

	_, codeRes = s.AdminUnsuspendServiceInstance(ctx, c, &service_instance.AdminActionServiceInstanceReq{Id: fx.instanceId})
	if codeRes != code.Success {
		t.Fatalf("AdminUnsuspendServiceInstance code=%d", codeRes)
	}
	got = r.AdminGetServiceInstance(ctx, fx.instanceId)
	if got == nil || got.Status != repo.ServiceInstanceStatusActive {
		t.Fatalf("expected status=active after unsuspend, got %+v", got)
	}
}

func TestServiceInstanceService_AdminTerminateServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	reason := "violation"
	_, codeRes := s.AdminTerminateServiceInstance(ctx, c, &service_instance.AdminActionServiceInstanceReq{Id: fx.instanceId, Reason: &reason})
	if codeRes != code.Success {
		t.Fatalf("AdminTerminateServiceInstance code=%d", codeRes)
	}
	got := repo.NewServiceInstanceRepo().AdminGetServiceInstance(ctx, fx.instanceId)
	if got == nil || got.Status != repo.ServiceInstanceStatusTerminated {
		t.Fatalf("expected status=terminated, got %+v", got)
	}
}

func TestServiceInstanceService_AdminRenewServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	r := repo.NewServiceInstanceRepo()
	before := r.AdminGetServiceInstance(ctx, fx.instanceId)
	if before == nil {
		t.Fatalf("setup: cannot find instance before renew")
	}
	c.Set("tenant_id", fx.tenantId) // 用户端接口需注入租户身份（所有权 fail-closed 校验）
	beforeExpire := time.Time(before.ExpiresAt)

	periods := int32(2)
	_, codeRes := s.AdminRenewServiceInstance(ctx, c, &service_instance.AdminRenewServiceInstanceReq{
		Id: fx.instanceId, BillingCycle: 1, Periods: &periods,
	})
	if codeRes != code.Success {
		t.Fatalf("AdminRenewServiceInstance code=%d", codeRes)
	}

	after := r.AdminGetServiceInstance(ctx, fx.instanceId)
	if after == nil {
		t.Fatalf("AdminRenew: cannot find instance after renew")
	}
	afterExpire := time.Time(after.ExpiresAt)
	if !afterExpire.After(beforeExpire) {
		t.Fatalf("expected expires_at to advance: before=%v after=%v", beforeExpire, afterExpire)
	}
}

func TestServiceInstanceService_ListServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	c.Set("tenant_id", fx.tenantId)
	s := Get()

	req := &service_instance.ListServiceInstanceReq{Page: 1, Limit: 50}
	resp, codeRes := s.ListServiceInstance(ctx, c, req)
	if codeRes != code.Success {
		t.Fatalf("ListServiceInstance code=%d", codeRes)
	}
	if resp == nil || resp.Count < 1 {
		t.Fatalf("expected at least 1 record, got %v", resp)
	}
}

func TestServiceInstanceService_GetServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	c.Set("tenant_id", fx.tenantId)
	s := Get()

	resp, codeRes := s.GetServiceInstance(ctx, c, &service_instance.GetServiceInstanceReq{Id: fx.instanceId})
	if codeRes != code.Success {
		t.Fatalf("GetServiceInstance code=%d", codeRes)
	}
	if resp.Id != fx.instanceId {
		t.Fatalf("expected id %d, got %d", fx.instanceId, resp.Id)
	}
}

func TestServiceInstanceService_GetServiceInstance_OtherTenantForbidden(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	c.Set("tenant_id", int64(999999999))
	s := Get()

	_, codeRes := s.GetServiceInstance(ctx, c, &service_instance.GetServiceInstanceReq{Id: fx.instanceId})
	if codeRes != code.ServiceInstanceNotFound {
		t.Fatalf("expected ServiceInstanceNotFound for other tenant, got %d", codeRes)
	}
}

func TestServiceInstanceService_RenewServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	r := repo.NewServiceInstanceRepo()
	before := r.AdminGetServiceInstance(ctx, fx.instanceId)
	if before == nil {
		t.Fatalf("setup: cannot find instance before renew")
	}
	c.Set("tenant_id", fx.tenantId) // 用户端接口需注入租户身份（所有权 fail-closed 校验）
	beforeExpire := time.Time(before.ExpiresAt)

	periods := int32(1)
	req := &service_instance.RenewServiceInstanceReq{Id: fx.instanceId, BillingCycle: 1, Periods: &periods}
	resp, codeRes := s.RenewServiceInstance(ctx, c, req)
	if codeRes != code.Success {
		t.Fatalf("RenewServiceInstance code=%d", codeRes)
	}

	// 两步式：续费返回待支付订单，支付前实例周期不变
	if resp.OrderId <= 0 || resp.OrderNo == "" {
		t.Fatalf("expected pending renew order, got resp=%+v", resp)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM order_items WHERE order_id = $1", resp.OrderId)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM orders WHERE id = $1", resp.OrderId)
	}()
	after := r.AdminGetServiceInstance(ctx, fx.instanceId)
	if !time.Time(after.ExpiresAt).Equal(beforeExpire) {
		t.Fatalf("expected cycle unchanged before payment: before=%v after=%v", beforeExpire, time.Time(after.ExpiresAt))
	}

	// 支付成功后由 provisioning 延长周期
	if !repo.NewOrderRepo().MarkPaid(ctx, resp.OrderId, "balance", resp.PayableAmount) {
		t.Fatal("mark renew order paid failed")
	}
	if err := ProvisionFromOrder(ctx, resp.OrderId); err != nil {
		t.Fatalf("provision renew order failed: %v", err)
	}
	renewed := r.AdminGetServiceInstance(ctx, fx.instanceId)
	if !time.Time(renewed.ExpiresAt).After(beforeExpire) {
		t.Fatalf("expected cycle_end advanced after payment: before=%v after=%v", beforeExpire, time.Time(renewed.ExpiresAt))
	}
}

func TestServiceInstanceService_UpgradeServiceInstance_Inactive(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusSuspended)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	req := &service_instance.UpgradeServiceInstanceReq{Id: fx.instanceId}
	_, codeRes := s.UpgradeServiceInstance(ctx, c, req)
	if codeRes != code.UpgradeNotAllowed {
		t.Fatalf("expected UpgradeNotAllowed, got %d", codeRes)
	}
}

func TestServiceInstanceService_DowngradeServiceInstance_Inactive(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusSuspended)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	req := &service_instance.DowngradeServiceInstanceReq{Id: fx.instanceId}
	_, codeRes := s.DowngradeServiceInstance(ctx, c, req)
	if codeRes != code.DowngradeNotAllowed {
		t.Fatalf("expected DowngradeNotAllowed, got %d", codeRes)
	}
}

func TestServiceInstanceService_DeleteServiceInstance(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	c.Set("tenant_id", fx.tenantId) // 用户端接口需注入租户身份（所有权 fail-closed 校验）
	s := Get()
	reason := "no longer needed"

	req := &service_instance.DeleteServiceInstanceReq{Id: fx.instanceId, Reason: &reason}
	_, codeRes := s.DeleteServiceInstance(ctx, c, req)
	if codeRes != code.Success {
		t.Fatalf("DeleteServiceInstance code=%d", codeRes)
	}
	// 退订只翻状态，不软删：后台/CRM 仍要能看到这台机器（2026-09-13 内测反馈）
	got := repo.NewServiceInstanceRepo().AdminGetServiceInstance(ctx, fx.instanceId)
	if got == nil {
		t.Fatalf("expected instance still visible to admin after unsubscribe")
	}
	if got.Status != repo.ServiceInstanceStatusTerminated {
		t.Fatalf("expected status=terminated after unsubscribe, got %d", got.Status)
	}
}
