package billing_engine

// 客户付了续费单，欠费标记同一句清掉（2.6.3.1 A1；反驳型复核撞出来的老问题，复现用例改写成正式测试）。
//
// 预付费、开着自动续费、余额不够：到期那一轮扣款失败 → 标欠费（billing_status='overdue'、extra.overdue_since），
// 机器照跑；宽限期满 overdue_check 暂停（status=2、grace_period），保留期满终止。客户这时自己付一张续费单
// （ProvisionFromOrder → provisionRenew → repo.renewExtend）：以前只延到期日、只把 3 改回 1，不碰欠费标记——
//   - 还没被暂停的：付完钱 billing_status 还是 overdue，overdue_check 照样按 overdue_since 把它暂停、再终止；
//   - 已经欠费暂停的：付完钱 status 还是 2，上游不解除暂停，保留期满被终止。
// 现在续费那一句和自动续费扣款成功那句同一口径：恢复 normal、欠费暂停的改回运行中并去上游解除暂停。
// 需要真实 PostgreSQL。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

type overdueRenewFix struct {
	t      *testing.T
	ctx    context.Context
	sfx    string
	tenant int64
	acct   int64
	pid    int64
	orders []int64
}

func newOverdueRenewFix(t *testing.T) *overdueRenewFix {
	t.Helper()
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
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), renewFakeName, false) })
	f := &overdueRenewFix{t: t, ctx: ctx, sfx: fmt.Sprintf("%d", time.Now().UnixNano())}
	uid := f.one(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "ovr-u-"+f.sfx)
	f.tenant = f.one(`INSERT INTO tenants (user_id, name) VALUES ($1, 'ovr') RETURNING id`, uid)
	// 余额 0：自动续费一定扣不成
	f.acct = f.one(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status)
		 VALUES ($1, 'cash', 'CNY', 'ovr cash', 0, 0, 0, 0, 0, 1, 1) RETURNING id`, f.tenant)
	cat := f.one(`INSERT INTO product_categories (name, code) VALUES ('ovr', $1) RETURNING id`, "ovr-cat-"+f.sfx)
	crt := f.one(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'ovr', $2) RETURNING id`, "ovr-crt-"+f.sfx, renewFakeName)
	f.pid = f.one(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'ovr', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "ovr-p-"+f.sfx)
	t.Cleanup(func() {
		ctx := context.Background()
		for _, id := range f.orders {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM order_items WHERE order_id = $1`, id)
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, id)
		}
		tenant := f.tenant
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_transactions WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, f.acct)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, f.pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	return f
}

func (f *overdueRenewFix) one(sql string, args ...any) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *overdueRenewFix) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := globals.DB.Pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// inst 一台开着自动续费、一小时前到期的预付费转售机器（每期 10 元）。
func (f *overdueRenewFix) inst(name string, expired time.Time) (int64, string) {
	f.t.Helper()
	id := f.one(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
	                   billing_status, current_price, auto_renew, expires_at, extra)
		VALUES ($1, $2, $3, '{}'::jsonb, 1, 'prepaid', 'monthly', 'normal', 10, true, $4, '{}'::jsonb) RETURNING id`,
		f.tenant, f.pid, name, expired)
	ext := "ovr-" + name + "-" + f.sfx
	f.exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
		VALUES ($1, $2, 0, $3, 'active')`, id, renewFakeName, ext)
	return id, ext
}

// pay 客户付一张 1 个月的续费单（建单 → 标记已付 → ProvisionFromOrder，和真实支付回调同一个入口）。
func (f *overdueRenewFix) pay(siID int64) {
	f.t.Helper()
	orderRepo := repo.NewOrderRepo()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("OVR%d", time.Now().UnixNano()), Type: "renew", Status: 0,
		TotalAmount: "10.00", DiscountAmount: "0.00", PayableAmount: "10.00", PaidAmount: "0.00",
		ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute))}
	item := &entity.OrderItem{ProductId: f.pid, ProductName: "ovr", Quantity: 1, UnitPrice: "10.00", Amount: "10.00",
		Type: "renew", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly"), ServiceInstanceId: zeronull.Int8(siID)}
	if !orderRepo.CreateOrderWithItems(f.ctx, ord, []*entity.OrderItem{item}) {
		f.t.Fatal("建续费单失败")
	}
	f.orders = append(f.orders, ord.Id)
	if !orderRepo.MarkPaid(f.ctx, ord.Id, "alipay", "10.00") {
		f.t.Fatal("续费单标记已付失败")
	}
	if err := service_instance_service.ProvisionFromOrder(f.ctx, ord.Id); err != nil {
		f.t.Fatalf("续费单开通失败: %v", err)
	}
}

func (f *overdueRenewFix) state(id int64) (st int16, bs string, exp time.Time) {
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT status, COALESCE(billing_status, ''), expires_at FROM service_instances WHERE id = $1`, id).Scan(&st, &bs, &exp)
	return
}

var overdueRenewCfg = &config.BillingConfig{JobsEnabled: true, MeteredMode: "invoice", InvoiceDueDays: 7, GraceDays: 3, RetainDays: 7}

