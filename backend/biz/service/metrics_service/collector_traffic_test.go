package metrics_service

// 批量指标不带已用流量、但能逐台现查的渠道（魔方云）：只问配了流量额度、运行中的机器；查到再落采样；
// 没查到的照样落、已用流量记 0；连着失败 3 台就停。需要真实 PostgreSQL，连不上就跳过。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const fmT = "fumetrics_t"

// fmTraffic 逐台现查时：ask 每台被问到时调一次，回已用、额度或错误。
var fmTraffic struct {
	asked []string
	ask   func(ref plugin.ResourceRef) (*plugin.TrafficUsage, error)
}

type fmTrafficPlugin struct{ fmPlugin }

func (p *fmTrafficPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &fmTrafficPlugin{fmPlugin{name: p.name, set: cfg["set"]}}
}
func (p *fmTrafficPlugin) TrafficUsage(_ context.Context, ref plugin.ResourceRef, _ plugin.TrafficQuery) (*plugin.TrafficUsage, error) {
	fmTraffic.asked = append(fmTraffic.asked, ref.ExternalID)
	return fmTraffic.ask(ref)
}

func init() { plugin.Register(&fmTrafficPlugin{fmPlugin{name: fmT}}) }

func TestCollectMetricsAsksTrafficOnlyForQuota(t *testing.T) {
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
	oldGap := trafficAskGap
	trafficAskGap = time.Millisecond
	steps = append(steps, func() { trafficAskGap = oldGap })
	if err := globals.PluginManager.SetEnabled(ctx, fmT, true); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), fmT, false) })
	_ = globals.PluginManager.SetEnabled(ctx, fmA, false)
	_ = globals.PluginManager.SetEnabled(ctx, fmB, false)
	ep := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{"set":"t"}'::jsonb, true) RETURNING id`, fmT, "t-"+sfx)
	del(`DELETE FROM provisioner_endpoints WHERE id = $1`, ep)
	uid := id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "fumt-u-"+sfx)
	del(`DELETE FROM users WHERE id = $1`, uid)
	tenant := id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'fumt') RETURNING id`, uid)
	del(`DELETE FROM tenants WHERE id = $1`, tenant)
	cat := id(`INSERT INTO product_categories (name, code) VALUES ('fumt', $1) RETURNING id`, "fumt-cat-"+sfx)
	del(`DELETE FROM product_categories WHERE id = $1`, cat)
	crt := id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'fumt', $2) RETURNING id`, "fumt-crt-"+sfx, fmT)
	del(`DELETE FROM cloud_resource_types WHERE id = $1`, crt)
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, 'fumt', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, cat, crt, "fumt-p-"+sfx)
	del(`DELETE FROM products WHERE id = $1`, pid)
	del(`DELETE FROM instance_metrics WHERE tenant_id = $1`, tenant)
	del(`DELETE FROM service_instance_hosts WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`, tenant)
	del(`DELETE FROM service_instances WHERE tenant_id = $1`, tenant)
	ins := func(ext, specs string, status int) int64 {
		si := id(`INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6, 'prepaid') RETURNING id`, tenant, pid, "fumt-"+ext, "INS"+sfx[len(sfx)-10:]+ext, specs, status)
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id)
			VALUES ($1, $2, $3, $4)`, si, fmT, ep, ext); err != nil {
			t.Fatal(err)
		}
		return si
	}
	quota := `{"traffic_quota_gb":"100"}`
	siNone := ins("1", `{}`, 1)
	siZero := ins("2", `{"traffic_quota_gb":"0"}`, 1)
	siPaused := ins("3", quota, 2)
	siQ := []int64{ins("11", quota, 1), ins("12", `{"traffic_quota_gb":100}`, 1), ins("13", quota, 1), ins("14", quota, 1), ins("15", quota, 1), ins("16", quota, 1)}
	fmData.Lock()
	delete(fmData.m, fmT+"/")
	fmData.Unlock()
	exts := []string{"1", "2", "3", "11", "12", "13", "14", "15", "16"}
	var ms []plugin.InstanceMetrics
	for i, e := range exts {
		ms = append(ms, fmCPU(e, float64(i+1)))
	}
	fmSet(fmT, "t", ms...)

	type got struct {
		n                  int
		cpu, used, percent float64
	}
	latest := func(si int64) (g got) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_metrics WHERE service_instance_id = $1`, si).Scan(&g.n); err != nil {
			t.Fatal(err)
		}
		if g.n > 0 {
			if err := pool.QueryRow(ctx, `SELECT cpu_usage::float8, traffic_used_gb::float8, traffic_percent::float8 FROM instance_metrics
				WHERE service_instance_id = $1 ORDER BY collected_at DESC, id DESC LIMIT 1`, si).Scan(&g.cpu, &g.used, &g.percent); err != nil {
				t.Fatal(err)
			}
		}
		return g
	}
	run := func() string {
		t.Helper()
		fmTraffic.asked = nil
		var buf bytes.Buffer
		hlog.SetOutput(&buf)
		hlog.SetLevel(hlog.LevelInfo)
		defer hlog.SetOutput(os.Stderr)
		CollectMetrics(ctx)
		return buf.String()
	}

	// 第一轮：都查得到。被问到时，没配额度的已经落好，自己这轮的还没落（不会先落个 0）
	fmTraffic.ask = func(ref plugin.ResourceRef) (*plugin.TrafficUsage, error) {
		if g := latest(siNone); g.n != 1 {
			t.Errorf("不用现查的应先落完，得到 %d 条", g.n)
		}
		if g := latest(ref.InstanceID); g.n != 0 {
			t.Errorf("si=%d 还没查到已用流量就先落了采样：%+v", ref.InstanceID, g)
		}
		switch ref.ExternalID {
		case "12":
			return &plugin.TrafficUsage{UsedGB: 250, QuotaGB: 100}, nil // 超了：百分比封顶 100
		case "13":
			return &plugin.TrafficUsage{UsedGB: 30}, nil // 上游不限额度：没有百分比
		}
		return &plugin.TrafficUsage{UsedGB: 40.5, QuotaGB: 150}, nil
	}
	logs := run()
	if want := []string{"11", "12", "13", "14", "15", "16"}; !reflect.DeepEqual(fmTraffic.asked, want) {
		t.Fatalf("只该逐台问运行中、配了额度的，每台一次：应 %v，问了 %v", want, fmTraffic.asked)
	}
	for what, w := range map[string]struct {
		si int64
		g  got
	}{
		"没配额度":       {siNone, got{1, 1, 0.1, 0}},
		"额度为 0":      {siZero, got{1, 2, 0.2, 0}},
		"已暂停":        {siPaused, got{1, 3, 0.3, 0}},
		"配了额度":       {siQ[0], got{1, 4, 40.5, 27}},
		"超了，百分比封顶":   {siQ[1], got{1, 5, 250, 100}},
		"上游不限，没有百分比": {siQ[2], got{1, 6, 30, 0}},
	} {
		if g := latest(w.si); g != w.g {
			t.Errorf("%s（si=%d）：应 %+v，得到 %+v", what, w.si, w.g, g)
		}
	}
	if !strings.Contains(logs, "逐台查已用流量 6 台、没查到 0 台") {
		t.Errorf("汇总日志应写清逐台查了几台：\n%s", logs)
	}

	// 第二轮：第一台失败、第二台成功（连续失败清零），后面全失败 → 连着 3 台就停，最后一台不再问
	fmTraffic.ask = func(ref plugin.ResourceRef) (*plugin.TrafficUsage, error) {
		if ref.ExternalID == "12" {
			return &plugin.TrafficUsage{UsedGB: 60, QuotaGB: 100}, nil
		}
		return nil, errors.New("http 403")
	}
	logs = run()
	if want := []string{"11", "12", "13", "14", "15"}; !reflect.DeepEqual(fmTraffic.asked, want) {
		t.Fatalf("连着 3 台失败应停：应 %v，问了 %v", want, fmTraffic.asked)
	}
	for i, si := range siQ {
		w := got{2, float64(i + 4), 0, 0}
		if i == 1 {
			w.used, w.percent = 60, 60
		}
		if g := latest(si); g != w {
			t.Errorf("第二轮 si=%d：没查到的也要落、已用记 0，应 %+v，得到 %+v", si, w, g)
		}
	}
	if !strings.Contains(logs, "逐台查已用流量 5 台、没查到 5 台") || !strings.Contains(logs, "剩下 1 台这轮不查了") {
		t.Errorf("日志应写清没查到几台、停了几台：\n%s", logs)
	}
}
