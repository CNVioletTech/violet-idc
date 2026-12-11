package billing_engine

// 客户自己续费不能解除管理员的暂停（代码审查 2026-12-10 renew-05）。
//
// 管理员因违规 / 风控暂停了一台没开自动续费的机器，它在暂停中到期：到期处理把「已暂停」改成「已过期」，
// 同时把管理员暂停的标记（extra.suspension.code=admin）清掉；客户随后自己付一笔续费单，续费把「已过期」
// 改回「运行中」，还当场去上游解除暂停——管理员的暂停被客户付一次续费就绕过了。客户可以自己关掉自动续费、
// 等到期来故意走这条路。
// 现在到期时管理员暂停的标记留着（客户照样看到「已过期」）；客户续费只延长到期，回到「已暂停」，不去上游解封。
// 不是管理员暂停的（正常到期的）续费后照旧回到运行中、上游解除暂停。
//
// 全程走真实入口：后台暂停、客户关自动续费、每天的到期处理、续费单付款后开通（ProvisionFromOrder）。
// 渠道用 lifecycle_autorenew_test.go 的 renewFake（按上游 ID 计数，不连上游）。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func TestCustomerRenewKeepsAdminSuspension(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, renewFakeName, true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), renewFakeName, false) }()

	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	uid := one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcfs-u-"+sfx)
	tenant := one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcfs') RETURNING id`, uid)
	cat := one(`INSERT INTO product_categories (name, code) VALUES ('lcfs', $1) RETURNING id`, "lcfs-cat-"+sfx)
	crt := one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'lcfs', $2) RETURNING id`, "lcfs-crt-"+sfx, renewFakeName)
	pid := one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'lcfs', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "lcfs-p-"+sfx)
	var orders []int64
	defer func() {
		for _, id := range orders {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM order_items WHERE order_id = $1`, id)
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, id)
		}
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}()

	// 两台转售机器，运行中，开着自动续费，下周到期
	expires := time.Now().Add(7 * 24 * time.Hour).Truncate(time.Second)
	inst := func(name string) (int64, string) {
		t.Helper()
		ext := "lcfs-" + name + "-" + sfx
		id := one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		                   billing_status, current_price, auto_renew, expires_at, extra)
			VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'monthly', 'normal', 10, true, $4, '{}'::jsonb) RETURNING id`,
			tenant, pid, name, expires)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext); err != nil {
			t.Fatal(err)
		}
		return id, ext
	}
	banned, extBanned := inst("banned") // 管理员因违规暂停
	normal, extNormal := inst("normal") // 正常到期（对照）
	svc := service_instance_service.Get()

	// 1. 管理员因违规暂停（真实的后台暂停入口，上游跟着暂停）
	note, cust := "发垃圾邮件被投诉，勿解封", "违规，已暂停"
	if _, rc := svc.AdminSuspendServiceInstance(ctx, app.NewContext(0),
		&service_instance.AdminActionServiceInstanceReq{Id: banned, Reason: &note, CustomerReason: &cust}); rc != code.Success {
		t.Fatalf("后台暂停失败 rc=%d", rc)
	}
	// 2. 客户自己把自动续费关掉（暂停中也允许）；对照那台也关掉
	for _, id := range []int64{banned, normal} {
		c := app.NewContext(0)
		c.Set("tenant_id", tenant)
		off := int32(0)
		if _, rc := svc.SetAutoRenew(ctx, c, id, &service_instance_service.SetAutoRenewReq{AutoRenew: &off}); rc != code.Success && rc != code.ServiceInstanceSuccess {
			t.Fatalf("关自动续费失败 si=%d rc=%d", id, rc)
		}
	}
	// 3. 到期（每天的到期处理）
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, id := range []int64{banned, normal} {
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE service_instances SET expires_at = $2 WHERE id = $1`, id, expired); err != nil {
			t.Fatal(err)
		}
	}
	runBillingCycleCheck(ctx, &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7})
	stateOf := func(id int64) (int16, string) {
		var st int16
		var sc string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(extra->$2::text->>'code', '') FROM service_instances WHERE id = $1`,
			id, suspendreason.ExtraKey).Scan(&st, &sc)
		return st, sc
	}
	if st, sc := stateOf(banned); st != repo.ServiceInstanceStatusExpired || sc != suspendreason.CodeAdmin {
		t.Fatalf("管理员暂停的机器到期后应是「已过期」、管理员暂停的标记留着：status=%d suspension.code=%q", st, sc)
	}

	// 4. 客户付了一笔 1 个月的续费单（续费单付款后开通，和真实支付回调同一个入口）
	pay := func(siID int64) {
		t.Helper()
		orderRepo := repo.NewOrderRepo()
		ord := &entity.Order{TenantId: tenant, OrderNo: fmt.Sprintf("LCFS%d", time.Now().UnixNano()), Type: "renew", Status: 0,
			TotalAmount: "10.00", DiscountAmount: "0.00", PayableAmount: "10.00", PaidAmount: "0.00",
			ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute))}
		item := &entity.OrderItem{ProductId: pid, ProductName: "lcfs", Quantity: 1, UnitPrice: "10.00", Amount: "10.00",
			Type: "renew", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly"), ServiceInstanceId: zeronull.Int8(siID)}
		if !orderRepo.CreateOrderWithItems(ctx, ord, []*entity.OrderItem{item}) {
			t.Fatal("建续费单失败")
		}
		orders = append(orders, ord.Id)
		if !orderRepo.MarkPaid(ctx, ord.Id, "balance", "10.00") {
			t.Fatal("续费单标记已付失败")
		}
		if err := service_instance_service.ProvisionFromOrder(ctx, ord.Id); err != nil {
			t.Fatalf("续费单开通失败: %v", err)
		}
	}
	unBanned, unNormal := renewFakeCount("unsuspend", extBanned), renewFakeCount("unsuspend", extNormal)
	pay(banned)
	pay(normal)

	var expBanned time.Time
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, banned).Scan(&expBanned)
	st, sc := stateOf(banned)
	t.Logf("管理员暂停的那台续费后：status=%d suspension.code=%q 到期 %s，上游解除暂停 %d 次、续费同步 %d 次",
		st, sc, expBanned.Local().Format("2006-01-02 15:04"), renewFakeCount("unsuspend", extBanned)-unBanned, renewFakeCount("renew", extBanned))
	if st != repo.ServiceInstanceStatusSuspended || sc != suspendreason.CodeAdmin {
		t.Errorf("客户续费不应解除管理员的暂停：应回到「已暂停」并留着标记，得到 status=%d suspension.code=%q", st, sc)
	}
	if n := renewFakeCount("unsuspend", extBanned) - unBanned; n != 0 {
		t.Errorf("客户续费不应去上游解除管理员的暂停，解除了 %d 次", n)
	}
	if !expBanned.Equal(expired.AddDate(0, 1, 0)) {
		t.Errorf("客户付了钱，到期应照样延长 1 个月到 %s，得到 %s", expired.AddDate(0, 1, 0).Format("2006-01-02 15:04"), expBanned.Local().Format("2006-01-02 15:04"))
	}
	var text string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra->$2::text->>'text', '') FROM service_instances WHERE id = $1`, banned, suspendreason.ExtraKey).Scan(&text)
	if text != cust {
		t.Errorf("客户看到的暂停说明应还是管理员填的「%s」，得到 %q", cust, text)
	}

	// 对照：正常到期的，续费后回到运行中，上游解除暂停
	if st, sc := stateOf(normal); st != repo.ServiceInstanceStatusActive || sc != "" {
		t.Errorf("正常到期的机器续费后应回到运行中、没有暂停标记，得到 status=%d suspension.code=%q", st, sc)
	}
	if n := renewFakeCount("unsuspend", extNormal) - unNormal; n != 1 {
		t.Errorf("正常到期的机器续费后应去上游解除暂停一次，得到 %d 次", n)
	}
}
