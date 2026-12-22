package metrics_service

// #113：采集按主机行的「渠道 + 接入点 + 外部 id」把上游采样对到本地实例；没有主机行的老实例才退回 identifier；
// 对不上的不再静默跳过，每轮出一条汇总日志。
//
// 两个假开通插件（都支持接入点、都实现批量指标），每个采集源（插件全局配置那份 / 每个接入点那份）返回什么由
// fmData 决定，不连任何上游。需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	fmA = "fumetrics_a"
	fmB = "fumetrics_b"
)

// fmData 「插件名/数据集」→ 上游返回的机器。数据集 = 接入点配置里的 set，插件全局配置那份是空串。没配的采集源报错。
var fmData = struct {
	sync.Mutex
	m map[string][]plugin.InstanceMetrics
}{m: map[string][]plugin.InstanceMetrics{}}

func fmSet(name, set string, ms ...plugin.InstanceMetrics) {
	fmData.Lock()
	defer fmData.Unlock()
	fmData.m[name+"/"+set] = ms
}

func fmCPU(ext string, cpu float64) plugin.InstanceMetrics {
	return plugin.InstanceMetrics{ExternalID: ext, CPUUsage: cpu, TrafficUsedGB: cpu / 10, CollectedAt: time.Now()}
}

type fmPlugin struct{ name, set string }

func (p *fmPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypeProvisioner, Title: "采集测试", Version: "0"}
}
func (p *fmPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &fmPlugin{name: p.name, set: cfg["set"]}
}
func (p *fmPlugin) BatchMetrics(context.Context) ([]plugin.InstanceMetrics, error) {
	fmData.Lock()
	defer fmData.Unlock()
	v, ok := fmData.m[p.name+"/"+p.set]
	if !ok {
		return nil, errors.New("这个采集源没配测试数据")
	}
	return append([]plugin.InstanceMetrics(nil), v...), nil
}
func (*fmPlugin) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, errors.New("不开通")
}
func (*fmPlugin) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*fmPlugin) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*fmPlugin) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fmPlugin) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*fmPlugin) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

func init() {
	plugin.Register(&fmPlugin{name: fmA})
	plugin.Register(&fmPlugin{name: fmB})
}

