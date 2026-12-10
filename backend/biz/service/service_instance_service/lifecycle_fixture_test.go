package service_instance_service

// 开通 / 生命周期任务测试共用的夹具：一个租户 + 一个商品分类，测试结束按逆序清理。
// 商品、接入点、下单沿用 provision_channel_test.go 的 chanFixture 方法。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
)

func newLifecycleFixture(t *testing.T) *chanFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	f := &chanFixture{t: t, ctx: ctx}
	t.Cleanup(func() {
		for i := len(f.cleanup) - 1; i >= 0; i-- {
			f.cleanup[i]()
		}
	})
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "lcf-u-"+sfx)
	f.tenant = f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'lcf') RETURNING id`, uid)
	f.cat = f.id(`INSERT INTO product_categories (name, code) VALUES ('lcf', $1) RETURNING id`, "lcf-cat-"+sfx)
	f.cleanup = append(f.cleanup, func() {
		ctx := context.Background()
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, f.cat)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, f.tenant)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	return f
}

// enablePlugin 打开插件总开关，测试结束关掉。
func (f *chanFixture) enablePlugin(name string) {
	f.t.Helper()
	if err := globals.PluginManager.SetEnabled(f.ctx, name, true); err != nil {
		f.t.Fatal(err)
	}
	f.cleanup = append(f.cleanup, func() { _ = globals.PluginManager.SetEnabled(context.Background(), name, false) })
}

func (f *chanFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := globals.DB.Pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// task 读一条任务的当前行。
func (f *chanFixture) task(id int64) *entity.ProvisionTask {
	f.t.Helper()
	list, _ := ListTasks(f.ctx, f.taskInstance(id), 1, 200)
	for i := range list {
		if list[i].Id == id {
			return &list[i]
		}
	}
	f.t.Fatalf("任务 %d 不存在", id)
	return nil
}

func (f *chanFixture) taskInstance(id int64) int64 {
	var si int64
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT service_instance_id FROM provision_tasks WHERE id = $1`, id).Scan(&si)
	return si
}

// runTaskNow 认领并同步执行一条到期任务（代替每分钟的 cron）；认领不到就失败。
func (f *chanFixture) runTaskNow(id int64) {
	f.t.Helper()
	t := claimTask(f.ctx, id)
	if t == nil {
		f.t.Fatalf("任务 %d 认领不到（不是到期的 queued / failed / polling，或次数已用完）", id)
	}
	executeTask(f.ctx, t)
}

// moneyAlerts 读 billing_money_critical_failures_total{scenario} 的当前值（告警次数）。
func moneyAlerts(t *testing.T, scenario string) float64 {
	t.Helper()
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() != "billing_money_critical_failures_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, lp := range m.GetLabel() {
				if lp.GetName() == "scenario" && lp.GetValue() == scenario {
					return m.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

// nextRunIn 断言 next_run_at 落在「现在 + d」前后 10 秒内。
func nextRunIn(t *testing.T, task *entity.ProvisionTask, d time.Duration, what string) {
	t.Helper()
	next := time.Time(task.NextRunAt)
	if next.Before(time.Now().Add(d-10*time.Second)) || next.After(time.Now().Add(d+10*time.Second)) {
		t.Fatalf("%s：应约 %v 后重试，next_run_at=%v", what, d, next)
	}
}

func (f *chanFixture) query(sql string, args ...any) (pgx.Rows, error) {
	return globals.DB.Pool.Query(f.ctx, sql, args...)
}
