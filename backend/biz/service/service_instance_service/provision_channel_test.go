package service_instance_service

// 「商品配了开通渠道，渠道却用不了」按开通失败处理（2026-12 随交付模块批次修复）。
//
// 覆盖：接入点停用、接入点的插件与商品的插件不一致、插件未启用——三种都不激活实例、
// 任务进入失败重试（原有退避不变），失败原因写清是哪一种；商品本来就没有渠道（manual）
// 且开了自动开通的，照旧直接激活；渠道恢复后，对「待人工」的任务手动重试能正常开通。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

const chanFakeName = "dlvchanfake"

// chanFake 测试用开通插件：支持接入点，Provision 直接成功。
type chanFake struct{ cfg map[string]string }

var chanFakeCalls atomic.Int64

func (*chanFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: chanFakeName, Type: plugin.TypeProvisioner, Title: "测试渠道", Version: "0"}
}
func (*chanFake) WithConfig(cfg map[string]string) plugin.Plugin { return &chanFake{cfg: cfg} }
func (*chanFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	chanFakeCalls.Add(1)
	return &plugin.ProvisionResult{ExternalID: "fake-" + req.InstanceNo, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.9"}}, nil
}
func (*chanFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*chanFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*chanFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*chanFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*chanFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() { plugin.Register(&chanFake{}) }

type chanFixture struct {
	t       *testing.T
	ctx     context.Context
	tenant  int64
	cat     int64
	cleanup []func()
}

func (f *chanFixture) id(sql string, args ...any) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// product 一个商品：资源类型的 provisioner_type = ptype，开通参数里的 endpoint_id = ep。
func (f *chanFixture) product(ptype string, ep int64) int64 {
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	crt := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'chan', $2) RETURNING id`, "chan-crt-"+sfx, ptype)
	pid := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status, auto_provision, provision_params)
		VALUES ($1, $2, '渠道测试', $3, '["prepaid"]'::jsonb, 1, true, jsonb_build_object('endpoint_id', $4::bigint)) RETURNING id`,
		f.cat, crt, "chan-p-"+sfx, ep)
	f.cleanup = append(f.cleanup, func() {
		ctx := context.Background()
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM provision_tasks WHERE service_instance_id IN (SELECT id FROM service_instances WHERE product_id = $1)`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE product_id = $1)`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_snapshots WHERE service_instance_id IN (SELECT id FROM service_instances WHERE product_id = $1)`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM service_instances WHERE product_id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, crt)
	})
	return pid
}

func (f *chanFixture) endpoint(pluginName string, enabled bool) int64 {
	id := f.id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{}'::jsonb, $3) RETURNING id`,
		pluginName, "渠道测试-"+pluginName, enabled)
	f.cleanup = append(f.cleanup, func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM provisioner_endpoints WHERE id = $1`, id)
	})
	return id
}

// buy 走真实的新购开通入口 provisionNew（与支付成功后同一条路径），返回实例。
func (f *chanFixture) buy(productID int64) *entity.ServiceInstance {
	f.t.Helper()
	ord := &entity.Order{Id: 0, TenantId: f.tenant, OrderNo: fmt.Sprintf("CHAN%d", time.Now().UnixNano())}
	item := &entity.OrderItem{Id: 0, ProductId: productID, ProductName: "渠道测试", SpecsSnapshot: map[string]any{},
		Quantity: 1, UnitPrice: "1.00", Amount: "1.00", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly")}
	if err := provisionNew(f.ctx, repo.NewServiceInstanceRepo(), ord, item); err != nil {
		f.t.Fatalf("provisionNew: %v", err)
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT id FROM service_instances WHERE product_id = $1 ORDER BY id DESC LIMIT 1`, productID).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return loadInstanceAnyState(f.ctx, id)
}

// waitTask 等这个实例的开通任务跑完第一次（不再是 queued / running）。
func (f *chanFixture) waitTask(siID int64) *entity.ProvisionTask {
	f.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		list, _ := ListTasks(f.ctx, siID, 1, 5)
		if len(list) > 0 && list[0].Status != entity.TaskStatusQueued && list[0].Status != entity.TaskStatusRunning {
			return &list[0]
		}
		time.Sleep(100 * time.Millisecond)
	}
	f.t.Fatalf("实例 %d 的开通任务 20 秒内没跑完", siID)
	return nil
}

