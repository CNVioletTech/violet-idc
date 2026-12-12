package vmops

// 2.6.1 #110 B1（平台侧）：
//   - GET /snapshots、/backups 多回 can_create / create_hint（渠道实现 SnapshotCreateGate 时可能是 false）；
//   - POST /backups 可带 {"note"}：渠道实现 BackupNoteCreator 才带给上游，超 100 字 68229；
//   - /capabilities 多 backup_note；
//   - 渠道经 InstanceInfo.SpecLimits 报的快照 / 备份数量写进 specs（只认白名单键），快照限额就按它算。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

const fuSnapFakeName = "fusnapfake"

// fuSnapFake 带备注建备份、会说「建不了」的假渠道。
type fuSnapFake struct{}

var fuSnap = struct {
	sync.Mutex
	blocked     string
	notes       []string
	plainCreate int
	snaps       []plugin.Snapshot
	descs       []string
	info        *plugin.InstanceInfo
}{}

func (*fuSnapFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fuSnapFakeName, Type: plugin.TypeProvisioner, Title: "假快照渠道", Version: "0"}
}
func (*fuSnapFake) WithConfig(map[string]string) plugin.Plugin { return &fuSnapFake{} }
func (*fuSnapFake) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*fuSnapFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*fuSnapFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*fuSnapFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fuSnapFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*fuSnapFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*fuSnapFake) Describe(context.Context, plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	fuSnap.Lock()
	defer fuSnap.Unlock()
	return fuSnap.info, nil
}
func (*fuSnapFake) ListSnapshots(context.Context, plugin.ResourceRef) ([]plugin.Snapshot, error) {
	fuSnap.Lock()
	defer fuSnap.Unlock()
	return append([]plugin.Snapshot{}, fuSnap.snaps...), nil
}
func (*fuSnapFake) CreateSnapshot(_ context.Context, _ plugin.ResourceRef, name, desc string) error {
	fuSnap.Lock()
	defer fuSnap.Unlock()
	fuSnap.descs = append(fuSnap.descs, desc)
	fuSnap.snaps = append(fuSnap.snaps, plugin.Snapshot{Name: name, Disk: "sys"})
	return nil
}
func (*fuSnapFake) DeleteSnapshot(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*fuSnapFake) RollbackSnapshot(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fuSnapFake) ListBackups(context.Context, plugin.ResourceRef) ([]plugin.Backup, error) {
	return []plugin.Backup{{ID: "b1", Disk: "sys"}}, nil
}
func (*fuSnapFake) CreateBackup(context.Context, plugin.ResourceRef) error {
	fuSnap.Lock()
	defer fuSnap.Unlock()
	fuSnap.plainCreate++
	return nil
}
func (*fuSnapFake) CreateBackupWithNote(_ context.Context, _ plugin.ResourceRef, note string) error {
	fuSnap.Lock()
	defer fuSnap.Unlock()
	fuSnap.notes = append(fuSnap.notes, note)
	return nil
}
func (*fuSnapFake) RestoreBackup(context.Context, plugin.ResourceRef, string) error { return nil }
func (*fuSnapFake) DeleteBackup(context.Context, plugin.ResourceRef, string) error  { return nil }
func (*fuSnapFake) CreateBlockedReason(context.Context, plugin.ResourceRef) string {
	fuSnap.Lock()
	defer fuSnap.Unlock()
	return fuSnap.blocked
}

func init() { plugin.Register(&fuSnapFake{}) }

// pluginInstance 一个挂在 pluginName 接入点上的运行中实例（主机行已建），返回租户、实例。
func pluginInstance(t *testing.T, pluginName, specs string) (tenantID, siID int64) {
	t.Helper()
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	var steps []func()
	t.Cleanup(func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	})
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	if err := globals.PluginManager.SetEnabled(ctx, pluginName, true); err != nil {
		t.Fatal(err)
	}
	steps = append(steps, func() { _ = globals.PluginManager.SetEnabled(context.Background(), pluginName, false) })
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "pi_u_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	tenantID = id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, "pi_t_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID) })
	ep := id(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, '{}'::jsonb, true) RETURNING id`,
		pluginName, "pi-ep-"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM provisioner_endpoints WHERE id = $1`, ep) })
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "pi_c_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, $2, 1) RETURNING id`, "pi_rt_"+sfx, pluginName)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "pi_p_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	siID = id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', $3::jsonb, 1, 'prepaid') RETURNING id`,
		tenantID, pid, specs)
	steps = append(steps, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1`, siID)
		_, _ = pool.Exec(ctx, `DELETE FROM instance_metrics WHERE service_instance_id = $1`, siID)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, siID)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, siID)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id,
		power_status, provision_status, last_synced_at) VALUES ($1, $2, $3, 'ext-1', 'on', 'active', NOW())`, siID, pluginName, ep); err != nil {
		t.Fatal(err)
	}
	return tenantID, siID
}

