package service_instance_service

// 当场同步也按本地状态核对（2.6.3.1 B2；反驳型复核撞出来的老问题，复现用例改写成正式测试）。
//
// 到期处理把实例置成已过期（status=3）、还没发暂停；客户的续费单这时做完：回到运行中、当场去上游解除暂停；
// 到期处理随后照常 SyncRemoteByID(暂停)。以前当场同步不核对本地状态（只有排队执行的那条路有 staleIntent），
// 暂停照样发到上游——本地运行中、上游停着，客户付了钱用不了。现在拿到决策锁以后按库里的状态核对，不想要的不做。
// 需要真实 PostgreSQL。

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func TestInlineSuspendAfterRenewIsStale(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	f.exec(`UPDATE service_instances SET expires_at = $2, next_billing_at = $2, billing_cycle = 'monthly', auto_renew = false WHERE id = $1`, si.Id, base)

	// 1. 到期处理置过期那句已提交，它的 SyncRemoteByID(暂停) 还没跑到
	f.exec(`UPDATE service_instances SET status = 3, extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{expired_since}', to_jsonb(NOW())), updated_at = NOW()
		WHERE id = $1 AND status <> 3 AND expires_at = $2`, si.Id, base)
	// 2. 客户的续费单这时做完：读到 3 → 回到 1，当场去上游解除暂停
	susp0, un0 := syncFakeCalls[VerbSuspend].Load(), syncFakeCalls[VerbUnsuspend].Load()
	ord := &entity.Order{Id: 0, TenantId: f.tenant}
	item := &entity.OrderItem{Id: 0, ServiceInstanceId: zeronull.Int8(si.Id), Type: "renew", Quantity: 1,
		UnitPrice: "10.00", Amount: "10.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	if err := provisionRenew(ctx, repo.NewServiceInstanceRepo(), ord, item); err != nil {
		t.Fatal(err)
	}
	// 3. 到期处理接着跑到 SyncRemoteByID(暂停)
	out := SyncRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbSuspend, Trigger: TriggerExpired, Reason: "expired"})

	_, st := siExpiry(t, ctx, si.Id)
	sus, un := syncFakeCalls[VerbSuspend].Load()-susp0, syncFakeCalls[VerbUnsuspend].Load()-un0
	t.Logf("本地 status=%d；上游解除暂停 %d 次、之后暂停 %d 次；暂停的结果 %+v", st, un, sus, out)
	if st != repo.ServiceInstanceStatusActive || sus != 0 {
		t.Fatalf("本地已续费回到运行中，迟到的到期暂停不应再发到上游：status=%d 暂停 %d 次", st, sus)
	}
	if !out.Done || out.Note != "stale" || out.TaskID != 0 {
		t.Fatalf("迟到的暂停应按「本地已不想要」直接算完成、不落任务，得到 %+v", out)
	}
}

// 反方向：迟到的解除暂停（比如结清欠费的那一次）碰上已经又被暂停的机器——不发。
// 本地确实是暂停的时候，暂停照常发（核对不误伤）。
func TestInlineUnsuspendWhenSuspendedIsStale(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))

	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW() WHERE id = $1`, si.Id)
	un0, susp0 := syncFakeCalls[VerbUnsuspend].Load(), syncFakeCalls[VerbSuspend].Load()
	if out := SyncRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerOverduePaid}); !out.Done || out.Note != "stale" {
		t.Fatalf("本地是暂停，迟到的解除暂停不应发，得到 %+v", out)
	}
	if out := SyncRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbSuspend, Trigger: TriggerAdmin}); !out.Done || out.Note == "stale" {
		t.Fatalf("本地是暂停，暂停照常发，得到 %+v", out)
	}
	if un, sus := syncFakeCalls[VerbUnsuspend].Load()-un0, syncFakeCalls[VerbSuspend].Load()-susp0; un != 0 || sus != 1 {
		t.Fatalf("上游应解除暂停 0 次、暂停 1 次，实际 %d / %d", un, sus)
	}
	// 排队的那条路同样核对：本地是暂停，排一条解除暂停直接不排
	if id, err := EnqueueRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerOverduePaid}); err != nil || id != 0 {
		t.Fatalf("本地是暂停，解除暂停不应排队，得到任务 %d %v", id, err)
	}
}

// R2d：欠费检查发暂停前也按库里的欠费状态核对。欠费已经清了（续费清了这台的欠费、或付清了账单），迟到的欠费暂停不发——
// 这里的机器是管理员暂停的（本地照旧是已暂停），以前只看 status=2 就照发「欠费暂停」。
// 还欠着费的照常发（核对不误伤）。排队执行的那条路同样核对。
func TestOverdueSuspendStaleWhenOverdueCleared(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	si := f.buyActive(f.product(syncFakeName, f.endpoint(syncFakeName, true)))

	f.exec(`UPDATE service_instances SET status = 2, suspended_at = NOW(), billing_status = 'normal' WHERE id = $1`, si.Id)
	susp0 := syncFakeCalls[VerbSuspend].Load()
	out := SyncRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue, Reason: "overdue"})
	t.Logf("欠费已清：欠费暂停的结果 %+v，上游暂停 %d 次", out, syncFakeCalls[VerbSuspend].Load()-susp0)
	if !out.Done || out.Note != "stale" || syncFakeCalls[VerbSuspend].Load() != susp0 {
		t.Fatalf("欠费已经清了，迟到的欠费暂停不应发，得到 %+v", out)
	}
	if id, err := EnqueueRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue, Reason: "overdue"}); err != nil || id != 0 {
		t.Fatalf("欠费已经清了，欠费暂停不应排队，得到任务 %d %v", id, err)
	}

	f.exec(`UPDATE service_instances SET billing_status = 'grace_period' WHERE id = $1`, si.Id)
	if out := SyncRemoteByID(ctx, si.Id, SyncRequest{Verb: VerbSuspend, Trigger: TriggerOverdue, Reason: "overdue"}); !out.Done || out.Note == "stale" {
		t.Fatalf("还欠着费，欠费暂停照常发，得到 %+v", out)
	}
	if n := syncFakeCalls[VerbSuspend].Load() - susp0; n != 1 {
		t.Fatalf("还欠着费，上游应暂停 1 次，实际 %d 次", n)
	}
}
