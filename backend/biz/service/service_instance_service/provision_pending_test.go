package service_instance_service

// 上游收了款、机器还没建出来（plugin.ErrProvisionPending）：不算失败，隔一会儿按凭据再查；上游开好了实例才转运行中（#127）。
// 需要真实 PostgreSQL。

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"
)

const pendingFakeName = "lcfpendingfake"

// pendingFake 排队开通的上游：stage 0 = 收了款还没建出机器，1 = 机器有了、还在开，2 = 开好了。
type pendingFake struct{ resumeFake }

var pendingStage, pendingProvisions, pendingResumes atomic.Int64

func (*pendingFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: pendingFakeName, Type: plugin.TypeProvisioner, Title: "测试排队开通的上游", Version: "0"}
}
func (*pendingFake) result() (*plugin.ProvisionResult, error) {
	switch pendingStage.Load() {
	case 0:
		return nil, &plugin.ProvisionRefError{Ref: map[string]any{"upstream_order_id": 77, "paid": true},
			Err: errors.Join(plugin.ErrProvisionPending, errors.New("还没建出来（测试）"))}
	case 1:
		return &plugin.ProvisionResult{ExternalID: "pd-1", Status: "provisioning"}, nil
	}
	return &plugin.ProvisionResult{ExternalID: "pd-1", Status: "running"}, nil
}
func (p *pendingFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	pendingProvisions.Add(1)
	return p.result()
}
func (p *pendingFake) ResumeProvision(_ context.Context, _ plugin.ProvisionRequest, ref map[string]any) (*plugin.ProvisionResult, error) {
	pendingResumes.Add(1)
	if anyToInt64(ref["upstream_order_id"]) != 77 || ref["paid"] != true {
		return nil, errors.New("凭据没有原样带回来（测试）")
	}
	return p.result()
}
func (*pendingFake) ProvisionProgress(context.Context, plugin.ResourceRef) (bool, *plugin.InstanceInfo, error) {
	if pendingStage.Load() < 2 {
		return false, nil, nil
	}
	return true, &plugin.InstanceInfo{PowerStatus: plugin.PowerOn, Access: map[string]any{"main_ip": "203.0.113.77"}}, nil
}

func init() { plugin.Register(&pendingFake{}) }

func pendingHost(t *testing.T, si int64) (status, ip string) {
	t.Helper()
	if err := globals.DB.Pool.QueryRow(context.Background(), `SELECT COALESCE(provision_status, ''), COALESCE(main_ip, '')
		FROM service_instance_hosts WHERE service_instance_id = $1`, si).Scan(&status, &ip); err != nil {
		t.Fatal(err)
	}
	return status, ip
}

// waitPolling 入队后任务是异步踢起来执行的：等它跑完第一次、进入轮询。
func waitPolling(t *testing.T, f *chanFixture, si int64) *entity.ProvisionTask {
	t.Helper()
	var id int64
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if globals.DB.Pool.QueryRow(f.ctx, `SELECT id FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'provision'
			AND status IN ('polling', 'failed', 'succeeded')`, si).Scan(&id) == nil {
			break
		}
	}
	tk := f.task(id)
	if tk.Status != entity.TaskStatusPolling || tk.Attempts != 0 {
		t.Fatalf("上游还没建好应进轮询、不算失败，得到 %s %d 次 %q", tk.Status, tk.Attempts, tk.LastError)
	}
	return tk
}