// vmEngine 用户端 vmOps 路由的子集（同 common_routes），租户由请求头 X-T 模拟。
func vmEngine() *route.Engine {
	r := noteEngine()
	g := r.Group("/api/v1/service-instances", ActionLog(entity.ActorUser))
	g.GET("/:id/snapshots", Snapshots)
	g.POST("/:id/snapshots", CreateSnapshot)
	g.GET("/:id/backups", Backups)
	g.POST("/:id/backups", CreateBackup)
	g.GET("/:id/capabilities", Capabilities)
	g.GET("/:id/traffic", Traffic)
	g.DELETE("/:id/snapshots/:name", DeleteSnapshot)
	g.POST("/:id/backups/restore", RestoreBackup)
	return r
}

func callJSON(t *testing.T, r *route.Engine, method, path string, tenantID int64, body string) map[string]any {
	t.Helper()
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: strings.NewReader(body), Len: -1}
	}
	w := ut.PerformRequest(r, method, path, b,
		ut.Header{Key: "Content-Type", Value: "application/json"}, ut.Header{Key: "X-T", Value: fmt.Sprint(tenantID)})
	var m map[string]any
	if err := sonic.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("%s %s 响应不是 JSON: %s", method, path, w.Body.String())
	}
	return m
}

func TestSnapshotGateBackupNoteAndSpecLimits(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	fuSnap.Lock()
	fuSnap.blocked, fuSnap.notes, fuSnap.plainCreate, fuSnap.snaps = "", nil, 0, nil
	fuSnap.info = &plugin.InstanceInfo{PowerStatus: plugin.PowerOn,
		SpecLimits: map[string]int{"snapshot_limit": 1, "backup_limit": 2, "traffic_quota_gb": 500, "ip_limit": 9}}
	fuSnap.Unlock()
	tenantID, siID := pluginInstance(t, fuSnapFakeName, `{"cpu": 2}`)
	r := vmEngine()
	base := fmt.Sprintf("/api/v1/service-instances/%d", siID)
	data := func(m map[string]any) map[string]any {
		d, _ := m["data"].(map[string]any)
		return d
	}

	// 能建：can_create=true、hint 空；磁盘名带出来
	fuSnap.Lock()
	fuSnap.snaps = []plugin.Snapshot{{Name: "s0", Disk: "kvm-system"}}
	fuSnap.Unlock()
	m := callJSON(t, r, "GET", base+"/snapshots", tenantID, "")
	d := data(m)
	if d["can_create"] != true || d["create_hint"] != "" || !strings.Contains(fmt.Sprint(d["list"]), "kvm-system") {
		t.Fatalf("快照列表应带 can_create=true 和 disk: %v", m)
	}
	// 建不了：can_create=false + 原因（列表照常）
	fuSnap.Lock()
	fuSnap.blocked = "上游没给磁盘信息，暂不能创建快照和备份"
	fuSnap.Unlock()
	for _, p := range []string{"/snapshots", "/backups"} {
		d := data(callJSON(t, r, "GET", base+p, tenantID, ""))
		if d["can_create"] != false || d["create_hint"] != "上游没给磁盘信息，暂不能创建快照和备份" || d["list"] == nil {
			t.Fatalf("%s 建不了时应 can_create=false 带原因、列表照常: %v", p, d)
		}
	}

	// 备份备注：渠道支持就带上去；不带请求体走老路；超长 68229
	if m := callJSON(t, r, "POST", base+"/backups", tenantID, `{"note":"  升级前  "}`); m["code"] != float64(code.Success) {
		t.Fatalf("带备注建备份: %v", m)
	}
	if m := callJSON(t, r, "POST", base+"/backups", tenantID, ""); m["code"] != float64(code.Success) {
		t.Fatalf("不带请求体建备份: %v", m)
	}
	if m := callJSON(t, r, "POST", base+"/backups", tenantID, fmt.Sprintf(`{"note":%q}`, strings.Repeat("备", 101))); m["code"] != float64(code.VMNoteTooLong) {
		t.Fatalf("备注超长应 68229: %v", m)
	}
	fuSnap.Lock()
	notes, plain := append([]string{}, fuSnap.notes...), fuSnap.plainCreate
	fuSnap.Unlock()
	if fmt.Sprint(notes) != "[升级前]" || plain != 1 {
		t.Fatalf("备注应去首尾空白带给渠道一次、无备注走 CreateBackup 一次: notes=%v plain=%d", notes, plain)
	}

	caps := data(callJSON(t, r, "GET", base+"/capabilities", tenantID, ""))
	if caps["backup_note"] != true || caps["snapshot"] != true {
		t.Fatalf("capabilities 应有 backup_note=true: %v", caps)
	}

	// 渠道报的配额写进 specs：只认 snapshot_limit / backup_limit
	si := mustInstance(t, siID)
	if err := service_instance_service.SyncHost(ctx, si); err != nil {
		t.Fatal(err)
	}
	si = mustInstance(t, siID)
	specs, _ := any(si.Specs).(map[string]any)
	if fmt.Sprint(specs["snapshot_limit"]) != "1" || fmt.Sprint(specs["backup_limit"]) != "2" || fmt.Sprint(specs["cpu"]) != "2" {
		t.Fatalf("配额应合进 specs（原有键不动）: %v", specs)
	}
	if _, has := specs["traffic_quota_gb"]; has {
		t.Fatalf("traffic_quota_gb 不在白名单，不能写（会触发流量超额管控）: %v", specs)
	}
	if _, has := specs["ip_limit"]; has {
		t.Fatalf("ip_limit 不在白名单: %v", specs)
	}
	// 快照限额 1：已经有 1 个了，再建 68227
	fuSnap.Lock()
	fuSnap.blocked = ""
	fuSnap.Unlock()
	if m := callJSON(t, r, "POST", base+"/snapshots", tenantID, `{"name":"s1","description":"x"}`); m["code"] != float64(code.VMSnapshotLimit) {
		t.Fatalf("按渠道报的额度 1，再建应 68227: %v", m)
	}
	// 配额没变时不重写 specs（不刷 updated_at）
	var before, after time.Time
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT updated_at FROM service_instances WHERE id = $1`, siID).Scan(&before)
	if err := service_instance_service.SyncHost(ctx, si); err != nil {
		t.Fatal(err)
	}
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT updated_at FROM service_instances WHERE id = $1`, siID).Scan(&after)
	if !after.Equal(before) {
		t.Fatalf("配额没变不该再写 specs: %v → %v", before, after)
	}
}

