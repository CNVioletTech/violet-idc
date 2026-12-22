package provisioner

// 开通重试接上上一次建了一半的机器（2.6.3.1 第三轮复核 R3-2）。
//
// PVE、PVE 云的开通声明了「能安全重试」（R2h）：重试先按实例编号找上一次建的机器，找到就接着用，不会多建一台。
// 以前接上以后什么都不补：
//   - PVE：上一次克隆成功、后面「按规格改配置」（核数、内存、网桥、cloud-init 初始密码）或扩盘失败（网络抖动、PVE 忙），
//     或者克隆超过 120 秒报了超时，重试找到这台虚拟机只开机就返回成功——客户拿到模板规格、没有初始密码的机器；
//     克隆还没做完（虚拟机锁着）的，开机失败也被忽略，照样返回成功。
//   - PVE 云：上一次建好了、结果没拿回来，重试按名字找到它就返回，第一次随机生成的密码丢了（上游列表不一定回密码）。
// 现在：
//   - PVE 接上时先按订单规格改好配置、读回来核对，对上了再开机；虚拟机还锁着、改不成、核对不上都报错（等下次重试），
//     不标成功。已经开机的（上一次可能已经做完、只是结果没拿回来）拿不回初始密码，也不自动关机重做，转待人工。
//   - PVE 云接上时：客户下单时自己填的密码原样用；上游回了密码就用上游的；都没有就重设一次密码（等上游的改密任务做完
//     才算开通完成），保证客户拿到的就是机器上的。机器还在创建中、没法改密的，报错等下次重试。
// 只用 httptest 假服务，不连库。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// halfPVE 有状态的假 PVE：一台按实例编号命名的虚拟机 105（克隆以后才有），配置、开关机、锁都按真 PVE 的样子变。
type halfPVE struct {
	mu         sync.Mutex
	name       string
	cloned     bool
	status     string            // stopped / running
	lock       string            // clone 等；非空时改配置、扩盘、开机都被拒绝
	conf       map[string]string // 虚拟机配置（cipassword 存明文，GET 时和真 PVE 一样打码）
	failConfig bool              // 改配置返回 500（网络抖动、PVE 忙）
	clones     int
	starts     int
	stops      int
	atStart    map[string]string // 开机那一刻的配置
}

var halfSizeRe = regexp.MustCompile(`size=(\d+)G`)

func newHalfPVE(t *testing.T, name string) (*halfPVE, *proxmoxPlugin) {
	t.Helper()
	h := &halfPVE{name: name}
	srv := httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(srv.Close)
	return h, newTestProxmox(srv.URL)
}

// seed 直接摆一台「上一次克隆出来的」虚拟机（模板规格 1 核 1G、20G 盘）。
func (h *halfPVE) seed(status, lock string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cloned, h.status, h.lock = true, status, lock
	h.conf = map[string]string{"cores": "1", "memory": "1024", "scsi0": "local-lvm:vm-105-disk-0,size=20G",
		"net0": "virtio=AA:BB:CC:DD:EE:01,bridge=vmbr9", "name": h.name}
}