func TestCollectMetricsMatchesByChannelEndpointExternalID(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	var steps []func()
	t.Cleanup(func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	})
	del := func(sql string, args ...any) {
		steps = append(steps, func() { _, _ = pool.Exec(context.Background(), sql, args...) })
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	for _, n := range []string{fmA, fmB} {
		if err := globals.PluginManager.SetEnabled(ctx, n, true); err != nil {
			t.Fatal(err)
		}
		n := n
		steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), n, false) })
	}
	endpoint := func(name, set string) int64 {
		ep := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled)
			VALUES ($1, $2, jsonb_build_object('set', $3::text), true) RETURNING id`, name, "采集测试-"+set+"-"+sfx, set)
		del(`DELETE FROM provisioner_endpoints WHERE id = $1`, ep)
		return ep
	}
	epA1, epA2, epB1 := endpoint(fmA, "a1"), endpoint(fmA, "a2"), endpoint(fmB, "b1")

	uid := id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "fum-u-"+sfx)
	del(`DELETE FROM users WHERE id = $1`, uid)
	tenant := id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'fum') RETURNING id`, uid)
	del(`DELETE FROM tenants WHERE id = $1`, tenant)
	cat := id(`INSERT INTO product_categories (name, code) VALUES ('fum', $1) RETURNING id`, "fum-cat-"+sfx)
	del(`DELETE FROM product_categories WHERE id = $1`, cat)
	product := func(ptype string, ep int64) int64 {
		crt := id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'fum', $2) RETURNING id`, fmt.Sprintf("fum-crt-%s-%d-%s", ptype, ep, sfx), ptype)
		del(`DELETE FROM cloud_resource_types WHERE id = $1`, crt)
		pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status, provision_params)
			VALUES ($1, $2, 'fum', $3, '["prepaid"]'::jsonb, 1, jsonb_build_object('endpoint_id', $4::bigint)) RETURNING id`,
			cat, crt, fmt.Sprintf("fum-p-%s-%d-%s", ptype, ep, sfx), ep)
		del(`DELETE FROM products WHERE id = $1`, pid)
		return pid
	}
	pA, pA1 := product(fmA, 0), product(fmA, epA1)
	del(`DELETE FROM instance_metrics WHERE tenant_id = $1`, tenant)
	del(`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
	del(`DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
	seq := 0
	inst := func(pid int64, ident string, status int, deleted bool) int64 {
		seq++
		if ident == "" {
			ident = fmt.Sprintf("INS%s%02d", sfx[len(sfx)-12:], seq)
		}
		return id(`INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type, deleted_at)
			VALUES ($1, $2, $3, $4, '{}'::jsonb, $5::smallint, 'prepaid', CASE WHEN $6 THEN NOW() END) RETURNING id`,
			tenant, pid, fmt.Sprintf("fum-%d", seq), ident, status, deleted)
	}
	host := func(si int64, prov string, ep int64, ext string) {
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, $3, $4, 'active')`, si, prov, ep, ext); err != nil {
			t.Fatal(err)
		}
	}
	// 一台 INS 实例挂一行主机：(插件, 接入点, 外部 id)
	ins := func(prov string, ep int64, ext string) int64 {
		si := inst(pA, "", 1, false)
		host(si, prov, ep, ext)
		return si
	}

	// 魔方云式的撞号：三个采集源（全局 / 接入点 a1 / 接入点 a2）和另一个插件 B 都有一台 id 42
	siG := ins(fmA, 0, "42")
	siA1 := ins(fmA, epA1, "42")
	siA2 := ins(fmA, epA2, "42")
	siB := ins(fmB, epB1, "42") // B 的接入点 b1 这轮没有 42：不能拿 A 的、也不能拿 B 全局那份的
	siMissing := ins(fmA, epA1, "999")
	siSuspended := inst(pA, "", 2, false) // 已暂停的照样采
	host(siSuspended, fmA, 0, "43")
	siDup1, siDup2 := ins(fmA, epA2, "dup-1"), ins(fmA, epA2, "dup-1") // 同一台上游机器挂了两个在管实例：都不落
	siEmpty := ins(fmA, 0, "")                                         // 开通中，外部 id 还没回来
	siManual := ins("manual", 0, "42")
	siDeleted := inst(pA, "", 1, true)
	host(siDeleted, fmA, 0, "500")
	siTerminated := inst(pA, "", 4, false)
	host(siTerminated, fmA, 0, "501")
	// 没有主机行的老实例：identifier 就是渠道 id，渠道取商品的资源类型，接入点取商品开通参数
	siLegacy := inst(pA1, "77", 1, false)
	siLegacyAmbig := inst(pA1, "88", 1, false) // a1、a2 都有 88：只认商品配的接入点 a1
	siLegacyINS := inst(pA, "", 1, false)      // INS 编号又没有主机行：没法对，也不算「没对上」

	fmSet(fmA, "", fmCPU("42", 11), fmCPU("43", 12), fmCPU("500", 13), fmCPU("501", 14), fmCPU("not-ours", 15))
	fmSet(fmA, "a1", fmCPU("42", 21), fmCPU("77", 31), fmCPU("88", 41))
	fmSet(fmA, "a2", fmCPU("42", 22), fmCPU("dup-1", 23), fmCPU("88", 42))
	fmSet(fmB, "", fmCPU("42", 99))
	fmSet(fmB, "b1")

	var buf bytes.Buffer
	hlog.SetOutput(&buf)
	hlog.SetLevel(hlog.LevelInfo)
	defer hlog.SetOutput(os.Stderr)
	CollectMetrics(ctx)
	logs := buf.String()

	type got struct {
		n   int
		cpu float64
	}
	sample := func(si int64) got {
		t.Helper()
		var g got
		if err := pool.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(cpu_usage), 0)::float8 FROM instance_metrics WHERE service_instance_id = $1`, si).
			Scan(&g.n, &g.cpu); err != nil {
			t.Fatal(err)
		}
		return g
	}
	want := map[string]struct {
		si  int64
		cpu float64 // 0 = 不该有采样
	}{
		"全局配置那份的 42":           {siG, 11},
		"接入点 a1 的 42":          {siA1, 21},
		"接入点 a2 的 42":          {siA2, 22},
		"插件 B 接入点 b1（这轮没有 42）": {siB, 0},
		"上游没有的 999":            {siMissing, 0},
		"已暂停":                  {siSuspended, 12},
		"三元组重复 1":              {siDup1, 0},
		"三元组重复 2":              {siDup2, 0},
		"外部 id 为空":             {siEmpty, 0},
		"手工渠道":                 {siManual, 0},
		"已删除":                  {siDeleted, 0},
		"已终止":                  {siTerminated, 0},
		"老实例按 identifier":      {siLegacy, 31},
		"老实例两个接入点都有：认商品的接入点": {siLegacyAmbig, 41},
		"INS 编号没有主机行":        {siLegacyINS, 0},
	}
	for what, w := range want {
		g := sample(w.si)
		switch {
		case w.cpu == 0 && g.n != 0:
			t.Errorf("%s（si=%d）不该有采样，落了 %d 条（cpu=%v）", what, w.si, g.n, g.cpu)
		case w.cpu != 0 && (g.n != 1 || g.cpu != w.cpu):
			t.Errorf("%s（si=%d）应落 1 条、cpu=%v，得到 %d 条、cpu=%v", what, w.si, w.cpu, g.n, g.cpu)
		}
	}

	// 汇总日志：一轮一条，写清对上几台、没对上几台和样例；三元组重复单独一条
	t.Logf("采集日志：\n%s", logs)
	var summary string
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "metrics_collect: 本轮") {
			if summary != "" {
				t.Fatalf("汇总日志一轮只该有一条：\n%s", logs)
			}
			summary = line
		}
	}
	if summary == "" {
		t.Fatalf("没有每轮的汇总日志：\n%s", logs)
	}
	for _, s := range []string{"对上 6 台", "没对上 2 台", fmt.Sprint(siMissing), fmt.Sprint(siB)} {
		if !strings.Contains(summary, s) {
			t.Errorf("汇总日志里应有 %q：%s", s, summary)
		}
	}
	if !strings.Contains(logs, "重复") || !strings.Contains(logs, fmt.Sprint(siDup1)) || !strings.Contains(logs, fmt.Sprint(siDup2)) {
		t.Errorf("三元组重复应记一条日志、带上两台实例：\n%s", logs)
	}
	if n := strings.Count(logs, "\n"); n > 10 {
		t.Errorf("一轮不该刷这么多行日志（%d 行）", n)
	}
}

