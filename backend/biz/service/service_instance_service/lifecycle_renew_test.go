package service_instance_service

// 管理员手工续费同步上游（主人 Q1 第 3 处）：以前手工续费只延本地，转售上游那一份不续，到期照样停机。
// 现在按同样的周期和期数去上游续一次；客户续费单（老路径）也仍然只续一次——两条路径各管各的事件，
// 不会因为同时存在而续两次。
//
// 只用 main 上就有的入口，放到 main 原代码上跑会失败。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func TestRenewSyncsUpstreamExactlyOnce(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(syncFakeName)
	syncFakeFail.Store(false)
	pid := f.product(syncFakeName, f.endpoint(syncFakeName, true))
	renews := func() int64 { return syncFakeCalls[VerbRenew].Load() }
	expires := func(id int64) time.Time { return time.Time(loadInstanceAnyState(ctx, id).ExpiresAt) }
	tasks := func(id int64, verb string) int {
		list, _ := ListTasks(ctx, id, 1, 50)
		n := 0
		for _, tk := range list {
			if tk.Verb == verb {
				n++
			}
		}
		return n
	}
	periods := int32(2)

	// 1. 管理员手工续费（运行中）：上游按同样的周期、期数续一次
	a := f.buyActive(pid)
	before, exp := renews(), expires(a.Id)
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{
		Id: a.Id, BillingCycle: 1, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	if !expires(a.Id).After(exp) {
		t.Fatal("本地应延期")
	}
	if got := renews() - before; got != 1 {
		t.Errorf("手工续费应去上游续且只续一次，得到 %d 次", got)
	} else if last, _ := syncFakeLastRenew.Load().(string); last != "monthly×2" {
		t.Errorf("上游续费的周期和期数应与本地一致（monthly×2），得到 %q", last)
	}
	// 当场做的续费同步先落占位（复查 N2），做完记成功：只有这一条，不留待办
	if n := tasks(a.Id, VerbRenew); n != 1 {
		t.Errorf("上游当场续上了只应有一条记成功的占位任务，得到 %d 条", n)
	} else if list, _ := ListTasks(ctx, a.Id, 1, 50); list[0].Status != entity.TaskStatusSucceeded {
		t.Errorf("占位任务应记成功，得到 %s", list[0].Status)
	}

	// 2. 管理员给已过期的实例手工续费：解除暂停一次、续费一次
	b := f.buyActive(pid)
	f.exec(`UPDATE service_instances SET status = $2 WHERE id = $1`, b.Id, repo.ServiceInstanceStatusExpired)
	before, unsusp := renews(), syncFakeCalls[VerbUnsuspend].Load()
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{
		Id: b.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("过期实例手工续费: %d", rc)
	}
	if got := renews() - before; got != 1 {
		t.Errorf("过期实例手工续费应去上游续一次，得到 %d 次", got)
	}
	if got := syncFakeCalls[VerbUnsuspend].Load() - unsusp; got != 1 {
		t.Errorf("过期实例手工续费应解除暂停一次，得到 %d 次", got)
	}

	// 3. 客户续费单（原有路径）：仍然只续一次
	c := f.buyActive(pid)
	before = renews()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("LCFR%d", time.Now().UnixNano())}
	item := &entity.OrderItem{ServiceInstanceId: zeronull.Int8(c.Id), SpecsSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: "1.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	if err := provisionRenew(ctx, repo.NewServiceInstanceRepo(), ord, item); err != nil {
		t.Fatalf("客户续费: %v", err)
	}
	if got := renews() - before; got != 1 {
		t.Errorf("客户续费单应去上游续且只续一次，得到 %d 次", got)
	}
}
