package service_instance_service

// 转售渠道的重装（#127）：没有结果就继续停在「重装中」，由对账任务去问；没动手就放回运行中。
// 假渠道不连任何上游。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

const settleFakeName = "fureinstsettle"

var (
	settleReinstallErr error
	settleOutcome      = map[string]error{} // 外部编号 → 问到的结果；nil = 装好了
	settleAsked        []string
)

type settleFake struct{ chanFake }

func (*settleFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: settleFakeName, Type: plugin.TypeProvisioner, Title: "重装跟进测试", Version: "0"}
}
func (*settleFake) WithConfig(map[string]string) plugin.Plugin { return &settleFake{} }
func (*settleFake) ListOSImages(context.Context) ([]plugin.OSImage, error) {
	return []plugin.OSImage{{ID: "img-1", Name: "Debian 12"}}, nil
}
func (*settleFake) Reinstall(context.Context, plugin.ResourceRef, string, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, settleReinstallErr
}
func (*settleFake) ReinstallOutcome(_ context.Context, ref plugin.ResourceRef) (*plugin.ProvisionResult, error) {
	settleAsked = append(settleAsked, ref.ExternalID)
	if err := settleOutcome[ref.ExternalID]; err != nil {
		return nil, err
	}
	return &plugin.ProvisionResult{ExternalID: ref.ExternalID, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.21", plugin.AccessOSName: "Debian 12"}}, nil
}

func init() { plugin.Register(&settleFake{}) }

func TestSettleReinstalls(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	for _, n := range []string{settleFakeName, reinstFakeName} {
		if err := globals.PluginManager.SetEnabled(ctx, n, true); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), n, false) }()
	}
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	f := &chanFixture{t: t, ctx: ctx}
	defer func() {
		for i := len(f.cleanup) - 1; i >= 0; i-- {
			f.cleanup[i]()
		}
	}()
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "furs-u-"+sfx)
	f.tenant = f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'furs') RETURNING id`, uid)
	f.cat = f.id(`INSERT INTO product_categories (name, code) VALUES ('furs', $1) RETURNING id`, "furs-cat-"+sfx)
	f.cleanup = append(f.cleanup, func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, f.cat)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, f.tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	pid := f.product(settleFakeName, 0)
	// ago 分钟之前开始重装的机器；0 = 运行中
	inst := func(prov, ext string, ago int) int64 {
		id := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type, extra)
			VALUES ($1, $2, $3, $3, '{}'::jsonb, CASE WHEN $4 = 0 THEN 1 ELSE 0 END, 'prepaid',
			        CASE WHEN $4 = 0 THEN '{}'::jsonb ELSE jsonb_build_object('reinstalling_at', to_char(NOW() - make_interval(mins => $4), 'YYYY-MM-DD HH24:MI:SS')) END)
			RETURNING id`, f.tenant, pid, ext+"-"+sfx, ago)
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, prov, ext); err != nil {
			t.Fatal(err)
		}
		return id
	}
	state := func(id int64) string {
		t.Helper()
		var status int
		var since, failed bool
		var ip string
		if err := pool.QueryRow(ctx, `SELECT si.status, si.extra ? 'reinstalling_at', COALESCE(si.extra->>'reinstall_failed', '') = 'true', COALESCE(h.main_ip, '')
			FROM service_instances si JOIN service_instance_hosts h ON h.service_instance_id = si.id WHERE si.id = $1`, id).Scan(&status, &since, &failed, &ip); err != nil {
			t.Fatal(err)
		}
		s := fmt.Sprintf("status=%d", status)
		if since {
			s += " 重装中"
		}
		if failed {
			s += " 失败"
		}
		return s + strings.TrimSuffix(" "+ip, " ")
	}
	expect := func(what string, id int64, want string) {
		t.Helper()
		if got := state(id); got != want {
			t.Errorf("%s：想要「%s」，得到「%s」", what, want, got)
		}
	}
	reinstall := func(id int64, err error) {
		t.Helper()
		settleReinstallErr = err
		if _, ret := ReinstallVM(ctx, repo.NewServiceInstanceRepo().FindByID(ctx, id), "img-1"); ret == code.Success {
			t.Fatal("这几种都不算装好")
		}
	}

	a := inst(settleFakeName, "a", 0)
	reinstall(a, fmt.Errorf("%w：节点忙", plugin.ErrReinstallNotStarted))
	expect("没动手", a, "status=1")
	reinstall(a, fmt.Errorf("%w，会继续跟进", plugin.ErrReinstallUnsettled))
	expect("没有结果", a, "status=0 重装中")
	b := inst(settleFakeName, "b", 0)
	reinstall(b, errors.New("装坏了"))
	expect("明确失败", b, "status=0 失败")

	done := inst(settleFakeName, "done", 16)
	pending := inst(settleFakeName, "pending", 16)
	stale := inst(settleFakeName, "stale", 61)
	bad := inst(settleFakeName, "bad", 16)
	plain := inst(reinstFakeName, "plain", 16) // 问不了结果的渠道：照旧自动复位
	settleOutcome = map[string]error{"pending": plugin.ErrReinstallUnsettled, "stale": plugin.ErrReinstallUnsettled, "bad": errors.New("上游说装坏了")}
	settleAsked = nil
	ReconcileReinstall(ctx)
	expect("问到装好了", done, "status=1 203.0.113.21")
	expect("还没结果", pending, "status=0 重装中")
	expect("一小时还没结果", stale, "status=0 失败")
	expect("问到失败", bad, "status=0 失败")
	expect("问不了结果的渠道", plain, "status=1")
	expect("刚开始不久的不去问", a, "status=0 重装中")
	for _, ext := range settleAsked {
		if ext == "a" || ext == "plain" {
			t.Errorf("不该去问 %s", ext)
		}
	}
	settleOutcome["pending"] = nil
	ReconcileReinstall(ctx)
	expect("下一轮问到了", pending, "status=1 203.0.113.21")
}