func mustInstance(t *testing.T, id int64) *entity.ServiceInstance {
	t.Helper()
	si := repo.NewServiceInstanceRepo().FindByID(context.Background(), id)
	if si == nil {
		t.Fatalf("实例 %d 不见了", id)
	}
	return si
}

// 快照说明、备份备注后端也限 100 字（去首尾空白后按字符数算），所有渠道都生效，超了 68229、不调渠道。
func TestSnapshotDescriptionAndBackupNoteLimit(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	fuSnap.Lock()
	fuSnap.blocked, fuSnap.notes, fuSnap.plainCreate, fuSnap.snaps, fuSnap.descs = "", nil, 0, nil, nil
	fuSnap.info = nil
	fuSnap.Unlock()
	tenantID, siID := pluginInstance(t, fuSnapFakeName, `{"snapshot_limit": 10, "backup_limit": 10}`)
	r := vmEngine()
	base := fmt.Sprintf("/api/v1/service-instances/%d", siID)

	long := strings.Repeat("说", 101)
	if m := callJSON(t, r, "POST", base+"/snapshots", tenantID, fmt.Sprintf(`{"name":"s1","description":%q}`, long)); m["code"] != float64(code.VMNoteTooLong) ||
		!strings.Contains(fmt.Sprint(m["message"]), "100") {
		t.Fatalf("快照说明 101 字应回 68229 带中文提示: %v", m)
	}
	if m := callJSON(t, r, "POST", base+"/backups", tenantID, fmt.Sprintf(`{"note":%q}`, long)); m["code"] != float64(code.VMNoteTooLong) {
		t.Fatalf("备份备注 101 字应回 68229: %v", m)
	}
	fuSnap.Lock()
	created := len(fuSnap.descs) + len(fuSnap.notes) + fuSnap.plainCreate
	fuSnap.Unlock()
	if created != 0 {
		t.Fatalf("超长时不该调渠道建快照 / 备份")
	}
	// 正好 100 字（首尾空白不算）：放行，交给渠道的是去了空白的
	ok100 := strings.Repeat("说", 100)
	if m := callJSON(t, r, "POST", base+"/snapshots", tenantID, fmt.Sprintf(`{"name":"s1","description":%q}`, "  "+ok100+"\n")); m["code"] != float64(code.Success) {
		t.Fatalf("100 字应放行: %v", m)
	}
	if m := callJSON(t, r, "POST", base+"/backups", tenantID, fmt.Sprintf(`{"note":%q}`, " "+ok100+" ")); m["code"] != float64(code.Success) {
		t.Fatalf("备份备注 100 字应放行: %v", m)
	}
	fuSnap.Lock()
	descs, notes := append([]string{}, fuSnap.descs...), append([]string{}, fuSnap.notes...)
	fuSnap.Unlock()
	if len(descs) != 1 || descs[0] != ok100 || len(notes) != 1 || notes[0] != ok100 {
		t.Fatalf("交给渠道的应是去了首尾空白的说明 / 备注: descs=%q notes=%q", descs, notes)
	}
	// 服务层同样卡（不经 handler 也绕不过去）
	si := mustInstance(t, siID)
	if ret := service_instance_service.CreateVMSnapshot(ctx, si, "s2", long); ret != code.VMNoteTooLong {
		t.Fatalf("服务层快照说明超长应 68229，得到 %d", ret)
	}
	if ret := service_instance_service.CreateVMBackupNote(ctx, si, long); ret != code.VMNoteTooLong {
		t.Fatalf("服务层备份备注超长应 68229，得到 %d", ret)
	}
}

