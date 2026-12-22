package provisioner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/conformance"
)

// fakePVC 按 pve-cloud master 的 handler 契约模拟：校验 X-API-Key，统一信封 {code,message,data}，
// 开通/详情/任务/生命周期有状态，其余接口按 resp 表回。
type fakePVC struct {
	t         *testing.T
	mu        sync.Mutex
	calls     []string
	body      map[string][]map[string]any // key → 每次请求体
	headers   map[string][]http.Header
	resp      map[string]any // "METHOD /path[?query]" → data（或 pvFakeErr）
	instances map[string]map[string]any
	tasks     map[string]map[string]any
	seq       int
	userID    string
	// hidePassword 列表、详情不回 password（上游不一定回明文，R3-2）；改密（reset-password）照样改机器上的密码
	hidePassword bool
}

type pvFakeErr struct {
	status int
	msg    string
}

func newFakePVC(t *testing.T, cfg map[string]string, resp map[string]any) (*fakePVC, *pvecloudPlugin) {
	f := &fakePVC{t: t, resp: resp, body: map[string][]map[string]any{}, headers: map[string][]http.Header{},
		instances: map[string]map[string]any{}, tasks: map[string]map[string]any{}, userID: "u-1"}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	base := map[string]string{"base_url": srv.URL, "api_key": "pvk_test", "per_customer": "false", "default_user_id": "u-1"}
	for k, v := range cfg {
		base[k] = v
	}
	p := (&pvecloudPlugin{}).WithConfig(base).(*pvecloudPlugin)
	return f, p
}

func (f *fakePVC) write(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if e, ok := data.(pvFakeErr); ok {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": e.status, "message": e.msg})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": data})
}

