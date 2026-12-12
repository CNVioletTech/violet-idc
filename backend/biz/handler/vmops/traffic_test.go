package vmops

// 2.6.1 #110 B5：GET /:id/traffic + /capabilities 的 traffic。
//   - 现查型渠道（TrafficUsageSource，老财务）：source=upstream，已用 / 额度 / 剩余 / 百分比 + 按天；
//   - 上报型渠道（TrafficReporter，魔方云）：有采样 → source=metrics（额度取 specs.traffic_quota_gb，没有按天）；
//     没采样但配了额度 → source=quota_only，used_gb / remaining_gb / used_percent 为 null（字段照出）；
//     两样都没有 → traffic=false、接口 68226；
//   - 只报带宽的渠道（Proxmox / pvecloud）：traffic=false；
//   - 参数不对 10003。
// 需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

type fuTrafficBase struct{}

func (*fuTrafficBase) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*fuTrafficBase) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*fuTrafficBase) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*fuTrafficBase) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fuTrafficBase) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*fuTrafficBase) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

// 现查型
type fuTrafficLive struct{ fuTrafficBase }

var fuLive = struct {
	sync.Mutex
	last plugin.TrafficQuery
}{}

func (*fuTrafficLive) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "futrafficlive", Type: plugin.TypeProvisioner, Title: "现查流量", Version: "0"}
}
func (*fuTrafficLive) WithConfig(map[string]string) plugin.Plugin { return &fuTrafficLive{} }
func (*fuTrafficLive) TrafficUsage(_ context.Context, _ plugin.ResourceRef, q plugin.TrafficQuery) (*plugin.TrafficUsage, error) {
	fuLive.Lock()
	fuLive.last = q
	fuLive.Unlock()
	tu := &plugin.TrafficUsage{UsedGB: 153.956, QuotaGB: 1000, DailySupported: true}
	if q.Daily {
		tu.Daily = []plugin.TrafficDay{{Date: "2026-12-01", InGB: 15.134, OutGB: 15.31}}
	}
	return tu, nil
}

// 上报型（像魔方云）
type fuTrafficReporter struct{ fuTrafficBase }

func (*fuTrafficReporter) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "futrafficrep", Type: plugin.TypeProvisioner, Title: "上报流量", Version: "0"}
}
func (*fuTrafficReporter) WithConfig(map[string]string) plugin.Plugin { return &fuTrafficReporter{} }
func (*fuTrafficReporter) ReportsTrafficUsed() bool                   { return true }

// 只报带宽（像 Proxmox）
type fuTrafficNone struct{ fuTrafficBase }

func (*fuTrafficNone) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "futrafficnone", Type: plugin.TypeProvisioner, Title: "没有流量", Version: "0"}
}
func (*fuTrafficNone) WithConfig(map[string]string) plugin.Plugin { return &fuTrafficNone{} }

func init() {
	plugin.Register(&fuTrafficLive{})
	plugin.Register(&fuTrafficReporter{})
	plugin.Register(&fuTrafficNone{})
}

func TestResolveTrafficRange(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local)
	ok := []struct{ s, e, ws, we string }{
		{"", "", "2026-12-01", "2026-12-12"},
		{"2026-11-15", "", "2026-11-15", "2026-12-12"},
		{"", "2026-10-20", "2026-10-01", "2026-10-20"},
		{"2026-09-12", "2026-12-12", "2026-09-12", "2026-12-12"}, // 92 天整
	}
	for _, tc := range ok {
		s, e, err := service_instance_service.ResolveTrafficRange(tc.s, tc.e, now)
		if err != nil || s != tc.ws || e != tc.we {
			t.Errorf("(%q,%q) = %q,%q,%v，想要 %q,%q", tc.s, tc.e, s, e, err, tc.ws, tc.we)
		}
	}
	for _, bad := range [][2]string{{"2026-12-10", "2026-12-01"}, {"2026-09-11", "2026-12-12"}, {"12/01", ""}, {"", "2026-13-01"}} {
		if _, _, err := service_instance_service.ResolveTrafficRange(bad[0], bad[1], now); err == nil {
			t.Errorf("(%q,%q) 应拒绝", bad[0], bad[1])
		}
	}
}