const fuSnapOffName = "fusnapoff"

// fuSnapOff 声明了快照 / 备份接口、但经 FeatureGate 报关（2.6.1 老财务的样子）。
type fuSnapOff struct{ fuSnapFake }

func (*fuSnapOff) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fuSnapOffName, Type: plugin.TypeProvisioner, Title: "快照关着的渠道", Version: "0"}
}
func (*fuSnapOff) WithConfig(map[string]string) plugin.Plugin { return &fuSnapOff{} }
func (*fuSnapOff) FeatureOff(feature string) bool {
	return feature == plugin.FeatureSnapshot || feature == plugin.FeatureBackup
}

func init() { plugin.Register(&fuSnapOff{}) }

// 渠道把快照 / 备份关了：/capabilities 的 snapshot / backup / backup_note 都是 false，接口回 68226、不调渠道。
func TestSnapshotFeatureGateOff(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	fuSnap.Lock()
	fuSnap.blocked, fuSnap.notes, fuSnap.plainCreate, fuSnap.snaps, fuSnap.descs, fuSnap.info = "", nil, 0, nil, nil, nil
	fuSnap.Unlock()
	tenantID, siID := pluginInstance(t, fuSnapOffName, `{}`)
	r := vmEngine()
	base := fmt.Sprintf("/api/v1/service-instances/%d", siID)
	caps, _ := callJSON(t, r, "GET", base+"/capabilities", tenantID, "")["data"].(map[string]any)
	if caps["snapshot"] != false || caps["backup"] != false || caps["backup_note"] != false {
		t.Fatalf("关着的快照 / 备份能力应为 false: %v", caps)
	}
	for _, c := range [][3]string{{"GET", "/snapshots", ""}, {"POST", "/snapshots", `{"name":"s1"}`}, {"GET", "/backups", ""},
		{"POST", "/backups", `{"note":"x"}`}, {"POST", "/backups/restore", `{"backup_id":"b1"}`}, {"DELETE", "/snapshots/s1", ""}} {
		if m := callJSON(t, r, c[0], base+c[1], tenantID, c[2]); m["code"] != float64(code.VMFeatureUnsupported) {
			t.Fatalf("%s %s 应回 68226: %v", c[0], c[1], m)
		}
	}
	fuSnap.Lock()
	touched := len(fuSnap.descs) + len(fuSnap.notes) + fuSnap.plainCreate
	fuSnap.Unlock()
	if touched != 0 {
		t.Fatal("关着时不该调渠道")
	}
}