func (f *fakePVC) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	if r.Header.Get("X-API-Key") != "pvk_test" {
		f.write(w, 401, pvFakeErr{401, "invalid api key"})
		return
	}
	key := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		key += "?" + r.URL.RawQuery
	}
	var b map[string]any
	_ = json.Unmarshal(raw, &b)
	f.mu.Lock()
	f.calls = append(f.calls, key)
	f.body[key] = append(f.body[key], b)
	f.headers[key] = append(f.headers[key], r.Header.Clone())
	resp, has := f.resp[key]
	hide := f.hidePassword
	f.mu.Unlock()
	view := func(it map[string]any) map[string]any {
		if !hide {
			return it
		}
		out := map[string]any{}
		for k, v := range it {
			if k != "password" {
				out[k] = v
			}
		}
		return out
	}
	if has {
		if e, ok := resp.(pvFakeErr); ok {
			f.write(w, e.status, e)
			return
		}
		f.write(w, 200, resp)
		return
	}
	path := r.URL.Path
	switch {
	case r.Method == "POST" && path == "/api/v1/instances":
		if anyToStr(b["userId"]) == "" {
			f.write(w, 400, pvFakeErr{400, "必须指定实例归属"})
			return
		}
		f.mu.Lock()
		f.seq++
		id := fmt.Sprintf("inst-%d", f.seq)
		task := fmt.Sprintf("task-%d", f.seq)
		f.instances[id] = map[string]any{
			"id": id, "name": b["name"], "type": b["type"], "status": "running", "cpu": b["cpu"], "memory": b["memory"],
			"disk": b["disk"], "publicIp": "203.0.113.10", "privateIp": "10.0.0.5", "node": "node-1", "nodeName": "pve1",
			"osTemplate": b["osTemplate"], "vpcId": "vpc-1", "networkType": b["networkType"], "password": b["password"],
			"tenantId": "t-" + anyToStr(b["userId"]), "pveVmId": 100 + f.seq, "publicIps": []string{"203.0.113.10", "203.0.113.11"},
		}
		f.tasks[task] = map[string]any{"id": task, "type": "create_instance", "status": "success", "progress": 100}
		f.mu.Unlock()
		f.write(w, 201, map[string]any{"instanceId": id, "taskId": task})
		return
	case r.Method == "GET" && strings.HasPrefix(path, "/api/v1/users/") && strings.HasSuffix(path, "/instances"):
		f.mu.Lock()
		var list []map[string]any
		for _, it := range f.instances {
			list = append(list, view(it))
		}
		f.mu.Unlock()
		if list == nil {
			list = []map[string]any{}
		}
		f.write(w, 200, list)
		return
	case r.Method == "GET" && path == "/api/v1/instances":
		f.mu.Lock()
		var list []map[string]any
		for _, it := range f.instances {
			list = append(list, view(it))
		}
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "success", "data": list,
			"pagination": map[string]any{"page": 1, "pageSize": 100, "total": len(list)}})
		return
	case r.Method == "GET" && strings.HasPrefix(path, "/api/v1/instances/") && strings.Count(path, "/") == 4:
		id := strings.TrimPrefix(path, "/api/v1/instances/")
		f.mu.Lock()
		it, ok := f.instances[id]
		f.mu.Unlock()
		if !ok {
			f.write(w, 404, pvFakeErr{404, "instance not found"})
			return
		}
		f.write(w, 200, view(it))
		return
	case r.Method == "POST" && strings.HasPrefix(path, "/api/v1/instances/") && strings.HasSuffix(path, "/reset-password"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/instances/"), "/reset-password")
		f.mu.Lock()
		it, ok := f.instances[id]
		creating := ok && it["status"] == "creating"
		var task string
		if ok && !creating {
			f.seq++
			task = fmt.Sprintf("task-%d", f.seq)
			it["password"] = b["password"]
			f.tasks[task] = map[string]any{"id": task, "type": "reset_password", "status": "success", "progress": 100}
		}
		f.mu.Unlock()
		switch {
		case !ok:
			f.write(w, 404, pvFakeErr{404, "instance not found"})
		case creating:
			f.write(w, 409, pvFakeErr{409, "实例有任务在执行"})
		default:
			f.write(w, 200, map[string]any{"taskId": task})
		}
		return
	case r.Method == "GET" && strings.HasPrefix(path, "/api/v1/tasks/"):
		id := strings.TrimPrefix(path, "/api/v1/tasks/")
		f.mu.Lock()
		it, ok := f.tasks[id]
		f.mu.Unlock()
		if !ok {
			f.write(w, 404, pvFakeErr{404, "task not found"})
			return
		}
		f.write(w, 200, it)
		return
	case r.Method == "POST" && strings.HasPrefix(path, "/api/v1/integration/instances/"):
		rest := strings.TrimPrefix(path, "/api/v1/integration/instances/")
		parts := strings.SplitN(rest, "/", 2)
		f.mu.Lock()
		it, ok := f.instances[parts[0]]
		if ok && len(parts) == 2 {
			switch parts[1] {
			case "suspend":
				it["suspendedAt"] = "2026-09-13T10:00:00Z"
			case "unsuspend":
				delete(it, "suspendedAt")
			case "terminate":
				it["terminatedAt"] = "2026-09-13T10:00:00Z"
				it["purgeAfter"] = "2026-09-20T10:00:00Z"
			case "restore":
				delete(it, "terminatedAt")
			}
		}
		f.mu.Unlock()
		if !ok {
			f.write(w, 400, pvFakeErr{400, "instance not found"})
			return
		}
		state := "active"
		if _, has := it["terminatedAt"]; has {
			state = "terminated"
		} else if _, has := it["suspendedAt"]; has {
			state = "suspended"
		}
		f.write(w, 200, map[string]any{"billingState": state})
		return
	case r.Method == "GET" && path == "/api/v1/users/by-external":
		f.write(w, 404, pvFakeErr{404, "未找到对应用户"})
		return
	}
	f.write(w, 200, map[string]any{})
}

func (f *fakePVC) has(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

func (f *fakePVC) count(call string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == call {
			n++
		}
	}
	return n
}

func (f *fakePVC) lastBody(call string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	bs := f.body[call]
	if len(bs) == 0 {
		return nil
	}
	return bs[len(bs)-1]
}

func (f *fakePVC) lastHeader(call string) http.Header {
	f.mu.Lock()
	defer f.mu.Unlock()
	hs := f.headers[call]
	if len(hs) == 0 {
		return nil
	}
	return hs[len(hs)-1]
}

var pvImages = []map[string]any{
	{"id": "img-deb", "name": "Debian 12", "type": "template", "osType": "linux", "osFamily": "debian"},
	{"id": "img-win", "name": "Windows Server 2022", "type": "template", "osType": "windows", "osFamily": "windows"},
}

func pvProvisionReq(no string) plugin.ProvisionRequest {
	return plugin.ProvisionRequest{
		TenantID: 77, InstanceNo: no,
		Specs: map[string]any{"cpu": 2, "memory_gb": 4, "system_disk": 40, "bw": 10, "ip_num": 1, "data_disk": 100},
		Extra: map[string]any{"os": "img-deb", "node": "node-1", "network_type": "classic", "remote_port_mode": "vm",
			"retention_days": "3", "hostname_prefix": "vm-", "instance_type": "kvm", "ip_pool": "5"},
	}
}