// A1-a：自动续费扣款失败进入欠费（还在跑），客户自己付了续费单。付完以后 overdue_check 不应再把它暂停 / 终止。
func TestPaidRenewalClearsOverdue(t *testing.T) {
	f := newOverdueRenewFix(t)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	si, ext := f.inst("a", expired)

	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 余额 0：扣款失败 → markInstanceOverdue
	st, bs, _ := f.state(si)
	if bs != "overdue" || st != repo.ServiceInstanceStatusActive {
		t.Fatalf("前置不成立：自动续费扣款失败后应是 status=1 billing_status=overdue，得到 %d %q", st, bs)
	}

	f.pay(si) // 客户自己付了一张续费单（走支付宝，不走余额）
	st, bs, exp := f.state(si)
	t.Logf("客户付完续费单：status=%d billing_status=%q 到期 %s", st, bs, exp.Local().Format("2006-01-02 15:04"))

	// 宽限期（3 天）过了：每天 06:00 的 overdue_check
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '4 days')) WHERE id = $1`, si)
	susp0 := renewFakeCount("suspend", ext)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	st2, bs2, _ := f.state(si)
	t.Logf("宽限期后 overdue_check：status=%d billing_status=%q，上游暂停 %d 次", st2, bs2, renewFakeCount("suspend", ext)-susp0)

	// 保留期（7 天）也过了
	f.exec(`UPDATE service_instances SET suspended_at = NOW() - interval '8 days' WHERE id = $1 AND suspended_at IS NOT NULL`, si)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	st3, bs3, _ := f.state(si)
	t.Logf("保留期后 overdue_check：status=%d billing_status=%q，上游退订 %d 次", st3, bs3, renewFakeCount("terminate", ext))

	if bs != "normal" {
		t.Errorf("客户已付清续费，billing_status 应回到 normal，实际 %q（续费不清欠费标记）", bs)
	}
	if st2 != repo.ServiceInstanceStatusActive {
		t.Errorf("客户已付续费、到期日在一个月后，overdue_check 不应暂停它，实际 status=%d", st2)
	}
	if st3 == repo.ServiceInstanceStatusTerminated {
		t.Errorf("客户已付续费，保留期满被终止（status=4），上游退订 %d 次", renewFakeCount("terminate", ext))
	}
}

// A1-b：已经欠费暂停（status=2、grace_period）的预付费机器，客户付了续费单。应恢复运行、上游解除暂停。
func TestPaidRenewalResumesOverdueSuspended(t *testing.T) {
	f := newOverdueRenewFix(t)
	expired := time.Now().Add(-5 * 24 * time.Hour).Truncate(time.Second)
	si, ext := f.inst("b", expired)
	runBillingCycleCheck(f.ctx, overdueRenewCfg) // 扣款失败 → overdue
	f.exec(`UPDATE service_instances SET extra = jsonb_set(extra, '{overdue_since}', to_jsonb(NOW() - interval '4 days')) WHERE id = $1`, si)
	runOverdueCheck(f.ctx, overdueRenewCfg) // 宽限期满 → 欠费暂停
	st, bs, _ := f.state(si)
	if st != repo.ServiceInstanceStatusSuspended || bs != "grace_period" {
		t.Fatalf("前置不成立：应已欠费暂停（status=2 grace_period），得到 %d %q", st, bs)
	}

	un0 := renewFakeCount("unsuspend", ext)
	f.pay(si)
	st, bs, exp := f.state(si)
	t.Logf("客户付完续费单：status=%d billing_status=%q 到期 %s，上游解除暂停 %d 次", st, bs, exp.Local().Format("2006-01-02 15:04"), renewFakeCount("unsuspend", ext)-un0)

	f.exec(`UPDATE service_instances SET suspended_at = NOW() - interval '8 days' WHERE id = $1`, si)
	runOverdueCheck(f.ctx, overdueRenewCfg)
	st3, _, _ := f.state(si)
	t.Logf("保留期后 overdue_check：status=%d，上游退订 %d 次", st3, renewFakeCount("terminate", ext))

	if st != repo.ServiceInstanceStatusActive || bs != "normal" {
		t.Errorf("客户付了续费，欠费暂停的机器应恢复运行、欠费标记清掉，实际 status=%d billing_status=%q", st, bs)
	}
	if n := renewFakeCount("unsuspend", ext) - un0; n != 1 {
		t.Errorf("恢复运行要去上游解除暂停 1 次，实际 %d 次", n)
	}
	if st3 == repo.ServiceInstanceStatusTerminated {
		t.Errorf("客户付了续费，保留期满照样被终止（status=4）")
	}
}

// C5：管理员暂停中的机器自动续费扣款成功，状态照旧是已暂停（E6），暂停时间也不能被清空——以前那句无条件
// suspended_at = NULL，管理员暂停的机器续完费 status 还是 2，暂停时间却没了（保留期、暂停时长都按它算）。
func TestAutoRenewKeepsAdminSuspendedAt(t *testing.T) {
	f := newOverdueRenewFix(t)
	f.exec(`UPDATE asset_accounts SET balance = 1000 WHERE id = $1`, f.acct)
	expired := time.Now().Add(-time.Hour).Truncate(time.Second)
	si, _ := f.inst("c5", expired)
	since := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET status = 2, suspended_at = $2,
	        extra = jsonb_build_object($3::text, $4::jsonb) WHERE id = $1`,
		si, since, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeAdmin, ""))

	runBillingCycleCheck(f.ctx, overdueRenewCfg)
	st, bs, exp := f.state(si)
	var at *time.Time
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT suspended_at FROM service_instances WHERE id = $1`, si).Scan(&at)
	t.Logf("自动续费后：status=%d billing_status=%q 到期 %s suspended_at=%v", st, bs, exp.Format("2006-01-02 15:04"), at)
	if !exp.After(expired) {
		t.Fatalf("前置条件：余额够，自动续费应扣款续上，到期 %s", exp.Format("2006-01-02 15:04"))
	}
	if st != repo.ServiceInstanceStatusSuspended {
		t.Errorf("管理员暂停的机器自动续费后应照旧是已暂停（E6），得到 status=%d", st)
	}
	if at == nil || !at.Equal(since) {
		t.Errorf("管理员暂停的暂停时间不应被自动续费清掉，应为 %s，得到 %v", since.Format("2006-01-02 15:04"), at)
	}
}
