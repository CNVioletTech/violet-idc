package provisioner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// newPVEConsoleServer 覆盖 L1 补齐用到的端点：vncproxy / agent 改密 / config / status 硬动作 / ISO。
// agentOK=false 时 agent 接口回 500，模拟客户机没装 qemu-guest-agent。
func newPVEConsoleServer(t *testing.T, agentOK bool) (*httptest.Server, *[]string, *sync.Map) {
	t.Helper()
	var mu sync.Mutex
	calls := []string{}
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
		case strings.HasSuffix(r.URL.Path, "/vncproxy"):
			write(map[string]any{"ticket": "PVEVNC:TICKET123", "port": 5901, "user": "root@pam"})
		case strings.HasSuffix(r.URL.Path, "/agent/set-user-password"):
			if !agentOK {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"data":null,"errors":{"agent":"not running"}}`))
				return
			}
			write(nil)
		case strings.HasSuffix(r.URL.Path, "/config") && r.Method == http.MethodGet:
			write(map[string]any{"ide2": "none,media=cdrom", "scsi0": "local-lvm:vm-105-disk-0,size=20G"})
		case strings.HasSuffix(r.URL.Path, "/config"):
			write("UPID:pve1:config:1")
		case strings.HasPrefix(r.URL.Path, "/api2/json/nodes/pve1/tasks/"):
			write(map[string]any{"status": "stopped", "exitstatus": "OK"})
		case strings.HasSuffix(r.URL.Path, "/status/stop"), strings.HasSuffix(r.URL.Path, "/status/reset"),
			strings.HasSuffix(r.URL.Path, "/status/start"):
			write("UPID:pve1:power:1")
		default:
			_, _ = w.Write([]byte(`{"data":null}`))
		}
	}))
	return srv, &calls, forms
}

func formOf(forms *sync.Map, key string) url.Values {
	if v, ok := forms.Load(key); ok {
		return v.(url.Values)
	}
	return url.Values{}
}

func TestProxmoxHardPower(t *testing.T) {
	srv, calls, _ := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	if !p.SupportsHardPower() {
		t.Fatal("SupportsHardPower 应为 true")
	}
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}
	if err := p.Power(context.Background(), ref, plugin.PowerHardStop); err != nil {
		t.Fatalf("hard_stop: %v", err)
	}
	if err := p.Power(context.Background(), ref, plugin.PowerHardReboot); err != nil {
		t.Fatalf("hard_reboot: %v", err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "/status/stop") || !strings.Contains(joined, "/status/reset") {
		t.Fatalf("硬动作应映射到 stop/reset:\n%s", joined)
	}
}

func TestProxmoxResetPasswordViaAgent(t *testing.T) {
	srv, _, forms := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	pw, err := p.ResetPassword(context.Background(), plugin.ResourceRef{ExternalID: "pve1/105"})
	if err != nil || pw == "" {
		t.Fatalf("ResetPassword: pw=%q err=%v", pw, err)
	}
	f := formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/agent/set-user-password")
	if f.Get("username") != "root" || f.Get("password") != pw || f.Get("crypted") != "0" {
		t.Fatalf("agent 参数错误: %v", f)
	}
	if _, ok := forms.Load("POST /api2/json/nodes/pve1/qemu/105/config"); ok {
		t.Fatalf("agent 成功时不应再写 cloud-init")
	}
}

func TestProxmoxResetPasswordFallbackCloudInit(t *testing.T) {
	srv, _, forms := newPVEConsoleServer(t, false)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	pw, err := p.ResetPassword(context.Background(), plugin.ResourceRef{ExternalID: "pve1/105"})
	if err != nil || pw == "" {
		t.Fatalf("ResetPassword fallback: pw=%q err=%v", pw, err)
	}
	f := formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/config")
	if f.Get("cipassword") != pw || f.Get("ciuser") != "root" {
		t.Fatalf("cloud-init 退回参数错误: %v", f)
	}
}

func TestProxmoxRescueEnterExit(t *testing.T) {
	srv, calls, forms := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	p.cfgOverride["rescue_iso"] = "local:iso/systemrescue.iso"
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}
	if _, err := p.EnterRescue(context.Background(), ref); err != nil {
		t.Fatalf("EnterRescue: %v", err)
	}
	f := formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/config")
	if f.Get("boot") != "order=ide2;scsi0" {
		t.Fatalf("进入救援应把光驱排在前面, got boot=%q (form=%v)", f.Get("boot"), f)
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "/status/reset") {
		t.Fatalf("进入救援后应 reset")
	}
	if err := p.ExitRescue(context.Background(), ref); err != nil {
		t.Fatalf("ExitRescue: %v", err)
	}
	f = formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/config")
	if f.Get("boot") != "order=scsi0" {
		t.Fatalf("退出救援应恢复硬盘引导, got boot=%q", f.Get("boot"))
	}
}

func TestProxmoxRescueRequiresISO(t *testing.T) {
	srv, _, _ := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	if _, err := p.EnterRescue(context.Background(), plugin.ResourceRef{ExternalID: "pve1/105"}); err == nil {
		t.Fatal("未配置 rescue_iso 时应拒绝")
	}
}

func TestProxmoxConsoleTarget(t *testing.T) {
	srv, _, forms := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	p.cfgOverride["insecure_tls"] = "yes"
	target, err := p.ConsoleTarget(context.Background(), plugin.ResourceRef{ExternalID: "pve1/105"})
	if err != nil {
		t.Fatalf("ConsoleTarget: %v", err)
	}
	f := formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/vncproxy")
	if f.Get("websocket") != "1" {
		t.Fatalf("vncproxy 必须带 websocket=1, form=%v", f)
	}
	u, err := url.Parse(target.URL)
	if err != nil {
		t.Fatalf("bad url %q: %v", target.URL, err)
	}
	if u.Scheme != "ws" || !strings.HasSuffix(u.Path, "/nodes/pve1/qemu/105/vncwebsocket") {
		t.Fatalf("上游地址错误: %s", target.URL)
	}
	if u.Query().Get("port") != "5901" || u.Query().Get("vncticket") != "PVEVNC:TICKET123" {
		t.Fatalf("query 错误: %s", u.RawQuery)
	}
	if target.Password != "PVEVNC:TICKET123" || !target.InsecureTLS {
		t.Fatalf("password/insecure 错误: %+v", target)
	}
	if got := target.Header.Get("Authorization"); got != "PVEAPIToken=root@pam!smart=sec-123" {
		t.Fatalf("认证头错误: %q", got)
	}
	if len(target.Subprotocols) != 1 || target.Subprotocols[0] != "binary" {
		t.Fatalf("子协议应为 binary: %v", target.Subprotocols)
	}
}