// 接入点这轮拉取失败：它名下的实例记成「没拉到」，不混进「没对上」；别的采集源照常落库。
func TestCollectMetricsSourceFailureIsNotMismatch(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	var steps []func()
	t.Cleanup(func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	})
	del := func(sql string, args ...any) {
		steps = append(steps, func() { _, _ = pool.Exec(context.Background(), sql, args...) })
	}
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	if err := globals.PluginManager.SetEnabled(ctx, fmA, true); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), fmA, false) })
	_ = globals.PluginManager.SetEnabled(ctx, fmB, false)
	epOK := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{"set":"ok"}'::jsonb, true) RETURNING id`, fmA, "ok-"+sfx)
	del(`DELETE FROM provisioner_endpoints WHERE id = $1`, epOK)
	epBad := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{"set":"broken"}'::jsonb, true) RETURNING id`, fmA, "bad-"+sfx)
	del(`DELETE FROM provisioner_endpoints WHERE id = $1`, epBad)
	epOff := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{"set":"ok"}'::jsonb, false) RETURNING id`, fmA, "off-"+sfx)
	del(`DELETE FROM provisioner_endpoints WHERE id = $1`, epOff)
	uid := id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "fum2-u-"+sfx)
	del(`DELETE FROM users WHERE id = $1`, uid)
	tenant := id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'fum2') RETURNING id`, uid)
	del(`DELETE FROM tenants WHERE id = $1`, tenant)
	cat := id(`INSERT INTO product_categories (name, code) VALUES ('fum2', $1) RETURNING id`, "fum2-cat-"+sfx)
	del(`DELETE FROM product_categories WHERE id = $1`, cat)
	crt := id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'fum2', $2) RETURNING id`, "fum2-crt-"+sfx, fmA)
	del(`DELETE FROM cloud_resource_types WHERE id = $1`, crt)
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'fum2', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "fum2-p-"+sfx)
	del(`DELETE FROM products WHERE id = $1`, pid)
	del(`DELETE FROM instance_metrics WHERE tenant_id = $1`, tenant)
	del(`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
	del(`DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
	ins := func(ep int64, ext string) int64 {
		si := id(`INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type)
			VALUES ($1, $2, $3, $4, '{}'::jsonb, 1, 'prepaid') RETURNING id`, tenant, pid, "fum2-"+ext, "INS"+sfx[len(sfx)-10:]+ext)
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id)
			VALUES ($1, $2, $3, $4)`, si, fmA, ep, ext); err != nil {
			t.Fatal(err)
		}
		return si
	}
	siOK := ins(epOK, "1")
	siBad := ins(epBad, "2")
	siOff := ins(epOff, "3")
	fmSet(fmA, "ok", fmCPU("1", 5))
	fmData.Lock()
	delete(fmData.m, fmA+"/broken")
	delete(fmData.m, fmA+"/")
	fmData.Unlock()

	var buf bytes.Buffer
	hlog.SetOutput(&buf)
	hlog.SetLevel(hlog.LevelInfo)
	defer hlog.SetOutput(os.Stderr)
	CollectMetrics(ctx)
	logs := buf.String()
	t.Logf("采集日志：\n%s", logs)

	var n int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_metrics WHERE service_instance_id = $1`, siOK).Scan(&n)
	if n != 1 {
		t.Fatalf("正常的接入点照常落库，得到 %d 条", n)
	}
	var summary string
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "metrics_collect: 本轮") {
			summary = line
		}
	}
	if !strings.Contains(summary, "没对上 0 台") {
		t.Errorf("拉取失败 / 接入点停用的不算「没对上」：%s", summary)
	}
	for _, si := range []int64{siBad, siOff} {
		if !strings.Contains(summary, fmt.Sprint(si)) {
			t.Errorf("没拉到的实例 %d 应出现在汇总里：%s", si, summary)
		}
	}
}
