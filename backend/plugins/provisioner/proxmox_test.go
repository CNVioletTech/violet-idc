package provisioner

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// pveFakeVMs 测试可设：假 PVE 的 cluster/resources 里额外出现的虚拟机
// （退订、重装删除前要核对 VMID 上的机器还是不是这个实例）。用完要清掉。
var pveFakeVMs []any

// pveOwnVM105 让 pve1/105 成为实例 SI-TEST-1 的机器（开通时按 InstanceNo 命名）。
func pveOwnVM105(t *testing.T) {
	pveFakeVMs = []any{map[string]any{"vmid": 105, "node": "pve1", "name": "SI-TEST-1", "status": "running"}}
	t.Cleanup(func() { pveFakeVMs = nil })
}

// newPVEServer 起一个最小可用的假 PVE API，记录收到的请求序列。
func newPVEServer(t *testing.T) (*httptest.Server, *[]string, *sync.Map) {
	t.Helper()
	var mu sync.Mutex
	calls := []string{}
	// forms 记录写请求的表单，key = method+path
	forms := &sync.Map{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=root@pam!smart=sec-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = r.ParseForm()
		key := r.Method + " " + r.URL.Path
		mu.Lock()
		calls = append(calls, key)
		mu.Unlock()
		forms.Store(key, r.PostForm)
		write := func(v any) {
			raw, _ := sonic.Marshal(map[string]any{"data": v})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(raw)
		}
		switch {
		case r.URL.Path == "/api2/json/cluster/nextid":
			write("105")
		case r.URL.Path == "/api2/json/cluster/resources":
			// 无同名 VM（幂等分支单独测）；含一台模板应被指标过滤
			write(append([]any{
				map[string]any{"vmid": 100, "node": "pve1", "name": "tpl-debian", "template": 1},
				map[string]any{"vmid": 101, "node": "pve1", "name": "other-vm", "status": "running",
					"cpu": 0.25, "mem": 512 * 1024 * 1024, "maxmem": 1024 * 1024 * 1024, "maxdisk": 20 * 1024 * 1024 * 1024},
			}, pveFakeVMs...))
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/100/clone":
			write("UPID:pve1:clone:1")
		// 重装销毁前会先查模板 config 确认模板真的在这个节点上
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/100/config" && r.Method == http.MethodGet:
			write(map[string]any{"template": 1, "name": "tpl-debian"})
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/pve1/tasks/"):
			write(map[string]any{"status": "stopped", "exitstatus": "OK"})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/config" && r.Method == http.MethodGet:
			write(map[string]any{"scsi0": "local-lvm:vm-105-disk-0,size=20G",
				"net0":      "virtio=AA:BB:CC:DD:EE:FF,bridge=vmbr0,rate=2.50",
				"ipconfig0": "ip=203.0.113.10/24,gw=203.0.113.1",
				"ide2":      "local:iso/debian-12.iso,media=cdrom"})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/config" && r.Method == http.MethodPost:
			write(nil)
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/resize":
			write(nil)
		case strings.HasSuffix(r.URL.Path, "/status/start"), strings.HasSuffix(r.URL.Path, "/status/stop"),
			strings.HasSuffix(r.URL.Path, "/status/shutdown"), strings.HasSuffix(r.URL.Path, "/status/reboot"):
			write("UPID:pve1:power:1")
		case strings.HasSuffix(r.URL.Path, "/status/current"):
			write(map[string]any{"status": "running", "cpu": 0.5,
				"mem": 2 * 1024 * 1024 * 1024, "maxmem": 4 * 1024 * 1024 * 1024, "uptime": 3600})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105" && r.Method == http.MethodDelete:
			write("UPID:pve1:destroy:1")
		case r.URL.Path == "/api2/json/nodes/pve2/qemu/105" && r.Method == http.MethodDelete:
			write("UPID:pve2:destroy:1")
		case r.URL.Path == "/api2/json/nodes":
			write([]any{map[string]any{"node": "pve1"}, map[string]any{"node": "pve2"}})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu":
			write([]any{
				map[string]any{"vmid": 100, "name": "tpl-debian", "template": 1},
				map[string]any{"vmid": 101, "name": "other-vm"},
			})
		case r.URL.Path == "/api2/json/nodes/pve1/storage":
			write([]any{
				map[string]any{"storage": "local-lvm", "content": "images,rootdir", "active": 1},
				map[string]any{"storage": "backup-nfs", "content": "backup", "active": 1},
			})
		case r.URL.Path == "/api2/json/nodes/pve1/network":
			write([]any{map[string]any{"iface": "vmbr0", "type": "bridge"}})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/snapshot" && r.Method == http.MethodGet:
			write([]any{
				map[string]any{"name": "snap1", "description": "before upgrade", "snaptime": 1786900000},
				map[string]any{"name": "current", "description": "You are here!"},
			})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/snapshot" && r.Method == http.MethodPost:
			write("UPID:pve1:snap:1")
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/pve1/qemu/105/snapshot/"):
			write("UPID:pve1:snapop:1") // delete / rollback
		case r.URL.Path == "/api2/json/nodes/pve1/storage/local/content" && r.URL.Query().Get("content") == "iso":
			write([]any{
				map[string]any{"volid": "local:iso/debian-12.iso", "size": 1024 * 1024 * 700},
				map[string]any{"volid": "local:iso/alpine.iso", "size": 1024 * 1024 * 60},
			})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/rrddata":
			write([]any{
				map[string]any{"time": 1786900000, "cpu": 0.25, "mem": 512 * 1024 * 1024,
					"maxmem": 1024 * 1024 * 1024, "netin": 1000.0, "netout": 2000.0,
					"diskread": 10.0, "diskwrite": 20.0},
				map[string]any{"time": 1786900060, "cpu": 0.5, "mem": 600 * 1024 * 1024,
					"maxmem": 1024 * 1024 * 1024},
				map[string]any{"cpu": 0.1}, // 没有 time 的点应被丢掉
			})
		case r.URL.Path == "/api2/json/nodes/pve1/storage/local/content":
			write([]any{map[string]any{
				"volid": "local:backup/vzdump-qemu-105-2026_08_17.vma.zst",
				"size":  1024 * 1024 * 512, "ctime": 1786910000, "notes": "auto"}})
		case r.URL.Path == "/api2/json/nodes/pve1/vzdump":
			write("UPID:pve1:vzdump:1")
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/pve1/storage/local/content/") && r.Method == http.MethodDelete:
			write(nil)
		case r.URL.Path == "/api2/json/nodes/pve1/qemu" && r.Method == http.MethodPost:
			write("UPID:pve1:qmrestore:1") // 备份恢复
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/firewall/rules" && r.Method == http.MethodGet:
			write([]any{map[string]any{"pos": 0, "enable": 1, "type": "in",
				"action": "ACCEPT", "proto": "tcp", "dport": "22", "comment": "ssh"}})
		case r.URL.Path == "/api2/json/nodes/pve1/qemu/105/firewall/rules" && r.Method == http.MethodPost:
			write(nil)
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/pve1/qemu/105/firewall/rules/") && r.Method == http.MethodDelete:
			write(nil)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"data":null}`))
		}
	}))
	return srv, &calls, forms
}

func newTestProxmox(baseURL string) *proxmoxPlugin {
	return &proxmoxPlugin{cfgOverride: map[string]string{
		"api_url":      baseURL,
		"token_id":     "root@pam!smart",
		"token_secret": "sec-123",
	}}
}

func TestProxmoxProvision(t *testing.T) {
	srv, calls, forms := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	res, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "SI-TEST-1",
		Specs:      map[string]any{"cpu": 2, "memory_gb": 4, "disk_gb": 40},
		Extra:      map[string]any{"node": "pve1", "template": "100", "storage": "local-lvm", "bridge": "vmbr0"},
	})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if res.ExternalID != "pve1/105" {
		t.Fatalf("ExternalID = %q, want pve1/105", res.ExternalID)
	}
	if res.AccessInfo["ci_password"] == "" {
		t.Fatalf("缺少初始密码")
	}
	// 配置请求应换算 内存 GB→MB
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config"); ok {
		v := f.(interface{ Get(string) string })
		if v.Get("cores") != "2" || v.Get("memory") != "4096" {
			t.Fatalf("config 参数错误: cores=%s memory=%s", v.Get("cores"), v.Get("memory"))
		}
	} else {
		t.Fatalf("未调用 config")
	}
	// 40G > 模板 20G，应触发扩容
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "PUT /api2/json/nodes/pve1/qemu/105/resize") {
		t.Fatalf("未触发磁盘扩容:\n%s", joined)
	}
	if !strings.Contains(joined, "POST /api2/json/nodes/pve1/qemu/105/status/start") {
		t.Fatalf("未开机:\n%s", joined)
	}
}

// 同名 VM 已存在且已开机（上一次开通多半已经做完、只是结果没拿回来）：不再克隆，也不关机重做，初始密码拿不回来，转待人工
// （2.6.3.1 R3-2；关着机、克隆到一半的接着改配置再开机，见 provision_resume_test.go）。
func TestProxmoxProvisionIdempotent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api2/json/cluster/resources" {
			raw, _ := sonic.Marshal(map[string]any{"data": []any{
				map[string]any{"vmid": 205, "node": "pve2", "name": "SI-DUP-1", "status": "running"},
			}})
			_, _ = w.Write(raw)
			return
		}
		t.Errorf("已开机的同名 VM 不应再调 %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	_, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "SI-DUP-1",
		Specs:      map[string]any{"cpu": 1, "memory_gb": 1},
		Extra:      map[string]any{"node": "pve2", "template": "100"},
	})
	if !errors.Is(err, plugin.ErrNeedsManual) || !strings.Contains(err.Error(), "pve2/205") {
		t.Fatalf("已开机的同名 VM 应转待人工并写明是哪台，得到 %v", err)
	}
}

func TestProxmoxLifecycleAndStatus(t *testing.T) {
	pveOwnVM105(t)
	srv, calls, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105", InstanceNo: "SI-TEST-1"}

	if err := p.Suspend(context.Background(), ref, "due"); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if err := p.Unsuspend(context.Background(), ref); err != nil {
		t.Fatalf("Unsuspend: %v", err)
	}
	if err := p.Terminate(context.Background(), ref, "expired"); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "DELETE /api2/json/nodes/pve1/qemu/105") {
		t.Fatalf("Terminate 未删除 VM:\n%s", joined)
	}

	st, err := p.QueryStatus(context.Background(), ref)
	if err != nil {
		t.Fatalf("QueryStatus: %v", err)
	}
	if st.Status != "running" || st.Metrics["cpu_usage"] != 50.0 || st.Metrics["memory_usage"] != 50.0 {
		t.Fatalf("状态解析错误: %+v", st)
	}

	// 非法 external_id
	if _, err := p.QueryStatus(context.Background(), plugin.ResourceRef{ExternalID: "105"}); err == nil {
		t.Fatalf("非法 external_id 应报错")
	}
}

func TestProxmoxChangePlanNoShrink(t *testing.T) {
	srv, calls, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}

	// disk 10G < 当前 20G：不应触发 resize
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"cpu": 4, "memory_gb": 8, "disk_gb": 10}); err != nil {
		t.Fatalf("ChangePlan: %v", err)
	}
	joined := strings.Join(*calls, "\n")
	if strings.Contains(joined, "resize") {
		t.Fatalf("缩容不应触发 resize:\n%s", joined)
	}
	// disk 80G > 20G：应触发
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"disk_gb": 80}); err != nil {
		t.Fatalf("ChangePlan(扩容): %v", err)
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "resize") {
		t.Fatalf("扩容未触发 resize")
	}
}

func TestProxmoxBatchMetricsAndOptions(t *testing.T) {
	srv, _, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	ms, err := p.BatchMetrics(context.Background())
	if err != nil {
		t.Fatalf("BatchMetrics: %v", err)
	}
	// 模板行被过滤，只剩 1 台
	if len(ms) != 1 || ms[0].ExternalID != "pve1/101" || ms[0].CPUUsage != 25.0 || ms[0].MemUsage != 50.0 {
		t.Fatalf("指标解析错误: %+v", ms)
	}

	nodes, err := p.Options(context.Background(), "node", nil)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("node 选项: %v %+v", err, nodes)
	}
	tpls, err := p.Options(context.Background(), "template", map[string]string{"node": "pve1"})
	if err != nil || len(tpls) != 1 || tpls[0].Value != "100" {
		t.Fatalf("template 选项应只含模板: %v %+v", err, tpls)
	}
	stor, err := p.Options(context.Background(), "storage", map[string]string{"node": "pve1"})
	if err != nil || len(stor) != 1 || stor[0].Value != "local-lvm" {
		t.Fatalf("storage 选项应过滤非 images: %v %+v", err, stor)
	}
	br, err := p.Options(context.Background(), "bridge", map[string]string{"node": "pve1"})
	if err != nil || len(br) != 1 || br[0].Value != "vmbr0" {
		t.Fatalf("bridge 选项: %v %+v", err, br)
	}
}

func TestProxmoxPowerAndNetRate(t *testing.T) {
	srv, calls, forms := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}

	// 电源三动作：stop 应映射为 shutdown（软关机）
	if err := p.Power(context.Background(), ref, plugin.PowerStart); err != nil {
		t.Fatalf("Power start: %v", err)
	}
	if err := p.Power(context.Background(), ref, plugin.PowerStop); err != nil {
		t.Fatalf("Power stop: %v", err)
	}
	if err := p.Power(context.Background(), ref, plugin.PowerReboot); err != nil {
		t.Fatalf("Power reboot: %v", err)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{"/status/start", "/status/shutdown", "/status/reboot"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少电源调用 %s:\n%s", want, joined)
		}
	}
	if err := p.Power(context.Background(), ref, "nuke"); err == nil {
		t.Fatalf("非法动作应报错")
	}

	// 限速：10 Mbps → rate=1.25 MB/s，保留 model/bridge，替换旧 rate
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"net_rate_mbps": "10"}); err != nil {
		t.Fatalf("ChangePlan(net rate): %v", err)
	}
	f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config")
	if !ok {
		t.Fatalf("未调用 config")
	}
	net0 := f.(interface{ Get(string) string }).Get("net0")
	if !strings.Contains(net0, "bridge=vmbr0") || !strings.Contains(net0, "rate=1.25") || strings.Contains(net0, "2.50") {
		t.Fatalf("net0 限速错误: %s", net0)
	}

	// 解除限速：rate 段应被移除
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"net_rate_mbps": "0"}); err != nil {
		t.Fatalf("ChangePlan(clear rate): %v", err)
	}
	f, _ = forms.Load("POST /api2/json/nodes/pve1/qemu/105/config")
	net0 = f.(interface{ Get(string) string }).Get("net0")
	if strings.Contains(net0, "rate=") {
		t.Fatalf("解除限速后不应有 rate: %s", net0)
	}
}

func TestProxmoxSnapshotBackupFirewall(t *testing.T) {
	srv, calls, forms := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}
	ctx := context.Background()

	// 快照:列表过滤 current 伪节点
	snaps, err := p.ListSnapshots(ctx, ref)
	if err != nil || len(snaps) != 1 || snaps[0].Name != "snap1" || snaps[0].CreatedAt != 1786900000 {
		t.Fatalf("ListSnapshots: %v %+v", err, snaps)
	}
	if err := p.CreateSnapshot(ctx, ref, "snap2", "test"); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/snapshot"); ok {
		v := f.(interface{ Get(string) string })
		if v.Get("snapname") != "snap2" || v.Get("description") != "test" {
			t.Fatalf("快照参数错误: %s %s", v.Get("snapname"), v.Get("description"))
		}
	}
	if err := p.RollbackSnapshot(ctx, ref, "snap1"); err != nil {
		t.Fatalf("RollbackSnapshot: %v", err)
	}
	if err := p.DeleteSnapshot(ctx, ref, "snap1"); err != nil {
		t.Fatalf("DeleteSnapshot: %v", err)
	}

	// 备份:列表/创建(vzdump 参数)/恢复(qmrestore)/删除
	bks, err := p.ListBackups(ctx, ref)
	if err != nil || len(bks) != 1 || bks[0].SizeBytes != 512*1024*1024 {
		t.Fatalf("ListBackups: %v %+v", err, bks)
	}
	if err := p.CreateBackup(ctx, ref); err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/vzdump"); ok {
		v := f.(interface{ Get(string) string })
		if v.Get("vmid") != "105" || v.Get("mode") != "snapshot" || v.Get("storage") != "local" {
			t.Fatalf("vzdump 参数错误")
		}
	}
	if err := p.RestoreBackup(ctx, ref, bks[0].ID); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu"); ok {
		v := f.(interface{ Get(string) string })
		if v.Get("archive") != bks[0].ID || v.Get("force") != "1" {
			t.Fatalf("恢复参数错误: %s", v.Get("archive"))
		}
	}
	if err := p.DeleteBackup(ctx, ref, bks[0].ID); err != nil {
		t.Fatalf("DeleteBackup: %v", err)
	}

	// 防火墙:列表/加规则(参数)/删规则
	rules, err := p.ListFirewallRules(ctx, ref)
	if err != nil || len(rules) != 1 || rules[0].DPort != "22" || !rules[0].Enable {
		t.Fatalf("ListFirewallRules: %v %+v", err, rules)
	}
	if err := p.AddFirewallRule(ctx, ref, plugin.FirewallRule{
		Type: "in", Action: "DROP", Proto: "tcp", DPort: "3389", Enable: true, Comment: "block rdp",
	}); err != nil {
		t.Fatalf("AddFirewallRule: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/firewall/rules"); ok {
		v := f.(interface{ Get(string) string })
		if v.Get("action") != "DROP" || v.Get("dport") != "3389" || v.Get("enable") != "1" {
			t.Fatalf("防火墙参数错误")
		}
	}
	if err := p.DeleteFirewallRule(ctx, ref, 0); err != nil {
		t.Fatalf("DeleteFirewallRule: %v", err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "DELETE /api2/json/nodes/pve1/qemu/105/firewall/rules/0") {
		t.Fatalf("未调删除规则:\n%s", joined)
	}
}

// ==================== 第三批能力：监控曲线/重装/ISO/附加 IP ====================

func TestProxmoxMetricsHistory(t *testing.T) {
	srv, _, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	pts, err := p.MetricsHistory(context.Background(),
		plugin.ResourceRef{ExternalID: "pve1/105"}, plugin.TimeframeDay)
	if err != nil {
		t.Fatalf("MetricsHistory: %v", err)
	}
	// 三个采样点里那个没有 time 的应被丢掉
	if len(pts) != 2 {
		t.Fatalf("采样点数 = %d, want 2 (%+v)", len(pts), pts)
	}
	// PVE 的 cpu 是 0-1 比例，出口应换算成百分比
	if pts[0].CPU != 25 {
		t.Errorf("CPU = %v, want 25", pts[0].CPU)
	}
	if pts[0].NetIn != 1000 || pts[0].MemTotal != 1024*1024*1024 {
		t.Errorf("采样点透传错误: %+v", pts[0])
	}
}

func TestProxmoxMetricsHistoryBadTimeframe(t *testing.T) {
	srv, calls, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	// 非法窗口不该直接打给 PVE（PVE 会 400），应回落到 hour
	if _, err := p.MetricsHistory(context.Background(),
		plugin.ResourceRef{ExternalID: "pve1/105"}, "'; DROP--"); err != nil {
		t.Fatalf("MetricsHistory: %v", err)
	}
	if len(*calls) == 0 {
		t.Fatal("没有发出请求")
	}
}

func TestProxmoxListOSImages(t *testing.T) {
	srv, _, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	imgs, err := p.ListOSImages(context.Background())
	if err != nil {
		t.Fatalf("ListOSImages: %v", err)
	}
	// 集群资源里只有 vmid=100 是 template=1
	if len(imgs) != 1 || imgs[0].ID != "100" || imgs[0].Name != "tpl-debian" {
		t.Fatalf("镜像列表 = %+v", imgs)
	}
}

func TestProxmoxReinstall(t *testing.T) {
	pveOwnVM105(t)
	srv, calls, forms := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	res, err := p.Reinstall(context.Background(),
		plugin.ResourceRef{InstanceNo: "SI-TEST-1", ExternalID: "pve1/105"}, "100",
		plugin.ProvisionRequest{
			InstanceNo: "SI-TEST-1",
			Specs:      map[string]any{"cpu": 4, "memory_gb": 8, "disk_gb": 40},
			Extra:      map[string]any{"node": "pve1", "storage": "local-lvm"},
		})
	if err != nil {
		t.Fatalf("Reinstall: %v", err)
	}
	// vmid 不变，外部标识才不会和库里的对不上
	if res.ExternalID != "pve1/105" {
		t.Errorf("ExternalID = %q, want pve1/105", res.ExternalID)
	}
	if res.AccessInfo["ci_password"] == "" || res.AccessInfo["ci_password"] == nil {
		t.Error("重装应返回新的初始密码")
	}
	seq := strings.Join(*calls, " | ")
	for _, want := range []string{
		"POST /api2/json/nodes/pve1/qemu/105/status/stop",
		"DELETE /api2/json/nodes/pve1/qemu/105",
		"POST /api2/json/nodes/pve1/qemu/100/clone",
		"POST /api2/json/nodes/pve1/qemu/105/status/start",
	} {
		if !strings.Contains(seq, want) {
			t.Errorf("缺少调用 %s，实际: %s", want, seq)
		}
	}
	// 克隆必须复用原 vmid，否则等于换了台机器
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/100/clone"); ok {
		if got := f.(url.Values).Get("newid"); got != "105" {
			t.Errorf("clone newid = %q, want 105", got)
		}
	} else {
		t.Error("没有记录 clone 表单")
	}
	// 规格按传入的重新写回
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config"); ok {
		v := f.(url.Values)
		if v.Get("cores") != "4" || v.Get("memory") != "8192" {
			t.Errorf("重装后规格 = cores %q memory %q, want 4/8192", v.Get("cores"), v.Get("memory"))
		}
	}
}

func TestProxmoxReinstallRejectsSelfTemplate(t *testing.T) {
	srv, _, _ := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)

	// 用自己当模板会在销毁后无源可克隆，必须在动手之前就拒绝
	if _, err := p.Reinstall(context.Background(),
		plugin.ResourceRef{ExternalID: "pve1/105"}, "105", plugin.ProvisionRequest{}); err == nil {
		t.Fatal("目标模板等于实例自身时应报错")
	}
}

func TestProxmoxISOLifecycle(t *testing.T) {
	srv, _, forms := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}

	isos, err := p.ListISOs(context.Background())
	if err != nil {
		t.Fatalf("ListISOs: %v", err)
	}
	if len(isos) != 2 || isos[0].ID != "local:iso/debian-12.iso" || isos[0].Name != "debian-12.iso" {
		t.Fatalf("ISO 列表 = %+v", isos)
	}

	cur, err := p.CurrentISO(context.Background(), ref)
	if err != nil {
		t.Fatalf("CurrentISO: %v", err)
	}
	// 配置里是 "local:iso/debian-12.iso,media=cdrom"，media 段要剥掉
	if cur != "local:iso/debian-12.iso" {
		t.Errorf("CurrentISO = %q", cur)
	}

	if err := p.AttachISO(context.Background(), ref, "local:iso/alpine.iso"); err != nil {
		t.Fatalf("AttachISO: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config"); ok {
		if got := f.(url.Values).Get("ide2"); got != "local:iso/alpine.iso,media=cdrom" {
			t.Errorf("ide2 = %q", got)
		}
	}
	if err := p.DetachISO(context.Background(), ref); err != nil {
		t.Fatalf("DetachISO: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config"); ok {
		if got := f.(url.Values).Get("ide2"); got != "none,media=cdrom" {
			t.Errorf("卸载后 ide2 = %q, want none,media=cdrom", got)
		}
	}
	if err := p.AttachISO(context.Background(), ref, "local:iso/x.iso,media=cdrom,extra=1"); err == nil {
		t.Error("含逗号的 ISO 标识应被拒绝（会串改其它配置项）")
	}
}

func TestProxmoxIPLifecycle(t *testing.T) {
	srv, _, forms := newPVEServer(t)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}

	ips, err := p.ListIPs(context.Background(), ref)
	if err != nil {
		t.Fatalf("ListIPs: %v", err)
	}
	if len(ips) != 1 || ips[0].IP != "203.0.113.10" || !ips[0].Primary {
		t.Fatalf("IP 列表 = %+v", ips)
	}
	if ips[0].Prefix != 24 || ips[0].Gateway != "203.0.113.1" || ips[0].MAC != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("主 IP 解析不全: %+v", ips[0])
	}

	// 附加 IP 落到第一个空闲槽位 ipconfig1，并补一块跟随 net0 网桥的网卡
	if err := p.AttachIP(context.Background(), ref,
		plugin.IPAddress{IP: "203.0.113.11", Gateway: "203.0.113.1", Prefix: 24}); err != nil {
		t.Fatalf("AttachIP: %v", err)
	}
	if f, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config"); ok {
		v := f.(url.Values)
		if v.Get("ipconfig1") != "ip=203.0.113.11/24,gw=203.0.113.1" {
			t.Errorf("ipconfig1 = %q", v.Get("ipconfig1"))
		}
		if v.Get("net1") != "virtio,bridge=vmbr0" {
			t.Errorf("net1 = %q, want virtio,bridge=vmbr0", v.Get("net1"))
		}
	}

	// 主 IP 不能解绑
	if err := p.DetachIP(context.Background(), ref, "203.0.113.10"); err == nil {
		t.Error("主 IP 解绑应被拒绝")
	}
	// 不存在的 IP 要报错而不是静默成功
	if err := p.DetachIP(context.Background(), ref, "198.51.100.7"); err == nil {
		t.Error("解绑不存在的 IP 应报错")
	}
}

// 退订删除前核对 VMID 上的机器还是不是这个实例（复查 M1）：PVE 会把删掉的 VMID 给下一台新机器，
// 名字对不上就拒绝删除；整个集群都没有这个 VMID 视为已删除（成功）；迁移到别的节点照样能删。
func TestProxmoxTerminateChecksOwner(t *testing.T) {
	ref := plugin.ResourceRef{ExternalID: "pve1/105", InstanceNo: "SI-TEST-1"}
	deleted := func(calls *[]string) bool {
		for _, c := range *calls {
			if strings.HasPrefix(c, "DELETE ") {
				return true
			}
		}
		return false
	}

	// 1. VMID 已被另一个客户的新机器复用：拒绝，不停机也不删
	pveFakeVMs = []any{map[string]any{"vmid": 105, "node": "pve1", "name": "INS-OTHER-CUSTOMER"}}
	srv, calls, _ := newPVEServer(t)
	err := newTestProxmox(srv.URL).Terminate(context.Background(), ref, "x")
	srv.Close()
	if err == nil || !strings.Contains(err.Error(), "拒绝删除") {
		t.Fatalf("名字对不上应拒绝删除: %v", err)
	}
	if deleted(calls) || strings.Contains(strings.Join(*calls, "\n"), "/status/stop") {
		t.Fatalf("名字对不上时不应停机、删除: %v", *calls)
	}

	// 2. 整个集群都没有这个 VMID（已手工删掉）：按成功处理，不发删除
	pveFakeVMs = nil
	srv, calls, _ = newPVEServer(t)
	err = newTestProxmox(srv.URL).Terminate(context.Background(), ref, "x")
	srv.Close()
	if err != nil || deleted(calls) {
		t.Fatalf("VMID 已不存在应按成功处理且不发删除: err=%v calls=%v", err, *calls)
	}

	// 3. 是本实例，但已迁移到 pve2：在 pve2 上删
	pveFakeVMs = []any{map[string]any{"vmid": 105, "node": "pve2", "name": "SI-TEST-1"}}
	srv, calls, _ = newPVEServer(t)
	err = newTestProxmox(srv.URL).Terminate(context.Background(), ref, "x")
	srv.Close()
	if err != nil || !strings.Contains(strings.Join(*calls, "\n"), "DELETE /api2/json/nodes/pve2/qemu/105") {
		t.Fatalf("迁移到 pve2 的本实例应在 pve2 上删除: err=%v calls=%v", err, *calls)
	}

	// 4. 模板也不删
	pveFakeVMs = []any{map[string]any{"vmid": 105, "node": "pve1", "name": "SI-TEST-1", "template": 1}}
	srv, calls, _ = newPVEServer(t)
	err = newTestProxmox(srv.URL).Terminate(context.Background(), ref, "x")
	srv.Close()
	pveFakeVMs = nil
	if err == nil || deleted(calls) {
		t.Fatalf("VMID 上是模板时应拒绝删除: err=%v calls=%v", err, *calls)
	}
}

// 重装同样先核对：VMID 上已经是别人的机器时不停机、不销毁。
func TestProxmoxReinstallChecksOwner(t *testing.T) {
	pveFakeVMs = []any{map[string]any{"vmid": 105, "node": "pve1", "name": "INS-OTHER-CUSTOMER"}}
	t.Cleanup(func() { pveFakeVMs = nil })
	srv, calls, _ := newPVEServer(t)
	defer srv.Close()
	_, err := newTestProxmox(srv.URL).Reinstall(context.Background(),
		plugin.ResourceRef{InstanceNo: "SI-TEST-1", ExternalID: "pve1/105"}, "100",
		plugin.ProvisionRequest{InstanceNo: "SI-TEST-1", Specs: map[string]any{"cpu": 2, "memory_gb": 2}})
	if err == nil || !strings.Contains(err.Error(), "已取消重装") {
		t.Fatalf("VMID 上是别人的机器时应取消重装: %v", err)
	}
	for _, c := range *calls {
		if strings.HasPrefix(c, "DELETE ") || strings.HasSuffix(c, "/status/stop") {
			t.Fatalf("取消重装前不应停机、销毁: %v", *calls)
		}
	}
}

// 规格不全时重装：先报错，不停机、不销毁，原机器照常。
func TestProxmoxReinstallChecksSpecsFirst(t *testing.T) {
	pveOwnVM105(t)
	srv, calls, _ := newPVEServer(t)
	defer srv.Close()
	_, err := newTestProxmox(srv.URL).Reinstall(context.Background(),
		plugin.ResourceRef{InstanceNo: "SI-TEST-1", ExternalID: "pve1/105"}, "100",
		plugin.ProvisionRequest{InstanceNo: "SI-TEST-1", Specs: map[string]any{}, Extra: map[string]any{"node": "pve1", "template": "100"}})
	if err == nil {
		t.Fatal("规格不全应报错")
	}
	t.Logf("报错：%v", err)
	for _, c := range *calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("规格不全时不该动机器，却发了：%s", c)
		}
	}
	if !errors.Is(err, plugin.ErrReinstallNotStarted) {
		t.Errorf("应说明没有动过机器（ErrReinstallNotStarted），得到：%v", err)
	}
}

// 模板在这个节点上不在：不能动机器，还要说明没动过，平台才会把实例恢复成运行中。
// 对照：模板在、但这个 VMID 已经不是本实例的机器，不带这个标记——那台机器确实不在了，要人去核对。
func TestProxmoxReinstallMissingTemplateLeavesMachine(t *testing.T) {
	reinstall := func(t *testing.T, template string) error {
		srv, calls, _ := newPVEServer(t)
		defer srv.Close()
		_, err := newTestProxmox(srv.URL).Reinstall(context.Background(),
			plugin.ResourceRef{InstanceNo: "SI-TEST-1", ExternalID: "pve1/105"}, template,
			plugin.ProvisionRequest{InstanceNo: "SI-TEST-1", Specs: map[string]any{"cpu": "2", "memory_gb": "4"}, Extra: map[string]any{"node": "pve1", "template": template}})
		if err == nil {
			t.Fatal("应报错")
		}
		for _, c := range *calls {
			if !strings.HasPrefix(c, "GET ") {
				t.Errorf("不该动机器，却发了：%s", c)
			}
		}
		return err
	}
	t.Run("模板不在", func(t *testing.T) {
		pveOwnVM105(t)
		err := reinstall(t, "999")
		if !errors.Is(err, plugin.ErrReinstallNotStarted) || !strings.Contains(err.Error(), "999") {
			t.Errorf("应说明没有动过机器、是哪个模板，得到：%v", err)
		}
	})
	t.Run("机器已经不是它的", func(t *testing.T) {
		if err := reinstall(t, "100"); errors.Is(err, plugin.ErrReinstallNotStarted) {
			t.Errorf("机器不在了，不该标成「原机器没有改动」：%v", err)
		}
	})
}
