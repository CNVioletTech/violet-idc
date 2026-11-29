//go:build pvecloudlive

package provisioner

// 真环境联调（对生产 PVE Cloud）：
//   PVECLOUD_BASE_URL=https://pve.example.com PVECLOUD_API_KEY_FILE=/path/key \
//   PVECLOUD_USER_ID=<可选> PVECLOUD_IP_POOL=<可选> \
//   go test -tags pvecloudlive -run TestPvecloudLive -v -timeout 40m ./plugins/provisioner/
// 会真开一台最小 KVM（classic 网络），跑完退订并 DELETE 清理。

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestPvecloudLive(t *testing.T) {
	base := strings.TrimSpace(os.Getenv("PVECLOUD_BASE_URL"))
	keyFile := os.Getenv("PVECLOUD_API_KEY_FILE")
	if base == "" || keyFile == "" {
		t.Skip("PVECLOUD_BASE_URL / PVECLOUD_API_KEY_FILE 未设置")
	}
	kb, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(string(kb))
	ctx := context.Background()

	cfg := map[string]string{"base_url": base, "api_key": key, "per_customer": "false"}
	p := (&pvecloudPlugin{}).WithConfig(cfg).(*pvecloudPlugin)

	// 归属用户：环境变量优先，否则取用户列表第一个 admin
	uid := strings.TrimSpace(os.Getenv("PVECLOUD_USER_ID"))
	if uid == "" {
		var users []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			Role     string `json:"role"`
		}
		if err := p.get(ctx, "/api/v1/users?pageSize=50", &users); err != nil {
			t.Fatalf("list users: %v", err)
		}
		for _, u := range users {
			if u.Role == "admin" {
				uid = u.ID
				t.Logf("归属用户 %s (%s)", u.Username, u.ID)
				break
			}
		}
		if uid == "" && len(users) > 0 {
			uid = users[0].ID
		}
	}
	if uid == "" {
		t.Fatal("拿不到归属用户")
	}
	cfg["default_user_id"] = uid
	p = (&pvecloudPlugin{}).WithConfig(cfg).(*pvecloudPlugin)

	// 远程下拉
	for _, f := range []string{"region", "node", "ip_pool"} {
		opts, err := p.Options(ctx, f, map[string]string{})
		if err != nil {
			t.Fatalf("Options(%s): %v", f, err)
		}
		t.Logf("Options(%s): %d 项 %v", f, len(opts), first(opts, 3))
	}
	pool := strings.TrimSpace(os.Getenv("PVECLOUD_IP_POOL"))
	if pool == "" {
		opts, _ := p.Options(ctx, "ip_pool", nil)
		if len(opts) > 0 {
			pool = opts[0].Value
		}
	}

	// 镜像：挑一个 KVM 模板（优先 debian）
	imgs, err := p.ListOSImages(ctx)
	if err != nil {
		t.Fatalf("ListOSImages: %v", err)
	}
	var osID string
	for _, im := range imgs {
		t.Logf("镜像 %s | %s | %s", im.ID, im.Name, im.OS)
		if osID == "" || strings.Contains(strings.ToLower(im.Name), "debian") {
			osID = im.ID
		}
	}
	if osID == "" {
		t.Fatal("没有可用镜像")
	}

	no := "SMTLIVE" + time.Now().Format("0102150405")
	req := plugin.ProvisionRequest{
		OrderID: 1, TenantID: 1, ProductID: 1, InstanceNo: no, BillingCycle: "monthly",
		Specs: map[string]any{"cpu": 1, "memory_gb": 1, "system_disk": 10, "bw": 10, "ip_num": 1, "os": osID, "password": "Smt-Live-2026!x"},
		Extra: map[string]any{"network_type": "classic", "ip_pool": pool, "retention_days": "0", "hostname_prefix": "smt-"},
	}
	res, err := p.Provision(ctx, req)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	t.Logf("Provision → external_id=%s status=%s taskid=%v", res.ExternalID, res.Status, res.AccessInfo["taskid"])
	ref := plugin.ResourceRef{InstanceID: 0, InstanceNo: no, ExternalID: res.ExternalID}

	// 兜底清理
	defer func() {
		if _, code, err := p.do(ctx, http.MethodDelete, "/api/v1/instances/"+res.ExternalID, nil, ""); err != nil {
			t.Logf("清理 DELETE: http %d %v", code, err)
		} else {
			t.Logf("清理 DELETE: http %d", code)
		}
	}()

	// 幂等：同 InstanceNo 再开一次应返回同 id
	if res2, err := p.Provision(ctx, req); err != nil {
		t.Errorf("Provision 二次: %v", err)
	} else if res2.ExternalID != res.ExternalID {
		t.Errorf("Provision 不幂等: %s vs %s", res.ExternalID, res2.ExternalID)
	}

	// 轮询任务
	taskID := anyToStr(res.AccessInfo["taskid"])
	deadline := time.Now().Add(15 * time.Minute)
	var info *plugin.InstanceInfo
	for {
		done, in, err := p.progressWithTask(ctx, ref, taskID)
		if err != nil {
			t.Fatalf("开通失败: %v", err)
		}
		if done {
			info = in
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("开通超时")
		}
		time.Sleep(15 * time.Second)
	}
	t.Logf("就绪: power=%s access=%v node=%s", info.PowerStatus, info.Access, info.Node)
	if anyToStr(info.Access[plugin.AccessMainIP]) == "" {
		t.Errorf("就绪但没有 main_ip")
	}

	d, err := p.Describe(ctx, ref)
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	t.Logf("Describe: access=%v os=%s node=%s cpu=%d mem=%d disk=%d power=%s", d.Access, d.OSName, d.Node, d.CPU, d.MemoryMB, d.DiskGB, d.PowerStatus)
	st, err := p.QueryStatus(ctx, ref)
	if err != nil {
		t.Fatalf("QueryStatus: %v", err)
	}
	t.Logf("QueryStatus: %s %v", st.Status, st.Metrics)

	// 电源
	for _, act := range []string{plugin.PowerStop, plugin.PowerStart} {
		if err := p.Power(ctx, ref, act); err != nil {
			t.Errorf("Power(%s): %v", act, err)
		}
		time.Sleep(20 * time.Second)
		if d2, err := p.Describe(ctx, ref); err == nil {
			t.Logf("Power(%s) 后 power=%s", act, d2.PowerStatus)
		}
	}

	// 控制台目标
	if ct, err := p.ConsoleTarget(ctx, ref); err != nil {
		t.Errorf("ConsoleTarget: %v", err)
	} else {
		t.Logf("ConsoleTarget: url=%s subprotocols=%v password=%t title=%s", maskQuery(ct.URL), ct.Subprotocols, ct.Password != "", ct.Title)
	}

	// 曲线与快照（非致命）
	if pts, err := p.MetricsHistory(ctx, ref, plugin.TimeframeHour); err != nil {
		t.Logf("MetricsHistory: %v", err)
	} else {
		t.Logf("MetricsHistory: %d 点", len(pts))
	}
	if err := p.CreateSnapshot(ctx, ref, "smtlive", "联调"); err != nil {
		t.Logf("CreateSnapshot: %v", err)
	} else {
		time.Sleep(10 * time.Second)
		snaps, err := p.ListSnapshots(ctx, ref)
		t.Logf("ListSnapshots: %d %v", len(snaps), err)
		if err := p.DeleteSnapshot(ctx, ref, "smtlive"); err != nil {
			t.Logf("DeleteSnapshot: %v", err)
		}
	}

	// 生命周期
	if err := p.Suspend(ctx, ref, "live"); err != nil {
		t.Errorf("Suspend: %v", err)
	}
	time.Sleep(10 * time.Second)
	if st, err := p.QueryStatus(ctx, ref); err == nil {
		t.Logf("Suspend 后: %s", st.Status)
	}
	if err := p.Unsuspend(ctx, ref); err != nil {
		t.Errorf("Unsuspend: %v", err)
	}
	time.Sleep(10 * time.Second)
	if err := p.Terminate(ctx, ref, "live"); err != nil {
		t.Errorf("Terminate: %v", err)
	}
	if err := p.Terminate(ctx, ref, "live again"); err != nil {
		t.Errorf("Terminate 二次(幂等): %v", err)
	}
	if st, err := p.QueryStatus(ctx, ref); err == nil {
		t.Logf("Terminate 后: %s", st.Status)
	}
}

func first(o []plugin.Option, n int) []plugin.Option {
	if len(o) > n {
		return o[:n]
	}
	return o
}

func maskQuery(u string) string {
	if i := strings.Index(u, "?"); i > 0 {
		return u[:i] + "?…"
	}
	return fmt.Sprint(u)
}
