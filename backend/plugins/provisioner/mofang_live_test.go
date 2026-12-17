//go:build mofanglive

package provisioner

// 线上联调（只在显式加 -tags mofanglive 时编译）：
//
//	MOFANG_BASE_URL=https://<面板域名>/<二级目录> MOFANG_TOKEN=... MOFANG_AREA=3 \
//	  go test -tags mofanglive -run TestMofangLive -v -count=1 ./plugins/provisioner/
//
// 铁律：**不执行任何删除**（DELETE 请求一律不发：不删实例、不删快照、不退出救援）。
// 流程：只读核对 → 创建一台最小配置 → 等开机 → IP/状态/指标 → 关机/开机 →
// 创建快照并列出 → 重置密码 → 重装 → 打印实例 id 交给人工删除。

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestMofangLive(t *testing.T) {
	base, tok, area := os.Getenv("MOFANG_BASE_URL"), os.Getenv("MOFANG_TOKEN"), os.Getenv("MOFANG_AREA")
	if base == "" || tok == "" {
		t.Skip("MOFANG_BASE_URL / MOFANG_TOKEN 未设置")
	}
	ctx := context.Background()
	p := (&mofangPlugin{}).WithConfig(map[string]string{"base_url": base, "access_token": tok, "region": area}).(*mofangPlugin)
	step := func(name string, f func() error) {
		t.Logf("==> %s", name)
		if err := f(); err != nil {
			t.Fatalf("%s 失败: %v", name, err)
		}
	}
	// 只读：区域 → 节点 → 镜像
	var nodeID int64
	step("节点列表（区域 "+area+"）", func() error {
		data, status, err := p.httpDo(ctx, http.MethodGet, "v1/nodes?list_type=all&area="+area, nil)
		if err != nil || status != 200 {
			return fmt.Errorf("http %d %v %s", status, err, truncate(data))
		}
		for _, n := range extractList(data) {
			if int64(anyToFloat(n["enable"])) == 1 && anyToStr(n["type"]) == "host" {
				nodeID = int64(anyToFloat(n["id"]))
				t.Logf("   节点 %d %s (area %v, cloud_num %v)", nodeID, anyToStr(n["name"]), n["area_id"], n["cloud_num"])
				break
			}
		}
		if nodeID == 0 {
			return fmt.Errorf("区域 %s 下没有启用的 host 节点", area)
		}
		return nil
	})
	p.cfgOverride["node"] = strconv.FormatInt(nodeID, 10)
	var osID string
	step("可用镜像", func() error {
		imgs, err := p.ListOSImages(ctx)
		if err != nil {
			return err
		}
		for _, im := range imgs {
			if strings.Contains(strings.ToLower(im.Name), "centos") || strings.Contains(strings.ToLower(im.Name), "debian") || strings.Contains(strings.ToLower(im.Name), "ubuntu") {
				osID = im.ID
				t.Logf("   选用镜像 %s %s (%s)", im.ID, im.Name, im.OS)
				break
			}
		}
		if osID == "" {
			return fmt.Errorf("没有 Linux 镜像: %+v", imgs)
		}
		return nil
	})
	// 创建（最小配置）
	osNum, _ := strconv.Atoi(osID)
	instanceNo := "INSLIVE" + time.Now().Format("0830150405")
	var res *plugin.ProvisionResult
	step("创建实例 "+instanceNo, func() error {
		var err error
		res, err = p.Provision(ctx, plugin.ProvisionRequest{
			InstanceNo: instanceNo,
			Specs:      map[string]any{"cpu": 1, "memory_gb": 1, "system_disk": 20, "bw": 1},
			Extra:      map[string]any{"os": osNum, "node": nodeID},
		})
		if err != nil {
			return err
		}
		t.Logf("   external_id=%s access=%v", res.ExternalID, redact(res.AccessInfo))
		return nil
	})
	ref := plugin.ResourceRef{InstanceNo: instanceNo, ExternalID: res.ExternalID}
	defer t.Logf("!!!! 联调实例未删除（按约定不执行删除）：魔方云实例 id=%s hostname=%s —— 请人工删除", res.ExternalID, instanceNo)

	waitStatus := func(want string, timeout time.Duration) error {
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			st, err := p.QueryStatus(ctx, ref)
			if err == nil {
				t.Logf("   status=%s task=%v", st.Status, st.Metrics["task_name"])
				if st.Status == want {
					return nil
				}
			}
			time.Sleep(10 * time.Second)
		}
		return fmt.Errorf("等待状态 %s 超时", want)
	}
	step("等待开机", func() error { return waitStatus("running", 6*time.Minute) })
	step("IP 列表", func() error {
		ips, err := p.ListIPs(ctx, ref)
		t.Logf("   ips=%+v", ips)
		return err
	})
	step("实时指标 + 流量曲线", func() error {
		st, err := p.QueryStatus(ctx, ref)
		if err != nil {
			return err
		}
		t.Logf("   metrics=%v", st.Metrics)
		pts, err := p.MetricsHistory(ctx, ref, plugin.TimeframeDay)
		t.Logf("   flow points=%d", len(pts))
		return err
	})
	step("关机 → 等 stopped", func() error {
		if err := p.Power(ctx, ref, plugin.PowerStop); err != nil {
			return err
		}
		return waitStatus("stopped", 3*time.Minute)
	})
	step("开机 → 等 running", func() error {
		if err := p.Power(ctx, ref, plugin.PowerStart); err != nil {
			return err
		}
		return waitStatus("running", 4*time.Minute)
	})
	step("创建快照 + 列表", func() error {
		if err := p.CreateSnapshot(ctx, ref, "live-"+instanceNo, ""); err != nil {
			return err
		}
		time.Sleep(15 * time.Second)
		snaps, err := p.ListSnapshots(ctx, ref)
		t.Logf("   snapshots=%+v", snaps)
		return err
	})
	step("防火墙规则列表（只读）", func() error {
		rules, err := p.ListFirewallRules(ctx, ref)
		t.Logf("   rules=%+v", rules)
		return err
	})
	step("VNC 地址", func() error {
		u, err := p.ConsoleURL(ctx, ref)
		t.Logf("   console=%s", redactURL(u))
		return err
	})
	step("重置密码", func() error {
		pw, err := p.ResetPassword(ctx, ref)
		t.Logf("   new password len=%d", len(pw))
		return err
	})
	step("重装（同镜像）", func() error {
		r, err := p.Reinstall(ctx, ref, osID, plugin.ProvisionRequest{})
		if err != nil {
			return err
		}
		t.Logf("   reinstall access=%v", redact(r.AccessInfo))
		return waitStatus("running", 8*time.Minute)
	})
}