func TestPvecloudProvisionMappingAndIdempotent(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	res, err := p.Provision(context.Background(), pvProvisionReq("INS1"))
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if res.ExternalID != "inst-1" || res.Status != "provisioning" {
		t.Fatalf("result: %+v", res)
	}
	b := f.lastBody("POST /api/v1/instances")
	if b == nil {
		t.Fatal("未调用 POST /api/v1/instances")
	}
	want := map[string]any{"name": "INS1", "hostname": "vm-INS1", "type": "kvm", "cpu": 2.0, "memory": 4096.0, "disk": 40.0,
		"bandwidth": 10.0, "osTemplate": "img-deb", "userId": "u-1", "networkType": "classic", "remotePortMode": "vm",
		"node": "node-1", "ipMode": "count", "ipCount": 1.0, "ipPoolId": 5.0}
	for k, v := range want {
		if b[k] != v {
			t.Errorf("body[%s] = %v, want %v", k, b[k], v)
		}
	}
	if dd, _ := b["dataDisks"].([]any); len(dd) != 1 || dd[0] != 100.0 {
		t.Errorf("dataDisks = %v", b["dataDisks"])
	}
	if pw := anyToStr(b["password"]); len(pw) < 12 {
		t.Errorf("应自动生成强密码, got %q", pw)
	}
	if h := f.lastHeader("POST /api/v1/instances"); h.Get("Idempotency-Key") != "smart-provision-INS1" {
		t.Errorf("Idempotency-Key = %q", h.Get("Idempotency-Key"))
	}
	acc := res.AccessInfo
	if acc["taskid"] != "task-1" || acc[plugin.AccessUsername] != "root" || acc[plugin.AccessPort] != 22 ||
		acc["retention_days"] != 3 || acc[plugin.AccessOSName] != "Debian 12" || acc[plugin.AccessHostname] != "vm-INS1" {
		t.Errorf("access: %+v", acc)
	}
	if acc[plugin.AccessPassword] != b["password"] {
		t.Errorf("返回的密码应与下发的一致")
	}

	// 幂等：同一 InstanceNo 再来一次 → 同一 id，不再 POST
	again, err := p.Provision(context.Background(), pvProvisionReq("INS1"))
	if err != nil || again.ExternalID != "inst-1" {
		t.Fatalf("idempotent: %+v %v", again, err)
	}
	if f.count("POST /api/v1/instances") != 1 {
		t.Fatalf("幂等命中后不应再创建，POST 次数 %d", f.count("POST /api/v1/instances"))
	}

	// Windows 镜像 → Administrator / 3389
	req := pvProvisionReq("INS2")
	req.Extra["os"] = "img-win"
	req.Specs["password"] = "Cust0mer!Pass"
	res2, err := p.Provision(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if res2.AccessInfo[plugin.AccessUsername] != "Administrator" || res2.AccessInfo[plugin.AccessPort] != 3389 ||
		res2.AccessInfo[plugin.AccessPassword] != "Cust0mer!Pass" {
		t.Errorf("windows access: %+v", res2.AccessInfo)
	}
	// 缺 os → 明确报错
	req3 := pvProvisionReq("INS3")
	delete(req3.Extra, "os")
	if _, err := p.Provision(context.Background(), req3); err == nil || !strings.Contains(err.Error(), "os") {
		t.Errorf("缺 os 应报错, got %v", err)
	}
}

func TestPvecloudProvisionRequiresOwner(t *testing.T) {
	_, p := newFakePVC(t, map[string]string{"default_user_id": ""}, nil)
	if _, err := p.Provision(context.Background(), pvProvisionReq("INS9")); err == nil || !strings.Contains(err.Error(), "default_user_id") {
		t.Fatalf("关闭按客户归属且没配固定用户应报错, got %v", err)
	}
}

func TestPvecloudProvisionProgress(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	res, err := p.Provision(context.Background(), pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{InstanceNo: "INS1", ExternalID: res.ExternalID}
	done, info, err := p.progressWithTask(context.Background(), ref, "task-1")
	if err != nil || !done || info == nil {
		t.Fatalf("success task: done=%v info=%v err=%v", done, info, err)
	}
	if info.Access[plugin.AccessMainIP] != "203.0.113.10" || info.PowerStatus != plugin.PowerOn {
		t.Errorf("info: %+v", info)
	}
	if ips, _ := info.Access[plugin.AccessIPs].([]string); len(ips) != 1 || ips[0] != "203.0.113.11" {
		t.Errorf("ips: %v", info.Access[plugin.AccessIPs])
	}
	// 运行中 → 未就绪
	f.mu.Lock()
	f.tasks["task-run"] = map[string]any{"id": "task-run", "status": "running", "progress": 40}
	f.tasks["task-bad"] = map[string]any{"id": "task-bad", "status": "failed", "error": "no space left on node pve1"}
	f.mu.Unlock()
	if done, _, err := p.progressWithTask(context.Background(), ref, "task-run"); done || err != nil {
		t.Fatalf("running task: done=%v err=%v", done, err)
	}
	// 失败 → 带上游原话的 error
	if _, _, err := p.progressWithTask(context.Background(), ref, "task-bad"); err == nil || !strings.Contains(err.Error(), "no space left") {
		t.Fatalf("failed task 应报错并带原话, got %v", err)
	}
	// 没有 taskid → 按实例状态
	if done, _, err := p.progressWithTask(context.Background(), ref, ""); !done || err != nil {
		t.Fatalf("fallback by status: done=%v err=%v", done, err)
	}
	f.mu.Lock()
	f.instances["inst-1"]["status"] = "creating"
	f.mu.Unlock()
	if done, _, err := p.progressWithTask(context.Background(), ref, ""); done || err != nil {
		t.Fatalf("creating 应未就绪: done=%v err=%v", done, err)
	}
	// 任务记录被清理（404）→ 退回实例状态
	f.mu.Lock()
	f.instances["inst-1"]["status"] = "running"
	f.mu.Unlock()
	if done, _, err := p.progressWithTask(context.Background(), ref, "task-gone"); !done || err != nil {
		t.Fatalf("task 404 应退回实例状态: done=%v err=%v", done, err)
	}
}

func TestPvecloudLifecycleAndStatus(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	res, err := p.Provision(context.Background(), pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ref := plugin.ResourceRef{InstanceNo: "INS1", ExternalID: res.ExternalID}
	st, err := p.QueryStatus(ctx, ref)
	if err != nil || st.Status != "running" || st.Metrics["billing_state"] != "active" {
		t.Fatalf("status: %+v %v", st, err)
	}
	if err := p.Suspend(ctx, ref, "overdue"); err != nil || !f.has("POST /api/v1/integration/instances/inst-1/suspend") {
		t.Fatalf("suspend: %v %v", err, f.calls)
	}
	if st, _ := p.QueryStatus(ctx, ref); st.Status != "suspended" {
		t.Fatalf("suspended 应优先于 VM 状态, got %s", st.Status)
	}
	if err := p.Unsuspend(ctx, ref); err != nil || !f.has("POST /api/v1/integration/instances/inst-1/unsuspend") {
		t.Fatalf("unsuspend: %v", err)
	}
	if err := p.Terminate(ctx, ref, "cancel"); err != nil || !f.has("POST /api/v1/integration/instances/inst-1/terminate") {
		t.Fatalf("terminate: %v", err)
	}
	if st, _ := p.QueryStatus(ctx, ref); st.Status != "terminated" {
		t.Fatalf("terminated: %s", st.Status)
	}
	// 已被清理（404）→ 幂等成功
	if err := p.Terminate(ctx, plugin.ResourceRef{ExternalID: "inst-gone"}, "again"); err != nil {
		t.Fatalf("terminate 404 应幂等: %v", err)
	}
	if st, err := p.QueryStatus(ctx, plugin.ResourceRef{ExternalID: "inst-gone"}); err != nil || st.Status != "terminated" {
		t.Fatalf("404 status: %+v %v", st, err)
	}
	// 非法 id 不进路径
	if err := p.Suspend(ctx, plugin.ResourceRef{ExternalID: "../x"}, ""); err == nil {
		t.Fatal("非法 external_id 应被拒")
	}
	// 变配：只发变化的键
	if err := p.ChangePlan(ctx, ref, map[string]any{"cpu": 4, "bw": 20}); err != nil {
		t.Fatal(err)
	}
	b := f.lastBody("PUT /api/v1/instances/inst-1")
	if b["cpu"] != 4.0 || b["bandwidth"] != 20.0 {
		t.Errorf("changeplan body: %v", b)
	}
	if _, has := b["memory"]; has {
		t.Errorf("未变化的 memory 不应下发: %v", b)
	}
	if err := p.ChangePlan(ctx, ref, map[string]any{"foo": 1}); err != nil || f.count("PUT /api/v1/instances/inst-1") != 1 {
		t.Errorf("没有可识别规格时不应请求")
	}
}

func TestPvecloudVMExtras(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{
		"GET /api/v1/images?page=1&pageSize=500":               pvImages,
		"GET /api/v1/images?page=1&pageSize=500&type=template": pvImages,
		"GET /api/v1/instances/inst-1/snapshots": []map[string]any{
			{"id": "snap-a", "name": "before", "description": "upgrade", "status": "ready", "createdAt": "2026-09-13T10:00:00Z"},
			{"id": "snap-b", "name": "x", "status": "creating"},
		},
		"GET /api/v1/backups?instanceId=inst-1&page=1&pageSize=100": []map[string]any{
			{"id": "bk-1", "instanceId": "inst-1", "name": "nightly", "size": 1073741824, "status": "ready", "createdAt": "2026-09-13T10:00:00Z"},
		},
		"GET /api/v1/instances/inst-1/rrddata?timeframe=hour": []map[string]any{
			{"time": 1757750000, "cpu": 0.25, "mem": 1048576, "maxmem": 4194304, "netin": 100, "netout": 200},
		},
		"GET /api/v1/instances/inst-1/status": map[string]any{"cpu": 0.5, "mem": 2097152, "maxmem": 4194304, "netin": 1, "netout": 2},
	})
	ctx := context.Background()
	res, err := p.Provision(ctx, pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{InstanceNo: "INS1", ExternalID: res.ExternalID}

	for action, verb := range map[string]string{
		plugin.PowerStart: "start", plugin.PowerStop: "stop", plugin.PowerReboot: "restart",
		plugin.PowerHardStop: "hard-stop", plugin.PowerHardReboot: "hard-restart",
	} {
		if err := p.Power(ctx, ref, action); err != nil || !f.has("POST /api/v1/instances/inst-1/"+verb) {
			t.Fatalf("power %s: %v", action, err)
		}
	}
	if err := p.Power(ctx, ref, "hibernate"); err == nil {
		t.Fatal("未知电源动作应报错")
	}
	if !p.SupportsHardPower() {
		t.Fatal("应声明支持硬电源")
	}

	pw, err := p.ResetPassword(ctx, ref)
	if err != nil || pw == "" || f.lastBody("POST /api/v1/instances/inst-1/reset-password")["password"] != pw {
		t.Fatalf("reset password: %q %v", pw, err)
	}

	// 救援：未配置镜像报错；配置后带 imageId + 密码
	if _, err := p.EnterRescue(ctx, ref); err == nil {
		t.Fatal("未配 rescue_image_id 应报错")
	}
	p2 := (&pvecloudPlugin{}).WithConfig(mergeCfg(p.cfg(), map[string]string{"rescue_image_id": "img-rescue"})).(*pvecloudPlugin)
	tmp, err := p2.EnterRescue(ctx, ref)
	if err != nil || tmp == "" {
		t.Fatalf("rescue: %v", err)
	}
	if b := f.lastBody("POST /api/v1/instances/inst-1/rescue"); b["imageId"] != "img-rescue" || b["password"] != tmp {
		t.Errorf("rescue body: %v", b)
	}
	if err := p2.ExitRescue(ctx, ref); err != nil || !f.has("POST /api/v1/instances/inst-1/rescue-exit") {
		t.Fatalf("rescue exit: %v", err)
	}

	imgs, err := p.ListOSImages(ctx)
	if err != nil || len(imgs) != 2 || imgs[0].ID != "img-deb" || imgs[0].OS != "debian" {
		t.Fatalf("images: %+v %v", imgs, err)
	}
	rr, err := p.Reinstall(ctx, ref, "img-win", plugin.ProvisionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if b := f.lastBody("POST /api/v1/instances/inst-1/reinstall"); b["osTemplate"] != "img-win" || b["password"] != rr.AccessInfo[plugin.AccessPassword] {
		t.Errorf("reinstall body: %v", b)
	}
	if rr.ExternalID != "inst-1" || rr.Status != "provisioning" || rr.AccessInfo[plugin.AccessUsername] != "Administrator" {
		t.Errorf("reinstall result: %+v", rr)
	}

	snaps, err := p.ListSnapshots(ctx, ref)
	if err != nil || len(snaps) != 2 || snaps[0].Name != "snap-a" || snaps[0].CreatedAt == 0 || !strings.Contains(snaps[1].Description, "creating") {
		t.Fatalf("snapshots: %+v %v", snaps, err)
	}
	if err := p.CreateSnapshot(ctx, ref, "s1", "d"); err != nil || f.lastBody("POST /api/v1/instances/inst-1/snapshots")["name"] != "s1" {
		t.Fatalf("create snapshot: %v", err)
	}
	if err := p.RollbackSnapshot(ctx, ref, "snap-a"); err != nil || !f.has("POST /api/v1/instances/inst-1/snapshots/snap-a/restore") {
		t.Fatalf("rollback: %v", err)
	}
	if err := p.DeleteSnapshot(ctx, ref, "snap-a"); err != nil || !f.has("DELETE /api/v1/instances/inst-1/snapshots/snap-a") {
		t.Fatalf("delete snapshot: %v", err)
	}

	bks, err := p.ListBackups(ctx, ref)
	if err != nil || len(bks) != 1 || bks[0].ID != "bk-1" || bks[0].SizeBytes != 1<<30 {
		t.Fatalf("backups: %+v %v", bks, err)
	}
	if err := p.CreateBackup(ctx, ref); err != nil || f.lastBody("POST /api/v1/backups")["instanceId"] != "inst-1" {
		t.Fatalf("create backup: %v", err)
	}
	if err := p.RestoreBackup(ctx, ref, "bk-1"); err != nil || !f.has("POST /api/v1/backups/bk-1/restore") {
		t.Fatalf("restore backup: %v", err)
	}
	if err := p.DeleteBackup(ctx, ref, "bk-1"); err != nil || !f.has("DELETE /api/v1/backups/bk-1") {
		t.Fatalf("delete backup: %v", err)
	}

	pts, err := p.MetricsHistory(ctx, ref, plugin.TimeframeHour)
	if err != nil || len(pts) != 1 || pts[0].CPU != 25 || pts[0].MemTotal != 4194304 || pts[0].NetOut != 200 {
		t.Fatalf("metrics: %+v %v", pts, err)
	}

	info, err := p.Describe(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if info.Access[plugin.AccessMainIP] != "203.0.113.10" || info.Access[plugin.AccessHostname] != "INS1" ||
		info.OSName != "Debian 12" || info.CPU != 2 || info.MemoryMB != 4096 || info.DiskGB != 40 || info.Node != "pve1" ||
		info.Raw["billing_state"] != "active" || info.Raw["vpc_id"] != "vpc-1" {
		t.Errorf("describe: %+v", info)
	}
	if info.Access[plugin.AccessPassword] == "" {
		t.Errorf("详情带 password 时应回传")
	}

	st, err := p.QueryStatus(ctx, ref)
	if err != nil || st.Metrics["cpu_usage"] != 50.0 || st.Metrics["memory_total"] != int64(4) {
		t.Fatalf("status metrics: %+v %v", st, err)
	}
}

func TestPvecloudConsoleTarget(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{
		"POST /api/v1/integration/sso-token":   map[string]any{"ticket": "tk-1", "loginPath": "/sso?ticket=tk-1", "expiresIn": 120},
		"POST /api/v1/auth/sso-exchange":       map[string]any{"token": "jwt.abc.def", "expiresIn": 86400},
		"GET /api/v1/instances/inst-1/console": map[string]any{"port": 5900, "ticket": "PVEVNC:abc", "type": "vnc"},
	})
	target, err := p.ConsoleTarget(context.Background(), plugin.ResourceRef{ExternalID: "inst-1", InstanceNo: "INS1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(target.URL, "ws://") || !strings.Contains(target.URL, "/api/v1/instances/inst-1/vnc-ws?token=jwt.abc.def") {
		t.Errorf("url: %s", target.URL)
	}
	if len(target.Subprotocols) != 1 || target.Subprotocols[0] != "binary" || target.Password != "PVEVNC:abc" {
		t.Errorf("target: %+v", target)
	}
	if b := f.lastBody("POST /api/v1/integration/sso-token"); b["userId"] != "u-1" {
		t.Errorf("sso-token 应按固定用户签票: %v", b)
	}
	if b := f.lastBody("POST /api/v1/auth/sso-exchange"); b["ticket"] != "tk-1" {
		t.Errorf("sso-exchange body: %v", b)
	}
	// 票据换不到 → 报错，不给半截目标
	_, p2 := newFakePVC(t, nil, map[string]any{"POST /api/v1/integration/sso-token": pvFakeErr{404, "未找到用户"}})
	if _, err := p2.ConsoleTarget(context.Background(), plugin.ResourceRef{ExternalID: "inst-1"}); err == nil || !strings.Contains(err.Error(), "http 404") {
		t.Fatalf("应报上游错误, got %v", err)
	}
}

func TestPvecloudFirewall(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{
		"GET /api/v1/images?page=1&pageSize=500": pvImages,
		"GET /api/v1/security-policies?vpcId=vpc-1&page=1&pageSize=200": []map[string]any{
			{"id": "pol-1", "name": "sg-INS1", "vpcId": "vpc-1", "priority": 100, "enabled": true},
		},
		"GET /api/v1/security-policies/pol-1": map[string]any{
			"policy": map[string]any{"id": "pol-1", "name": "sg-INS1", "vpcId": "vpc-1", "priority": 100, "enabled": true},
			"rules": []map[string]any{
				{"direction": "ingress", "protocol": "tcp", "sourceCidr": "0.0.0.0/0", "portRange": "22", "action": "allow", "priority": 100},
				{"direction": "egress", "protocol": "all", "sourceCidr": "0.0.0.0/0", "action": "deny", "priority": 101},
			},
		},
	})
	ctx := context.Background()
	res, err := p.Provision(ctx, pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{InstanceNo: "INS1", ExternalID: res.ExternalID}
	rules, err := p.ListFirewallRules(ctx, ref)
	if err != nil || len(rules) != 2 || rules[0].Pos != 1 || rules[0].Type != "in" || rules[0].Action != "ACCEPT" || rules[0].DPort != "22" ||
		rules[1].Type != "out" || rules[1].Action != "DROP" || rules[1].Proto != "" {
		t.Fatalf("rules: %+v %v", rules, err)
	}
	if err := p.AddFirewallRule(ctx, ref, plugin.FirewallRule{Type: "in", Action: "ACCEPT", Proto: "tcp", DPort: "80"}); err != nil {
		t.Fatal(err)
	}
	b := f.lastBody("PUT /api/v1/security-policies/pol-1")
	if rs, _ := b["rules"].([]any); len(rs) != 3 {
		t.Fatalf("add 应整体回写 3 条规则: %v", b)
	} else if r := rs[2].(map[string]any); r["direction"] != "ingress" || r["portRange"] != "80" || r["action"] != "allow" || r["sourceCidr"] != "0.0.0.0/0" {
		t.Errorf("new rule: %v", r)
	}
	if err := p.DeleteFirewallRule(ctx, ref, 1); err != nil {
		t.Fatal(err)
	}
	if rs, _ := f.lastBody("PUT /api/v1/security-policies/pol-1")["rules"].([]any); len(rs) != 1 {
		t.Fatalf("delete 应回写剩余 1 条: %v", rs)
	}
	if err := p.DeleteFirewallRule(ctx, ref, 9); err == nil {
		t.Fatal("越界序号应报错")
	}
}

func TestPvecloudOptionsAndActions(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{
		"GET /api/v1/regions?page=1&pageSize=500": []map[string]any{{"id": 1, "name": "华东"}, {"id": 2, "name": "香港"}},
		"GET /api/v1/nodes?page=1&pageSize=500": []map[string]any{
			{"id": "n1", "name": "pve1", "regionId": 1, "regionName": "华东", "status": "online"},
			{"id": "n2", "name": "pve2", "regionId": 2, "regionName": "香港", "status": "offline"},
		},
		"GET /api/v1/ip-pools?type=public&page=1&pageSize=500": []map[string]any{{"id": 5, "name": "公网A", "cidr": "203.0.113.0/24", "available": 12}},
		"GET /api/v1/images?page=1&pageSize=500":               pvImages,
		"GET /api/v1/instances/inst-1/running-task":            map[string]any{"id": "task-9", "type": "reinstall_os", "status": "running", "progress": 30, "message": "写盘"},
		"POST /api/v1/integration/sso-token":                   map[string]any{"ticket": "tk", "loginPath": "/sso?ticket=tk&redirect=/instances/inst-1"},
	})
	ctx := context.Background()
	if opts, err := p.Options(ctx, "region", nil); err != nil || len(opts) != 2 || opts[0].Value != "1" {
		t.Fatalf("region: %+v %v", opts, err)
	}
	if opts, err := p.Options(ctx, "node", map[string]string{"region": "2"}); err != nil || len(opts) != 1 || opts[0].Value != "n2" || !strings.Contains(opts[0].Label, "offline") {
		t.Fatalf("node: %+v %v", opts, err)
	}
	if opts, err := p.Options(ctx, "ip_pool", nil); err != nil || len(opts) != 1 || opts[0].Value != "5" {
		t.Fatalf("ip_pool: %+v %v", opts, err)
	}
	if _, err := p.Options(ctx, "os", nil); err == nil {
		t.Fatal("未知字段应报错")
	}
	// 下拉框错误不回显 body
	_, p2 := newFakePVC(t, nil, map[string]any{"GET /api/v1/regions?page=1&pageSize=500": pvFakeErr{500, "secret stack trace"}})
	if _, err := p2.Options(ctx, "region", nil); err == nil || strings.Contains(err.Error(), "stack") || !strings.Contains(err.Error(), "http 500") {
		t.Fatalf("options error: %v", err)
	}

	res, err := p.Provision(ctx, pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{InstanceNo: "INS1", ExternalID: res.ExternalID, InstanceID: 1}
	acts, err := p.Actions(ctx, ref)
	if err != nil || len(acts) != 3 {
		t.Fatalf("actions: %+v %v", acts, err)
	}
	byKey := map[string]plugin.ActionSpec{}
	for _, a := range acts {
		byKey[a.Key] = a
	}
	if byKey[pvActPanelLogin].Enabled {
		t.Errorf("未开按客户归属时面板登录应灰显")
	}
	if byKey[pvActRestore].Enabled {
		t.Errorf("未终止的实例不该能撤销终止")
	}
	out, err := p.RunAction(ctx, ref, pvActTaskStatus, nil)
	if err != nil || !strings.Contains(out.Message, "task-9") {
		t.Fatalf("task_status: %+v %v", out, err)
	}
	if _, err := p.RunAction(ctx, ref, pvActPanelLogin, nil); err == nil {
		t.Fatal("未开按客户归属时 panel_login 应报错")
	}
	if err := p.Terminate(ctx, ref, ""); err != nil {
		t.Fatal(err)
	}
	acts, _ = p.Actions(ctx, ref)
	for _, a := range acts {
		if a.Key == pvActRestore && !a.Enabled {
			t.Errorf("已终止实例应可撤销终止: %+v", a)
		}
	}
	if out, err := p.RunAction(ctx, ref, pvActRestore, nil); err != nil || !f.has("POST /api/v1/integration/instances/inst-1/restore") || !strings.Contains(out.Message, "active") {
		t.Fatalf("restore: %+v %v", out, err)
	}
	if _, err := p.RunAction(ctx, ref, "nope", nil); err == nil {
		t.Fatal("未知动作应报错")
	}
}

func TestPvecloudBatchMetrics(t *testing.T) {
	_, p := newFakePVC(t, nil, map[string]any{
		"GET /api/v1/images?page=1&pageSize=500": pvImages,
		"GET /api/v1/instances/live-stats?ids=inst-1": map[string]any{
			"inst-1": map[string]any{"cpuUsage": 0.12, "memUsage": 1073741824, "maxMem": 4294967296, "netIn": 125000, "netOut": 250000},
		},
	})
	ctx := context.Background()
	if _, err := p.Provision(ctx, pvProvisionReq("INS1")); err != nil {
		t.Fatal(err)
	}
	ms, err := p.BatchMetrics(ctx)
	if err != nil || len(ms) != 1 {
		t.Fatalf("batch: %+v %v", ms, err)
	}
	m := ms[0]
	if m.ExternalID != "inst-1" || m.CPUUsage != 12 || m.MemTotalMB != 4096 || m.MemUsedMB != 1024 || m.MemUsage != 25 ||
		m.BandwidthIn != 1 || m.BandwidthOut != 2 || m.Status != "running" || m.DiskGB != 40 {
		t.Errorf("metrics: %+v", m)
	}
}

func TestPvecloudCustomerUserFoundByExternal(t *testing.T) {
	// per_customer 开：本地无映射（无 DB）→ by-external 命中 → 直接用，不建用户
	f, p := newFakePVC(t, map[string]string{"per_customer": "true", "default_user_id": ""}, map[string]any{
		"GET /api/v1/users/by-external?id=77&source=smart": map[string]any{"id": "u-77", "username": "cust@example.com", "tenantId": "t-77"},
		"GET /api/v1/images?page=1&pageSize=500":           pvImages,
	})
	res, err := p.Provision(context.Background(), pvProvisionReq("INS1"))
	if err != nil {
		t.Fatal(err)
	}
	if f.lastBody("POST /api/v1/instances")["userId"] != "u-77" || res.ExternalID == "" {
		t.Errorf("应开在客户用户 u-77 名下: %v", f.lastBody("POST /api/v1/instances"))
	}
	if f.has("POST /api/v1/users") {
		t.Errorf("已存在的客户用户不应再创建")
	}
	if f.count("GET /api/v1/users/u-77/instances") != 1 {
		t.Errorf("幂等查重应按归属用户名下列表: %v", f.calls)
	}
}

// TestPvecloudConformance 一致性套件（假上游）。
func TestPvecloudConformance(t *testing.T) {
	_, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	conformance.Run(t, p, pvProvisionReq("CONF-PVC-1"), conformance.Options{RequireMainIP: true})
}

func mergeCfg(base map[string]string, extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