func TestTrafficEndpoint(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	pool := globals.DB.Pool
	r := vmEngine()
	get := func(tid, sid int64, q string) map[string]any {
		return callJSON(t, r, "GET", fmt.Sprintf("/api/v1/service-instances/%d/traffic%s", sid, q), tid, "")
	}
	caps := func(tid, sid int64) map[string]any {
		d, _ := callJSON(t, r, "GET", fmt.Sprintf("/api/v1/service-instances/%d/capabilities", sid), tid, "")["data"].(map[string]any)
		return d
	}
	data := func(m map[string]any) map[string]any { d, _ := m["data"].(map[string]any); return d }

	// 现查型（老财务）
	tid, sid := pluginInstance(t, "futrafficlive", `{}`)
	if caps(tid, sid)["traffic"] != true {
		t.Fatal("现查型渠道 traffic 应为 true")
	}
	d := data(get(tid, sid, "?start=2026-12-01&end=2026-12-11"))
	if d["source"] != "upstream" || d["used_gb"] != 153.96 || d["quota_gb"] != float64(1000) || d["remaining_gb"] != 846.04 ||
		d["used_percent"] != 15.4 || d["daily_supported"] != true || d["start"] != "2026-12-01" || d["end"] != "2026-12-11" || d["updated_at"] == "" {
		t.Fatalf("现查型响应不对: %v", d)
	}
	days, _ := d["daily"].([]any)
	if len(days) != 1 || !strings.Contains(fmt.Sprint(days[0]), "in_gb:15.13") {
		t.Fatalf("按天数据（两位小数）: %v", d["daily"])
	}
	fuLive.Lock()
	last := fuLive.last
	fuLive.Unlock()
	if last.Start != "2026-12-01" || last.End != "2026-12-11" || !last.Daily {
		t.Fatalf("区间应原样交给渠道: %+v", last)
	}
	d = data(get(tid, sid, "?daily=0"))
	if days, _ := d["daily"].([]any); len(days) != 0 || d["used_gb"] != 153.96 {
		t.Fatalf("daily=0 不要按天数据: %v", d)
	}
	if m := get(tid, sid, "?start=2026-12-10&end=2026-12-01"); m["code"] != float64(code.InvalidRequest) {
		t.Fatalf("区间倒了应 10003: %v", m)
	}

	// 上报型（魔方云）：配了额度、没采样 → quota_only，已用等为 null
	tid2, sid2 := pluginInstance(t, "futrafficrep", `{"traffic_quota_gb": "500"}`)
	if caps(tid2, sid2)["traffic"] != true {
		t.Fatal("上报型配了额度 traffic 应为 true")
	}
	m := get(tid2, sid2, "")
	d = data(m)
	for _, k := range []string{"used_gb", "remaining_gb", "used_percent"} {
		if v, has := d[k]; !has || v != nil {
			t.Fatalf("拿不到已用量时 %s 应照出、值为 null: %v", k, m)
		}
	}
	if d["source"] != "quota_only" || d["quota_gb"] != float64(500) || d["daily_supported"] != false || d["updated_at"] != "" {
		t.Fatalf("quota_only 响应不对: %v", d)
	}
	// 有了采样 → metrics
	at := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	if _, err := pool.Exec(ctx, `INSERT INTO instance_metrics (service_instance_id, tenant_id, traffic_used_gb, granularity, collected_at)
		VALUES ($1, $2, 460.5, 'raw', $3)`, sid2, tid2, at); err != nil {
		t.Fatal(err)
	}
	d = data(get(tid2, sid2, ""))
	if d["source"] != "metrics" || d["used_gb"] != 460.5 || d["remaining_gb"] != 39.5 || d["used_percent"] != 92.1 {
		t.Fatalf("metrics 响应不对: %v", d)
	}
	if ts, _ := time.Parse(time.RFC3339, fmt.Sprint(d["updated_at"])); !ts.Equal(at) {
		t.Fatalf("updated_at 应是采样时间: %v", d["updated_at"])
	}

	// 上报型：没额度也没采样 → traffic=false、68226
	tid3, sid3 := pluginInstance(t, "futrafficrep", `{}`)
	if caps(tid3, sid3)["traffic"] != false {
		t.Fatal("没额度没采样 traffic 应为 false")
	}
	if m := get(tid3, sid3, ""); m["code"] != float64(code.VMFeatureUnsupported) {
		t.Fatalf("应 68226: %v", m)
	}
	// 只报带宽的渠道：即使配了额度、有带宽采样也没有
	tid4, sid4 := pluginInstance(t, "futrafficnone", `{"traffic_quota_gb": 100}`)
	if _, err := pool.Exec(ctx, `INSERT INTO instance_metrics (service_instance_id, tenant_id, bandwidth_in, granularity, collected_at)
		VALUES ($1, $2, 12, 'raw', NOW())`, sid4, tid4); err != nil {
		t.Fatal(err)
	}
	if caps(tid4, sid4)["traffic"] != false {
		t.Fatal("只报带宽的渠道 traffic 应为 false")
	}
	if m := get(tid4, sid4, ""); m["code"] != float64(code.VMFeatureUnsupported) {
		t.Fatalf("应 68226: %v", m)
	}
	// 别人的实例
	if m := get(tid4, sid, ""); m["code"] != float64(code.ServiceInstanceNotFound) {
		t.Fatalf("别人的实例应 60501: %v", m)
	}
}