func redact(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if strings.Contains(k, "pass") {
			out[k] = "***"
		} else {
			out[k] = v
		}
	}
	return out
}

func redactURL(u string) string {
	if i := strings.Index(u, "?"); i > 0 {
		return u[:i] + "?…"
	}
	return u
}

// TestMofangLiveContinue 在已存在的联调实例上补跑后半段（MOFANG_EXISTING_ID）。同样不发任何删除。
func TestMofangLiveContinue(t *testing.T) {
	base, tok, id := os.Getenv("MOFANG_BASE_URL"), os.Getenv("MOFANG_TOKEN"), os.Getenv("MOFANG_EXISTING_ID")
	if base == "" || tok == "" || id == "" {
		t.Skip("MOFANG_BASE_URL / MOFANG_TOKEN / MOFANG_EXISTING_ID 未设置")
	}
	ctx := context.Background()
	p := (&mofangPlugin{}).WithConfig(map[string]string{"base_url": base, "access_token": tok, "node": os.Getenv("MOFANG_NODE")}).(*mofangPlugin)
	ref := plugin.ResourceRef{InstanceNo: "INSLIVE-continue", ExternalID: id}
	step := func(name string, f func() error) {
		t.Logf("==> %s", name)
		if err := f(); err != nil {
			t.Errorf("%s 失败: %v", name, err)
		}
	}
	waitStatus := func(want string, timeout time.Duration) error {
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			st, err := p.QueryStatus(ctx, ref)
			if err == nil {
				t.Logf("   status=%s task=%v", st.Status, st.Metrics["task_name"])
				if st.Status == want {
					return nil
				}
			}
			time.Sleep(10 * time.Second)
		}
		return fmt.Errorf("等待状态 %s 超时", want)
	}
	onlyReinstall := os.Getenv("MOFANG_ONLY_REINSTALL") == "1"
	if !onlyReinstall {
		step("快照列表", func() error {
			snaps, err := p.ListSnapshots(ctx, ref)
			t.Logf("   snapshots=%+v", snaps)
			if err == nil && len(snaps) == 0 {
				return fmt.Errorf("联调创建的快照应在列表里")
			}
			return err
		})
		step("VNC 页面地址", func() error {
			u, err := p.ConsoleURL(ctx, ref)
			t.Logf("   console=%s", redactURL(u))
			if err == nil && !strings.HasPrefix(u, "http") {
				return fmt.Errorf("不是 http(s) 地址: %s", u)
			}
			return err
		})
		step("重置密码", func() error {
			pw, err := p.ResetPassword(ctx, ref)
			t.Logf("   new password len=%d", len(pw))
			if err != nil {
				return err
			}
			return waitStatus("running", 3*time.Minute)
		})
	}
	var osID string
	step("可用镜像", func() error {
		imgs, err := p.ListOSImages(ctx)
		if err != nil {
			return err
		}
		for _, im := range imgs {
			if strings.Contains(strings.ToLower(im.Name), "centos") {
				osID = im.ID
				break
			}
		}
		if osID == "" {
			return fmt.Errorf("没有 CentOS 镜像")
		}
		return nil
	})
	step("重装（同镜像）→ 等 running", func() error {
		r, err := p.Reinstall(ctx, ref, osID, plugin.ProvisionRequest{})
		if err != nil {
			return err
		}
		t.Logf("   reinstall access=%v", redact(r.AccessInfo))
		return waitStatus("running", 10*time.Minute)
	})
	step("重装后 IP 与状态", func() error {
		ips, err := p.ListIPs(ctx, ref)
		t.Logf("   ips=%+v", ips)
		return err
	})
	t.Logf("!!!! 联调实例未删除（按约定不执行删除）：魔方云实例 id=%s —— 请人工删除（快照也请一并删）", id)
}

