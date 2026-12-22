package service_instance_service

// 管理员暂停后过期的机器，后台续费后仍保持管理员暂停（2.6.3.1 E6）。
//
// 以前：一台机器先被管理员暂停（违规 / 风控），暂停期间到期变成「已过期」；另一位管理员在后台点「续费」，
// 它直接回到「运行中」、还去上游解除暂停，弹窗没有任何提示——续一下费就绕过了管理员的暂停。
// 现在：后台续费和客户自己续费一样，只延长到期日、回到「已暂停」，不去上游解除暂停（上游续费同步照做）；
// 后台实例详情 / 列表给弹窗一个 renew_keeps_admin_suspend 标记，续费回包带 admin_suspend_kept。
// 普通到期（不是管理员暂停的）照旧：续费回到运行中、去上游解除暂停。

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestAdminRenewKeepsAdminSuspension(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	pid := f.product(syncFakeName, f.endpoint(syncFakeName, true))
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	expireAs := func(admin bool) int64 {
		t.Helper()
		si := f.buyActive(pid)
		extra := `{}`
		if admin { // 管理员暂停期间到期（billing_cycle_check 留着 admin 标记）
			extra = `{"` + suspendreason.ExtraKey + `": ` + suspendreason.JSON(suspendreason.CodeAdmin, "违规") + `}`
		}
		f.exec(`UPDATE service_instances SET status = 3, expires_at = $2, next_billing_at = $2, billing_cycle = 'monthly',
		        extra = COALESCE(extra, '{}'::jsonb) || $3::jsonb WHERE id = $1`, si.Id, base, extra)
		return si.Id
	}
	flag := func(id int64) bool {
		t.Helper()
		info, rc := Get().AdminGetServiceInstance(ctx, app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: id})
		if rc != code.Success {
			t.Fatalf("读后台实例详情失败 rc=%d", rc)
		}
		return RenewKeepsAdminSuspend(info)
	}
	periods := int32(1)
	renew := func(id int64) (*SyncNoticeSlot, int) {
		cc, slot := WithSyncNotice(ctx)
		_, rc := Get().AdminRenewServiceInstance(cc, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: id, BillingCycle: 1, Periods: &periods})
		return slot, rc
	}

	// 1. 管理员暂停期间到期的
	adminID := expireAs(true)
	if !flag(adminID) {
		t.Fatal("管理员暂停期间到期的机器，详情应带 renew_keeps_admin_suspend=true 给续费弹窗提示")
	}
	unsuspends, renews := syncFakeCalls[VerbUnsuspend].Load(), syncFakeCalls[VerbRenew].Load()
	slot, rc := renew(adminID)
	if rc != code.Success {
		t.Fatalf("后台续费应成功，得到 %d", rc)
	}
	exp, st := siExpiry(t, ctx, adminID)
	var kept string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra->'suspension'->>'code', '') FROM service_instances WHERE id = $1`, adminID).Scan(&kept)
	t.Logf("管理员暂停后过期：续费后 status=%d 到期 %s，暂停标记 %q，上游解除暂停 %d 次、续费同步 %d 次，回包 admin_suspend_kept=%v",
		st, exp.Format("2006-01-02 15:04"), kept, syncFakeCalls[VerbUnsuspend].Load()-unsuspends, syncFakeCalls[VerbRenew].Load()-renews, slot.AdminSuspendKept())
	if st != repo.ServiceInstanceStatusSuspended || kept != suspendreason.CodeAdmin {
		t.Errorf("续费后应仍是管理员暂停（status=2、标记 admin），得到 status=%d 标记 %q", st, kept)
	}
	if !exp.Equal(monthsAfter(base, 1)) {
		t.Errorf("到期日照样延长 1 个月到 %s，实际 %s", monthsAfter(base, 1).Format("2006-01-02 15:04"), exp.Format("2006-01-02 15:04"))
	}
	if n := syncFakeCalls[VerbUnsuspend].Load() - unsuspends; n != 0 {
		t.Errorf("不应去上游解除暂停，实际 %d 次", n)
	}
	if n := syncFakeCalls[VerbRenew].Load() - renews; n != 1 {
		t.Errorf("上游续费同步照做 1 次，实际 %d 次", n)
	}
	if !slot.AdminSuspendKept() {
		t.Errorf("续费回包应带 admin_suspend_kept，给前端提示「仍是管理员暂停」")
	}
	if !flag(adminID) {
		t.Errorf("续费后还是管理员暂停（已暂停），详情标记仍应为 true")
	}

	// 2. 本来就是管理员暂停的「已暂停」（还没到期）：续费不动状态，回包同样带 admin_suspend_kept
	suspID := expireAs(true)
	f.exec(`UPDATE service_instances SET status = 2, expires_at = NOW() + interval '5 days', next_billing_at = NOW() + interval '5 days' WHERE id = $1`, suspID)
	if !flag(suspID) {
		t.Fatal("管理员暂停中的机器，详情应带 renew_keeps_admin_suspend=true")
	}
	unsuspends = syncFakeCalls[VerbUnsuspend].Load()
	slot, rc = renew(suspID)
	if _, st = siExpiry(t, ctx, suspID); rc != code.Success || st != repo.ServiceInstanceStatusSuspended {
		t.Fatalf("管理员暂停中的机器续费后应仍是已暂停，得到 rc=%d status=%d", rc, st)
	}
	if n := syncFakeCalls[VerbUnsuspend].Load() - unsuspends; n != 0 || !slot.AdminSuspendKept() {
		t.Fatalf("不应去上游解除暂停、回包应带 admin_suspend_kept：解除暂停 %d 次，kept=%v", n, slot.AdminSuspendKept())
	}

	// 3. 欠费暂停的（A1，后台手工续费和客户续费单走同一句）：续费后恢复运行、欠费标记清掉、去上游解除暂停
	owedID := expireAs(false)
	f.exec(`UPDATE service_instances SET status = 2, billing_status = 'grace_period', suspended_at = NOW(),
	        expires_at = NOW() + interval '5 days', next_billing_at = NOW() + interval '5 days',
	        extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('overdue_since', NOW() - interval '4 days', $2::text, $3::jsonb)
	        WHERE id = $1`, owedID, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""))
	if flag(owedID) {
		t.Fatal("欠费暂停的机器续费后会恢复运行，不应带 renew_keeps_admin_suspend")
	}
	unsuspends = syncFakeCalls[VerbUnsuspend].Load()
	slot, rc = renew(owedID)
	var bs string
	var hasOverdue, hasSusp bool
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(billing_status, ''), extra ? 'overdue_since', extra ? $2 FROM service_instances WHERE id = $1`,
		owedID, suspendreason.ExtraKey).Scan(&bs, &hasOverdue, &hasSusp)
	if _, st = siExpiry(t, ctx, owedID); rc != code.Success || st != repo.ServiceInstanceStatusActive || bs != "normal" || hasOverdue || hasSusp {
		t.Fatalf("欠费暂停的机器后台续费后应恢复运行、清掉欠费标记：rc=%d status=%d billing_status=%q overdue_since=%v suspension=%v",
			rc, st, bs, hasOverdue, hasSusp)
	}
	if n := syncFakeCalls[VerbUnsuspend].Load() - unsuspends; n != 1 || slot.AdminSuspendKept() {
		t.Fatalf("应去上游解除暂停 1 次、回包不带 admin_suspend_kept：解除暂停 %d 次，kept=%v", n, slot.AdminSuspendKept())
	}

	// 4. 普通到期的：照旧回到运行中、去上游解除暂停
	plainID := expireAs(false)
	if flag(plainID) {
		t.Fatal("普通到期的机器不应带 renew_keeps_admin_suspend")
	}
	unsuspends = syncFakeCalls[VerbUnsuspend].Load()
	slot, rc = renew(plainID)
	_, st = siExpiry(t, ctx, plainID)
	if rc != code.Success || st != repo.ServiceInstanceStatusActive {
		t.Fatalf("普通到期续费应回到运行中，得到 rc=%d status=%d", rc, st)
	}
	if n := syncFakeCalls[VerbUnsuspend].Load() - unsuspends; n != 1 || slot.AdminSuspendKept() {
		t.Fatalf("普通到期续费应去上游解除暂停 1 次、回包不带 admin_suspend_kept：解除暂停 %d 次，kept=%v", n, slot.AdminSuspendKept())
	}
}