func (h *halfPVE) serve(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	h.mu.Lock()
	defer h.mu.Unlock()
	write := func(v any) {
		raw, _ := sonic.Marshal(map[string]any{"data": v})
		_, _ = w.Write(raw)
	}
	fail := func(msg string) {
		w.WriteHeader(http.StatusInternalServerError)
		raw, _ := sonic.Marshal(map[string]any{"data": nil, "errors": msg})
		_, _ = w.Write(raw)
	}
	const vm = "/api2/json/nodes/pve1/qemu/105"
	p := r.URL.Path
	switch {
	case p == "/api2/json/cluster/resources":
		if !h.cloned {
			write([]any{})
			return
		}
		write([]any{map[string]any{"vmid": 105, "node": "pve1", "name": h.name, "status": h.status}})
	case p == "/api2/json/cluster/nextid":
		write("105")
	case p == "/api2/json/nodes/pve1/qemu/100/clone":
		h.clones++
		h.cloned, h.status = true, "stopped"
		h.conf = map[string]string{"cores": "1", "memory": "1024", "scsi0": "local-lvm:vm-105-disk-0,size=20G",
			"net0": "virtio=AA:BB:CC:DD:EE:01,bridge=vmbr9", "name": h.name}
		write("UPID:pve1:clone:1")
	case strings.HasPrefix(p, "/api2/json/nodes/pve1/tasks/"):
		write(map[string]any{"status": "stopped", "exitstatus": "OK"})
	case p == vm+"/config" && r.Method == http.MethodGet:
		out := map[string]any{}
		for k, v := range h.conf {
			out[k] = v
		}
		if _, ok := out["cipassword"]; ok {
			out["cipassword"] = "**********"
		}
		if h.lock != "" {
			out["lock"] = h.lock
		}
		write(out)
	case p == vm+"/config" && r.Method == http.MethodPost:
		switch {
		case h.failConfig:
			fail("got timeout")
			return
		case h.lock != "":
			fail("VM is locked (" + h.lock + ")")
			return
		}
		for k := range r.PostForm {
			h.conf[k] = r.PostForm.Get(k)
		}
		write("UPID:pve1:qmconfig:1")
	case p == vm+"/resize":
		if h.lock != "" {
			fail("VM is locked (" + h.lock + ")")
			return
		}
		h.conf["scsi0"] = halfSizeRe.ReplaceAllString(h.conf["scsi0"], "size="+strings.TrimSuffix(r.PostForm.Get("size"), "G")+"G")
		write(nil)
	case p == vm+"/status/start":
		if h.lock != "" {
			fail("VM is locked (" + h.lock + ")")
			return
		}
		h.starts++
		h.status = "running"
		h.atStart = map[string]string{}
		for k, v := range h.conf {
			h.atStart[k] = v
		}
		write("UPID:pve1:qmstart:1")
	case p == vm+"/status/stop":
		h.stops++
		h.status = "stopped"
		write("UPID:pve1:qmstop:1")
	case p == vm+"/status/current":
		out := map[string]any{"status": h.status}
		if h.lock != "" {
			out["lock"] = h.lock
		}
		write(out)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"data":null}`))
	}
}

func halfPVEReq(no string) plugin.ProvisionRequest {
	return plugin.ProvisionRequest{
		InstanceNo: no,
		Specs:      map[string]any{"cpu": 4, "memory_gb": 8, "disk_gb": 80},
		Extra:      map[string]any{"node": "pve1", "template": "100", "storage": "local-lvm", "bridge": "vmbr0"},
	}
}

// R3-2 PVE：克隆成功、改配置失败；重试接上这台时先改好规格、设好初始密码、核对过再开机，返回的密码就是写进去的。
func TestProxmoxResumeHalfProvisionAppliesSpecsBeforeStart(t *testing.T) {
	h, p := newHalfPVE(t, "SI-R32-HALF")
	req := halfPVEReq("SI-R32-HALF")
	h.failConfig = true
	if _, err := p.Provision(context.Background(), req); err == nil {
		t.Fatal("前置：第 1 次改配置出错，开通应失败")
	}
	h.mu.Lock()
	h.failConfig = false
	h.mu.Unlock()

	res, err := p.Provision(context.Background(), req)
	if err != nil {
		t.Fatalf("重试接上克隆好的虚拟机应成功: %v", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	t.Logf("重试：ExternalID=%s AccessInfo=%v；开机那一刻的配置=%v", res.ExternalID, res.AccessInfo, h.atStart)
	if h.clones != 1 {
		t.Errorf("重试不应再克隆一台，克隆了 %d 次", h.clones)
	}
	if res.ExternalID != "pve1/105" || h.starts != 1 {
		t.Fatalf("应接上 pve1/105 并开机 1 次，得到 %s、开机 %d 次", res.ExternalID, h.starts)
	}
	at := h.atStart
	if at["cores"] != "4" || at["memory"] != "8192" || !strings.Contains(at["scsi0"], "size=80G") || !strings.Contains(at["net0"], "bridge=vmbr0") {
		t.Errorf("开机时规格应已改成 4 核 8G、80G 盘、网桥 vmbr0，实际 %v（客户拿到的是模板规格）", at)
	}
	pw, _ := res.AccessInfo["ci_password"].(string)
	if pw == "" || at["cipassword"] != pw {
		t.Errorf("返回的初始密码应是开机前写进 cloud-init 的那个：返回 %q，机器上 %q", pw, at["cipassword"])
	}
}

// R3-2 PVE：克隆还没做完（虚拟机锁着）时重试，不开机、不改配置，报错等下次。
func TestProxmoxResumeLockedVMNotStarted(t *testing.T) {
	h, p := newHalfPVE(t, "SI-R32-LOCK")
	h.seed("stopped", "clone")
	res, err := p.Provision(context.Background(), halfPVEReq("SI-R32-LOCK"))
	h.mu.Lock()
	defer h.mu.Unlock()
	if err == nil {
		t.Errorf("虚拟机还在克隆（锁着），不应按开通成功返回：%+v", res)
	}
	if h.starts != 0 || h.conf["cores"] != "1" || h.clones != 0 {
		t.Errorf("锁着的虚拟机不应开机、改配置或再克隆：开机 %d 次、cores=%s、克隆 %d 次", h.starts, h.conf["cores"], h.clones)
	}
}

// R3-2 PVE：接上时改配置又失败，报错、不开机，不能标成功。
func TestProxmoxResumeConfigFailsNotStarted(t *testing.T) {
	h, p := newHalfPVE(t, "SI-R32-FAIL")
	h.seed("stopped", "")
	h.failConfig = true
	res, err := p.Provision(context.Background(), halfPVEReq("SI-R32-FAIL"))
	h.mu.Lock()
	defer h.mu.Unlock()
	if err == nil {
		t.Errorf("改配置失败不应按开通成功返回：%+v", res)
	}
	if h.starts != 0 {
		t.Errorf("改配置失败不应开机，开机了 %d 次", h.starts)
	}
}

// R3-2 PVE：同名虚拟机已经开机（上一次可能已经做完、只是结果没拿回来）：拿不回初始密码，不自动关机重做，转待人工。
func TestProxmoxResumeRunningVMNeedsManual(t *testing.T) {
	h, p := newHalfPVE(t, "SI-R32-RUN")
	h.seed("running", "")
	res, err := p.Provision(context.Background(), halfPVEReq("SI-R32-RUN"))
	h.mu.Lock()
	defer h.mu.Unlock()
	if !errors.Is(err, plugin.ErrNeedsManual) {
		t.Errorf("已开机的同名虚拟机拿不回初始密码，应转待人工，得到 %v %+v", err, res)
	}
	if h.stops != 0 || h.starts != 0 || h.conf["cores"] != "1" || h.clones != 0 {
		t.Errorf("已开机的不应被关机、改配置或再克隆：关机 %d 次、开机 %d 次、cores=%s、克隆 %d 次", h.stops, h.starts, h.conf["cores"], h.clones)
	}
}

// ---- PVE 云 ----

// seedPVC 摆一台「上一次建出来、结果没拿回来」的实例；machinePW 是机器上的密码（上游列表、详情都不回）。
func seedPVC(f *fakePVC, id, name, status, machinePW string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hidePassword = true
	f.instances[id] = map[string]any{"id": id, "name": name, "type": "kvm", "status": status, "cpu": 2, "memory": 4096,
		"disk": 40, "publicIp": "203.0.113.20", "node": "node-1", "nodeName": "pve1", "osTemplate": "img-deb",
		"networkType": "classic", "password": machinePW}
}

func (f *fakePVC) machinePassword(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return anyToStr(f.instances[id]["password"])
}

// R3-2 PVE 云：上一次随机生成的密码丢了（上游不回密码）。重试接上时重设密码，返回的就是机器上的，并等改密任务做完。
func TestPvecloudResumeResetsLostPassword(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	seedPVC(f, "inst-31", "INSR32", "running", "First-Lost-Pass1")
	res, err := p.Provision(context.Background(), pvProvisionReq("INSR32"))
	if err != nil {
		t.Fatalf("重试接上已有实例应成功: %v", err)
	}
	pw := anyToStr(res.AccessInfo[plugin.AccessPassword])
	t.Logf("重试：ExternalID=%s 状态=%s 密码=%q 机器上=%q 任务=%v", res.ExternalID, res.Status, pw, f.machinePassword("inst-31"), res.AccessInfo["taskid"])
	if f.count("POST /api/v1/instances") != 0 || res.ExternalID != "inst-31" {
		t.Fatalf("应接上 inst-31、不再创建：创建 %d 次、得到 %s", f.count("POST /api/v1/instances"), res.ExternalID)
	}
	if pw == "" || pw != f.machinePassword("inst-31") {
		t.Errorf("客户拿到的密码应是机器上的：返回 %q，机器上 %q", pw, f.machinePassword("inst-31"))
	}
	if res.Status != "provisioning" || anyToStr(res.AccessInfo["taskid"]) == "" {
		t.Errorf("重设了密码的，应等上游改密任务做完才算开通完成（provisioning + taskid），得到 %s %v", res.Status, res.AccessInfo["taskid"])
	}
}

// R3-2 PVE 云：客户下单时自己填了密码，上一次就是用它建的：原样返回，不重设。
func TestPvecloudResumeKeepsCustomerPassword(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	seedPVC(f, "inst-32", "INSR32C", "running", "Cust0mer!Pass")
	req := pvProvisionReq("INSR32C")
	req.Specs["password"] = "Cust0mer!Pass"
	res, err := p.Provision(context.Background(), req)
	if err != nil {
		t.Fatalf("重试接上已有实例应成功: %v", err)
	}
	if pw := anyToStr(res.AccessInfo[plugin.AccessPassword]); pw != "Cust0mer!Pass" {
		t.Errorf("客户自己填的密码应原样返回，得到 %q", pw)
	}
	if n := f.count("POST /api/v1/instances/inst-32/reset-password"); n != 0 {
		t.Errorf("客户自己填了密码的不应重设，重设了 %d 次", n)
	}
}

// R3-2 PVE 云：实例还在创建中、密码拿不回来：不能按成功返回（没有密码），也改不了密，报错等下次重试。
func TestPvecloudResumeCreatingWaits(t *testing.T) {
	f, p := newFakePVC(t, nil, map[string]any{"GET /api/v1/images?page=1&pageSize=500": pvImages})
	seedPVC(f, "inst-33", "INSR32W", "creating", "First-Lost-Pass3")
	res, err := p.Provision(context.Background(), pvProvisionReq("INSR32W"))
	if err == nil {
		t.Errorf("还在创建中、密码拿不回来，不应按开通成功返回：%+v", res)
	}
	if f.count("POST /api/v1/instances") != 0 || f.count("POST /api/v1/instances/inst-33/reset-password") != 0 {
		t.Errorf("不应再创建、也不应在创建中改密")
	}
}