// TestMofangLiveDelete 只删联调机：id、hostname、主 IP 三者必须同时对上，任一不符立刻停。
// 顺序：先删该实例的快照（只删 remarks 以 live- 开头的），再删实例（force=0 进回收站，
// 可在面板恢复；MOFANG_FORCE=1 才彻底删除）。删后核对：详情 404/recycle，且按 hostname 搜不到活的实例。
func TestMofangLiveDelete(t *testing.T) {
	base, tok := os.Getenv("MOFANG_BASE_URL"), os.Getenv("MOFANG_TOKEN")
	id, host, ip := os.Getenv("MOFANG_DELETE_ID"), os.Getenv("MOFANG_DELETE_HOSTNAME"), os.Getenv("MOFANG_DELETE_IP")
	if base == "" || tok == "" || id == "" || host == "" || ip == "" {
		t.Skip("MOFANG_DELETE_ID / MOFANG_DELETE_HOSTNAME / MOFANG_DELETE_IP 必须同时给出")
	}
	if !strings.HasPrefix(host, "INSLIVE") {
		t.Fatalf("只允许删除联调机（hostname 以 INSLIVE 开头），收到 %q", host)
	}
	ctx := context.Background()
	p := (&mofangPlugin{}).WithConfig(map[string]string{"base_url": base, "access_token": tok}).(*mofangPlugin)
	d := p.detail(ctx, id)
	if d == nil {
		t.Fatalf("读不到实例 %s 详情，停止", id)
	}
	gotHost, gotIP := anyToStr(d["hostname"]), anyToStr(d["mainip"])
	t.Logf("核对: id=%s hostname=%s mainip=%s node=%v create_time=%v", id, gotHost, gotIP, d["node_name"], d["create_time"])
	if gotHost != host || gotIP != ip {
		t.Fatalf("身份核对失败：期望 hostname=%s ip=%s，实际 hostname=%s ip=%s —— 不删", host, ip, gotHost, gotIP)
	}
	ref := plugin.ResourceRef{InstanceNo: host, ExternalID: id}
	// 快照：只删 live- 前缀的
	snaps, err := p.ListSnapshots(ctx, ref)
	if err != nil {
		t.Fatalf("快照列表失败: %v", err)
	}
	for _, s := range snaps {
		if !strings.HasPrefix(s.Description, "live-") {
			t.Logf("跳过非联调快照 %s (%s)", s.Name, s.Description)
			continue
		}
		if err := p.DeleteSnapshot(ctx, ref, s.Name); err != nil {
			t.Fatalf("删快照 %s 失败: %v", s.Name, err)
		}
		t.Logf("已提交删除快照 %s (%s)", s.Name, s.Description)
	}
	time.Sleep(5 * time.Second)
	force := 0
	if os.Getenv("MOFANG_FORCE") == "1" {
		force = 1
	}
	data, status, err := p.httpDo(ctx, http.MethodDelete, "v1/clouds/"+id, map[string]any{"force": force})
	if err != nil || status < 200 || status >= 300 {
		t.Fatalf("删实例失败: http %d %v %s", status, err, truncate(data))
	}
	t.Logf("已提交删除实例 %s (force=%d) resp=%s", id, force, truncate(data))
	// 核对
	time.Sleep(8 * time.Second)
	st, err := p.QueryStatus(ctx, ref)
	t.Logf("删除后状态: %+v err=%v", st, err)
	q, status, _ := p.httpDo(ctx, http.MethodGet, "v1/clouds?search="+host+"&per_page=5", nil)
	alive := 0
	for _, it := range extractList(q) {
		if anyToStr(it["hostname"]) == host && anyToStr(it["status"]) != "recycle" {
			alive++
		}
	}
	t.Logf("按 hostname 搜索: http %d, 仍在运行的同名实例=%d", status, alive)
	if alive > 0 && force == 1 {
		t.Fatalf("删除后仍能搜到运行中的实例")
	}
}
