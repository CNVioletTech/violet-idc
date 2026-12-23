package provisioner

// 动上游对象之前先核对归属（#124 exec-01、02）：驱动自己这一层的校验。
//   - PVE 挂载 ISO：只认「配置的 ISO 存储 : iso/ 文件」；救援模式的 ISO 由站长配置，可以在别的存储上，不受影响；
//   - 魔方云删除 NAT 转发：编号要在这台机器自己的转发列表里。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func TestProxmoxAttachISOOnlyFromISOStorage(t *testing.T) {
	srv, _, forms := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "pve1/105"}
	const conf = "POST /api2/json/nodes/pve1/qemu/105/config"
	for _, id := range []string{"local-lvm:vm-101-disk-0", "local:backup/vzdump-qemu-101.vma.zst", "local:101/vm-101-disk-0.qcow2",
		"nfs:iso/debian.iso", "local:iso/", "local:iso/../images/101/x.raw", "local:iso/a.iso,media=disk", "local:iso/a b.iso", ""} {
		if err := p.AttachISO(context.Background(), ref, id); err == nil {
			t.Errorf("%q 不是 ISO 存储里的镜像，应拒绝", id)
		}
	}
	if _, sent := forms.Load(conf); sent {
		t.Fatal("被拒绝的不该发给 PVE")
	}
	if err := p.AttachISO(context.Background(), ref, "local:iso/debian-12.iso"); err != nil {
		t.Fatalf("正常的镜像应能挂: %v", err)
	}
	if f := formOf(forms, conf); f.Get("ide2") != "local:iso/debian-12.iso,media=cdrom" {
		t.Fatalf("发给 PVE 的参数不对: %v", f)
	}
	// ISO 存储改了名，跟着配置走
	p.cfgOverride["iso_storage"] = "nfs"
	if err := p.AttachISO(context.Background(), ref, "nfs:iso/debian-12.iso"); err != nil {
		t.Fatalf("配置了 iso_storage=nfs 应能挂 nfs 上的: %v", err)
	}
}

// 对照：救援 ISO 是站长在接入点里配的，放在别的存储也照样能进救援。
func TestProxmoxRescueISOOnOtherStorage(t *testing.T) {
	srv, _, forms := newPVEConsoleServer(t, true)
	defer srv.Close()
	p := newTestProxmox(srv.URL)
	p.cfgOverride["rescue_iso"] = "nfs:iso/systemrescue.iso"
	if _, err := p.EnterRescue(context.Background(), plugin.ResourceRef{ExternalID: "pve1/105"}); err != nil {
		t.Fatalf("EnterRescue: %v", err)
	}
	if f := formOf(forms, "POST /api2/json/nodes/pve1/qemu/105/config"); f.Get("boot") != "order=ide2;scsi0" {
		t.Fatalf("救援引导顺序不对: %v", f)
	}
}

func TestMofangNatDeleteMustBeOwn(t *testing.T) {
	var (
		mu       sync.Mutex
		deleted  []string
		listDown bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/login"):
			_, _ = io.WriteString(w, `"tok"`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/clouds/42/nat_acl":
			if listDown {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":11,"int_port":22,"ext_port":20022,"protocol":"tcp"}]}`)
		case r.Method == http.MethodDelete:
			u, _ := url.QueryUnescape(r.URL.RequestURI())
			deleted = append(deleted, u)
			_, _ = io.WriteString(w, `{}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	p := &mofangPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "username": "u", "password": "p"}}
	ref := plugin.ResourceRef{ExternalID: "42"}
	del := func(id string) error {
		_, err := p.RunAction(context.Background(), ref, mfActNatDelete, map[string]any{"acl_id": id})
		return err
	}
	if err := del("9001"); err == nil {
		t.Error("不在这台机器转发列表里的编号应拒绝")
	}
	mu.Lock()
	listDown = true
	mu.Unlock()
	if err := del("11"); err == nil {
		t.Error("转发列表读不出来应拒绝")
	}
	mu.Lock()
	if len(deleted) != 0 {
		t.Errorf("被拒绝的不该发给魔方云: %v", deleted)
	}
	listDown, deleted = false, nil
	mu.Unlock()
	if err := del("11"); err != nil {
		t.Fatalf("删自己的转发应成功: %v", err)
	}
	if len(deleted) != 1 || !strings.HasPrefix(deleted[0], "/v1/nat_acl/11?hostid=42") {
		t.Fatalf("发给魔方云的请求不对: %v", deleted)
	}
}