func TestProvisionPendingKeepsWaiting(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(pendingFakeName)
	pendingStage.Store(0)
	prov, res := pendingProvisions.Load(), pendingResumes.Load()
	alerts := moneyAlerts(t, alert.ScenarioProvisionFailed)

	si := f.buy(f.product(pendingFakeName, 0))
	id := waitPolling(t, f, si.Id).Id
	again := func() *entity.ProvisionTask {
		f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
		f.runTaskNow(id)
		return f.task(id)
	}
	waiting := func(step string, tk *entity.ProvisionTask) {
		t.Helper()
		st, _ := pendingHost(t, si.Id)
		if tk.Status != entity.TaskStatusPolling || tk.Attempts != 0 || st != entity.ProvisionStatusProvisioning ||
			instanceStatus(f.ctx, si.Id) != repo.ServiceInstanceStatusPending {
			t.Fatalf("%s：应还在开通中，得到任务 %s %d 次 %q、主机 %s、实例 %d", step, tk.Status, tk.Attempts, tk.LastError, st, instanceStatus(f.ctx, si.Id))
		}
	}
	waiting("刚付完款", f.task(id))
	since := anyToMap(f.task(id).Result)["polling_since"]
	waiting("再查一次还没有", again())
	pendingStage.Store(1)
	waiting("机器有了、上游还在开", again())
	if got := anyToMap(f.task(id).Result)["polling_since"]; got != since || since == nil {
		t.Errorf("拿到机器号以后，等待的 30 分钟仍应从第一次算起：%v → %v", since, got)
	}
	waiting("上游还在开", again())
	pendingStage.Store(2)
	if tk := again(); tk.Status != entity.TaskStatusSucceeded || instanceStatus(f.ctx, si.Id) != repo.ServiceInstanceStatusActive {
		t.Fatalf("上游开好了应转运行中，得到 %s %q", tk.Status, tk.LastError)
	}
	if st, ip := pendingHost(t, si.Id); st != entity.ProvisionStatusActive || ip != "203.0.113.77" {
		t.Errorf("主机资料应补上，得到 %s %q", st, ip)
	}
	if n, r := pendingProvisions.Load()-prov, pendingResumes.Load()-res; n != 1 || r != 2 {
		t.Errorf("只该下单 1 次、按凭据查 2 次，得到下单 %d 次、查 %d 次", n, r)
	}
	if n := moneyAlerts(t, alert.ScenarioProvisionFailed) - alerts; n != 0 {
		t.Errorf("正常等待不该告警，告警了 %v 次", n)
	}
}

// 满 30 分钟还没有：按失败算、最后转待人工；管理员点重试接着等，始终不重新下单。
func TestProvisionPendingTimesOut(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(pendingFakeName)
	pendingStage.Store(0)
	prov := pendingProvisions.Load()
	si := f.buy(f.product(pendingFakeName, 0))
	id := waitPolling(t, f, si.Id).Id
	f.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('polling_since', NOW() - interval '31 minutes') WHERE id = $1`, id)
	for i := 1; i <= taskDefaultMaxAttempts; i++ {
		f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
		f.runTaskNow(id)
		if tk := f.task(id); tk.Status != entity.TaskStatusFailed || int(tk.Attempts) != i || !strings.Contains(tk.LastError, "30 分钟") {
			t.Fatalf("第 %d 次超时应记一次失败，得到 %s %d 次 %q", i, tk.Status, tk.Attempts, tk.LastError)
		}
	}
	if st, _ := pendingHost(t, si.Id); st != entity.ProvisionStatusFailed {
		t.Errorf("主机应标开通失败，得到 %s", st)
	}
	if err := RetryTaskByID(f.ctx, id, TaskActor{}); err != nil {
		t.Fatal(err)
	}
	waitPolling(t, f, si.Id)
	pendingStage.Store(2)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	if tk := f.task(id); tk.Status != entity.TaskStatusSucceeded {
		t.Fatalf("重试后上游开好了应成功，得到 %s %q", tk.Status, tk.LastError)
	}
	if n := pendingProvisions.Load() - prov; n != 1 {
		t.Errorf("始终只该下单 1 次，下了 %d 次", n)
	}
}

// 还在等的时候客户退订了：本站这台退掉，上游那台已经付了款、机器号还不知道，要告警让人去上游退。
func TestProvisionPendingTerminatedAlerts(t *testing.T) {
	f := newLifecycleFixture(t)
	f.enablePlugin(pendingFakeName)
	pendingStage.Store(0)
	si := f.buy(f.product(pendingFakeName, 0))
	id := waitPolling(t, f, si.Id).Id
	alerts := moneyAlerts(t, alert.ScenarioProvisionFailed)
	f.exec(`UPDATE service_instances SET status = 4, terminated_at = NOW() WHERE id = $1`, si.Id)
	f.exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE id = $1`, id)
	f.runTaskNow(id)
	if tk := f.task(id); tk.Status != entity.TaskStatusCancelled {
		t.Errorf("任务应作废，得到 %s", tk.Status)
	}
	if n := moneyAlerts(t, alert.ScenarioProvisionFailed) - alerts; n != 1 {
		t.Errorf("应告警 1 次，得到 %v 次", n)
	}
}