func instanceStatus(ctx context.Context, id int64) int16 {
	var st int16
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM service_instances WHERE id = $1`, id).Scan(&st)
	return st
}

func TestProvisionUnavailableChannel(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	f := &chanFixture{t: t, ctx: ctx}
	defer func() {
		for i := len(f.cleanup) - 1; i >= 0; i-- {
			f.cleanup[i]()
		}
	}()
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "chan-u-"+sfx)
	f.tenant = f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'chan') RETURNING id`, uid)
	f.cat = f.id(`INSERT INTO product_categories (name, code) VALUES ('chan', $1) RETURNING id`, "chan-cat-"+sfx)
	f.cleanup = append(f.cleanup, func() {
		ctx := context.Background()
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, f.cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, f.tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	setEnabled := func(on bool) {
		if err := globals.PluginManager.SetEnabled(ctx, chanFakeName, on); err != nil {
			t.Fatal(err)
		}
	}
	setEnabled(true)
	defer setEnabled(false)

	epOK := f.endpoint(chanFakeName, true)
	epOff := f.endpoint(chanFakeName, false)
	epOther := f.endpoint("proxmox", true)

	expectFailed := func(name string, si *entity.ServiceInstance, reason string) *entity.ProvisionTask {
		t.Helper()
		task := f.waitTask(si.Id)
		if task.Status != entity.TaskStatusFailed || task.Attempts != 1 {
			t.Fatalf("%s：任务应失败并计 1 次，得到 status=%s attempts=%d err=%s", name, task.Status, task.Attempts, task.LastError)
		}
		if !strings.Contains(task.LastError, "开通渠道不可用") || !strings.Contains(task.LastError, reason) {
			t.Fatalf("%s：失败原因应写清「%s」，得到 %q", name, reason, task.LastError)
		}
		// 退避不变：第 1 次失败后 1 分钟再试
		if next := time.Time(task.NextRunAt); next.Before(time.Now().Add(50*time.Second)) || next.After(time.Now().Add(70*time.Second)) {
			t.Fatalf("%s：第 1 次失败后应约 1 分钟后重试，next_run_at=%v", name, next)
		}
		if st := instanceStatus(ctx, si.Id); st != repo.ServiceInstanceStatusPending {
			t.Fatalf("%s：实例不应被激活，status=%d", name, st)
		}
		// 任务行先写 failed、主机行随后才写：等一下主机行（机器忙时两步之间有间隙）
		deadline := time.Now().Add(5 * time.Second)
		h := GetHost(ctx, si.Id)
		for (h == nil || h.ProvisionStatus != entity.ProvisionStatusFailed) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			h = GetHost(ctx, si.Id)
		}
		if h == nil || h.ProvisionStatus != entity.ProvisionStatusFailed {
			t.Fatalf("%s：主机行开通状态应为 failed: %+v", name, h)
		}
		return task
	}

	// 1. 接入点停用
	siOff := f.buy(f.product(chanFakeName, epOff))
	taskOff := expectFailed("接入点停用", siOff, "已停用")

	// 2. 接入点的插件与商品的插件不一致
	expectFailed("插件不一致", f.buy(f.product(chanFakeName, epOther)), "不一致")

	// 3. 插件未启用（不走接入点、走插件全局配置）
	pGlobal := f.product(chanFakeName, 0)
	setEnabled(false)
	siDisabled := f.buy(pGlobal)
	expectFailed("插件未启用", siDisabled, "未启用")
	setEnabled(true)

	// 4. 商品本来就没有渠道（manual）+ 自动开通：照旧当场激活，不进任务队列
	before := chanFakeCalls.Load()
	siManual := f.buy(f.product("manual", 0))
	if st := instanceStatus(ctx, siManual.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("没有渠道且自动开通的商品应直接激活，status=%d", st)
	}
	if list, n := ListTasks(ctx, siManual.Id, 1, 5); n != 0 || len(list) != 0 {
		t.Fatalf("没有渠道的商品不应进任务队列: %d", n)
	}

	// 5. 渠道正常：照常开通
	siOK := f.buy(f.product(chanFakeName, epOK))
	if task := f.waitTask(siOK.Id); task.Status != entity.TaskStatusSucceeded {
		t.Fatalf("渠道正常时应开通成功: %+v", task)
	}
	deadline := time.Now().Add(5 * time.Second)
	for instanceStatus(ctx, siOK.Id) != repo.ServiceInstanceStatusActive && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if st := instanceStatus(ctx, siOK.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("渠道正常时实例应激活，status=%d", st)
	}
	if chanFakeCalls.Load() != before+1 {
		t.Fatalf("只有渠道正常的那一单应真正调到插件，调用次数 %d→%d", before, chanFakeCalls.Load())
	}

	// 6. 待人工 → 恢复渠道 → 手动重试 → 开通成功（开通任务页的「手动重试」走 RetryTaskByID，交付模块的集成测试另有覆盖）
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE provision_tasks SET attempts = max_attempts, finished_at = NOW() WHERE id = $1`, taskOff.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE provisioner_endpoints SET enabled = true, updated_at = NOW() WHERE id = $1`, epOff); err != nil {
		t.Fatal(err)
	}
	// 用实例详情里原有的「重试开通」（RetryProvision）：这个修复要能单独摘去做热修，测试不依赖交付模块的新接口
	if _, err := RetryProvision(ctx, siOff, TaskActor{Type: entity.ActorAdmin, ID: 1}); err != nil {
		t.Fatalf("手动重试: %v", err)
	}
	deadline = time.Now().Add(20 * time.Second)
	for instanceStatus(ctx, siOff.Id) != repo.ServiceInstanceStatusActive && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if st := instanceStatus(ctx, siOff.Id); st != repo.ServiceInstanceStatusActive {
		t.Fatalf("渠道恢复后手动重试应开通成功，status=%d", st)
	}
	// 实例先激活、任务行随后才写 succeeded：等一下任务行
	var stStatus string
	for time.Now().Before(deadline) {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM provision_tasks WHERE id = $1`, taskOff.Id).Scan(&stStatus)
		if stStatus == entity.TaskStatusSucceeded {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if stStatus != entity.TaskStatusSucceeded {
		t.Fatalf("重试的任务应成功，status=%s", stStatus)
	}
	if h := GetHost(ctx, siOff.Id); h == nil || h.MainIp != "203.0.113.9" || h.EndpointId != epOff {
		t.Fatalf("开通成功后主机行应写上接入点与 IP: %+v", h)
	}
}
