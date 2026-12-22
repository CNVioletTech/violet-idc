package provisioner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// fakeMofang 按魔方云 APIDOC 模拟接口：login 发 token，其余接口校验 access-token 并记录 (method path body)。
type fakeMofang struct {
	t     *testing.T
	mu    sync.Mutex
	calls []string
	body  map[string]map[string]any
	resp  map[string]any // "METHOD path[?query]" → 响应体
	fail  string         // 这个 "METHOD path[?query]" 回 http 500（模拟上游出错）
}

func (f *fakeMofang) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		key += "?" + r.URL.RawQuery
	}
	if r.URL.Path == "/v1/login" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`"tok-1"`)) // 文档：登录返回裸字符串 token
		return
	}
	if r.Header.Get("access-token") != "tok-1" {
		w.WriteHeader(401)
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, key)
	var b map[string]any
	_ = json.Unmarshal(raw, &b)
	if f.body == nil {
		f.body = map[string]map[string]any{}
	}
	f.body[key] = b
	resp, ok := f.resp[key]
	fail := f.fail != "" && f.fail == key
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if fail {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"error":"上游出错"}`))
		return
	}
	if !ok {
		_, _ = w.Write([]byte(`{}`))
		return
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func newFakeMofang(t *testing.T, resp map[string]any) (*fakeMofang, *mofangPlugin) {
	f := &fakeMofang{t: t, resp: resp}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	p := (&mofangPlugin{}).WithConfig(map[string]string{
		"base_url": srv.URL, "username": "u", "password": "p", "node": "7", "region": "3",
	}).(*mofangPlugin)
	return f, p
}

func (f *fakeMofang) has(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

var detail2015 = map[string]any{
	"id": 42, "mainip": "203.0.113.139", "osuser": "root", "rootpassword": "Abc123!!", "port": 2300, "status": "on",
	"user_id": 7, "type": "host", "security": 0,
	"disk":    []map[string]any{{"id": 5, "type": "data"}, {"id": 3, "type": "system"}},
	"network": []map[string]any{{"id": 2001, "ipaddress": []map[string]any{{"ipaddress": "203.0.113.139", "gateway": "203.0.113.254"}}}},
}

func TestMofangPowerAndConsole(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{
		"POST /v1/clouds/42/vnc": map[string]any{"vnc_url": "wss://x/vnc", "vnc_url_http": "http://x/vnc", "vnc_url_https": "https://x/vnc"},
	})
	ref := plugin.ResourceRef{ExternalID: "42", InstanceNo: "INS1"}
	for action, verb := range map[string]string{
		plugin.PowerStart: "on", plugin.PowerStop: "off", plugin.PowerReboot: "reboot",
		plugin.PowerHardStop: "hardoff", plugin.PowerHardReboot: "hard_reboot",
	} {
		if err := p.Power(context.Background(), ref, action); err != nil {
			t.Fatalf("power %s: %v", action, err)
		}
		if !f.has("POST /v1/clouds/42/" + verb) {
			t.Fatalf("power %s 应调用 clouds/42/%s，实际 %v", action, verb, f.calls)
		}
	}
	if err := p.Power(context.Background(), ref, "hibernate"); err == nil {
		t.Fatal("未知电源动作应报错")
	}
	if !p.SupportsHardPower() {
		t.Fatal("魔方云应声明支持硬电源")
	}
	// 即使面板返回了外部页面地址（vnc_url_https），也必须走 wss 裸流 + 平台代理——
	// 把 https 页面交给浏览器会暴露魔方云面板域名
	target, err := p.ConsoleTarget(context.Background(), ref)
	if err != nil || target.URL != "wss://x/vnc" {
		t.Fatalf("console: target=%+v err=%v（应取 vnc_url 而不是外部页面）", target, err)
	}
}

func TestMofangConsoleTarget(t *testing.T) {
	_, p := newFakeMofang(t, map[string]any{"POST /v1/clouds/42/vnc": map[string]any{
		"vnc_url": "wss://x/cloud_ws11?token=abc", "token": "abc", "vnc_pass": "vp", "password": "P@ss/1"}})
	target, err := p.ConsoleTarget(context.Background(), plugin.ResourceRef{ExternalID: "42"})
	if err != nil || target.URL != "wss://x/cloud_ws11?token=abc" || target.Password != "vp" {
		t.Fatalf("console target: %+v %v", target, err)
	}
	if len(target.Subprotocols) != 1 || target.Subprotocols[0] != "binary" {
		t.Fatalf("应声明 binary 子协议: %+v", target.Subprotocols)
	}
	if strings.Contains(target.URL, "novnc") {
		t.Fatalf("不能再指向面板 novnc 页面: %q", target.URL)
	}
	// 没回 wss 地址 → 判失败，绝不退回面板外链
	_, p2 := newFakeMofang(t, map[string]any{"POST /v1/clouds/42/vnc": map[string]any{
		"vnc_url_https": "https://x/vnc", "token": "abc"}})
	if _, err := p2.ConsoleTarget(context.Background(), plugin.ResourceRef{ExternalID: "42"}); err == nil {
		t.Fatal("缺 wss 地址时应报错而不是退回外部页面")
	}
}

func TestMofangSnapshotsAndBackups(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{
		"GET /v1/clouds/42/snapshots?per_page=999&type=snap": map[string]any{
			"data": []map[string]any{{"id": 9, "remarks": "before-upgrade", "status": 1, "create_time": "2026-08-30 10:00:00"}, {"id": 10, "name": "snap-x", "status": 0}},
			"meta": map[string]any{"total": 2},
		},
		"GET /v1/clouds/42/snapshots?per_page=999&type=backup": map[string]any{
			"data": []map[string]any{{"id": 77, "remarks": "nightly", "status": "1", "size": "2"}}, // 线上 size/status 是字符串
		},
		"GET /v1/clouds/42": detail2015,
	})
	ref := plugin.ResourceRef{ExternalID: "42", InstanceNo: "INS1"}
	snaps, err := p.ListSnapshots(context.Background(), ref)
	if err != nil || len(snaps) != 2 {
		t.Fatalf("snapshots: %v %v", snaps, err)
	}
	if snaps[0].Name != "9" || snaps[0].Description != "before-upgrade" || snaps[0].CreatedAt == 0 {
		t.Fatalf("快照应以数字 id 作标识、remarks 作描述、时间已解析: %+v", snaps[0])
	}
	if !strings.Contains(snaps[1].Description, "创建中") {
		t.Fatalf("status=0 的快照应标注创建中: %+v", snaps[1])
	}
	if err := p.CreateSnapshot(context.Background(), ref, "s1", ""); err != nil {
		t.Fatal(err)
	}
	if !f.has("POST /v1/disks/3/snapshots?hostid=42") {
		t.Fatalf("创建快照应挂在系统盘(id=3)上且带 hostid query，实际 %v", f.calls)
	}
	if b := f.body["POST /v1/disks/3/snapshots?hostid=42"]; b["type"] != "snap" || b["name"] != "s1" {
		t.Fatalf("创建快照 body 不对: %v", b)
	}
	if err := p.RollbackSnapshot(context.Background(), ref, "9"); err != nil || !f.has("POST /v1/snapshots/9/restore?hostid=42") {
		t.Fatalf("restore: err=%v calls=%v", err, f.calls)
	}
	if err := p.DeleteSnapshot(context.Background(), ref, "abc"); err == nil {
		t.Fatal("非数字快照标识应拒绝")
	}
	if err := p.DeleteSnapshot(context.Background(), ref, "9"); err != nil || !f.has("DELETE /v1/snapshots/9?hostid=42") {
		t.Fatalf("delete: err=%v calls=%v", err, f.calls)
	}
	bks, err := p.ListBackups(context.Background(), ref)
	if err != nil || len(bks) != 1 || bks[0].ID != "77" || bks[0].SizeBytes != 2<<30 || bks[0].Note != "nightly" {
		t.Fatalf("backups（size 单位 G）: %+v %v", bks, err)
	}
	if err := p.CreateBackup(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	if b := f.body["POST /v1/disks/3/snapshots?hostid=42"]; b["type"] != "backup" {
		t.Fatalf("创建备份 type 应为 backup: %v", b)
	}
}

func TestMofangReinstallAndImages(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{
		// 文档：node_images?type=node&id= 返回镜像组套镜像
		"GET /v1/node_images?type=node&id=7": []map[string]any{
			{"id": 1, "name": "Windows", "image": []map[string]any{{"id": 8, "name": "Windows-2019", "image_group_id": 1}}},
			{"id": 2, "name": "CentOS", "image": []map[string]any{{"id": 60, "name": "CentOS-7.9", "image_group_id": 2}, {"id": 0, "name": "bad"}}},
		},
		"PUT /v1/clouds/42/reinstall": map[string]any{"taskid": 99, "user": "administrator", "password": "Srv#Pass1", "port": 33890},
	})
	imgs, err := p.ListOSImages(context.Background())
	if err != nil || len(imgs) != 2 || imgs[0].ID != "8" || imgs[0].OS != "Windows" || imgs[1].ID != "60" {
		t.Fatalf("images 应展开镜像组: %+v %v", imgs, err)
	}
	ref := plugin.ResourceRef{ExternalID: "42", InstanceNo: "INS1"}
	res, err := p.Reinstall(context.Background(), ref, "8", plugin.ProvisionRequest{Extra: map[string]any{"os_type": "windows"}})
	if err != nil {
		t.Fatal(err)
	}
	b := f.body["PUT /v1/clouds/42/reinstall"]
	if b == nil || b["os"] != float64(8) || b["password_type"] != float64(0) || b["port"] != float64(3389) || b["format_data_disk"] != float64(0) {
		t.Fatalf("reinstall body 与文档不一致: %v", b)
	}
	if res.AccessInfo["password"] != "Srv#Pass1" || res.AccessInfo["username"] != "administrator" || res.AccessInfo["port"] != 33890 {
		t.Fatalf("应采用渠道返回的账号/密码/随机端口: %v", res.AccessInfo)
	}
	if _, err := p.Reinstall(context.Background(), ref, "ubuntu", plugin.ProvisionRequest{}); err == nil {
		t.Fatal("非数字镜像 id 应拒绝")
	}
}

func TestMofangProvisionBodyMatchesDoc(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{
		"POST /v1/clouds":    map[string]any{"num": 1, "id": 501, "taskid": 1234, "security_group": 88},
		"GET /v1/clouds/501": detail2015,
	})
	res, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "INS1788000",
		Specs:      map[string]any{"cpu": 2, "memory_gb": 4, "system_disk": 40, "bw": 5, "flow": 1000},
		Extra:      map[string]any{"os": 12, "node": 7, "region": 3, "snap_num": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	b := f.body["POST /v1/clouds"]
	want := map[string]any{"cpu": 2.0, "memory": 4096.0, "os": 12.0, "hostname": "INS1788000", "num": 1.0, "client": 1.0,
		"network_type": "normal", "node": 7.0, "area": 3.0, "system_disk_size": 40.0, "in_bw": 5.0, "out_bw": 5.0,
		"traffic_quota": 1000.0, "ip_num": 1.0, "snap_num": 2.0}
	for k, v := range want {
		if b[k] != v {
			t.Errorf("create body[%s]=%v want %v", k, b[k], v)
		}
	}
	for _, k := range []string{"bw", "system_disk", "flow", "region", "password_type", "port"} {
		if _, ok := b[k]; ok {
			t.Errorf("create body 不应含文档外的字段 %q", k)
		}
	}
	if pw, _ := b["rootpass"].(string); len(pw) != 16 {
		t.Errorf("rootpass 应为 16 位随机密码: %q", pw)
	}
	if res.ExternalID != "501" || res.AccessInfo["mainip"] != "203.0.113.139" || res.AccessInfo["password"] != "Abc123!!" ||
		res.AccessInfo["username"] != "root" || res.AccessInfo["port"] != 2300 || res.AccessInfo["security_group"] != int64(88) {
		t.Fatalf("创建后应从详情补齐 access_info: %+v", res)
	}
}

func TestMofangProvisionCustomerParamsAndDefaults(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{"POST /v1/clouds": map[string]any{"num": 1, "id": 900}})
	_, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "INS9",
		Specs:      map[string]any{"cpu": 1, "memory_gb": 1, "hostname": "my-host", "password": "Abc12345"},
		Extra:      map[string]any{"os": 12, "node": 7, "system_disk_size": 60, "data_disk_size": 100, "in_bw": 10, "out_bw": 20, "ip_num": 2, "snap_num": 3, "hostname_prefix": "hk-", "client": 5, "network_type": "vpc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	b := f.body["POST /v1/clouds"]
	for k, v := range map[string]any{"hostname": "my-host", "rootpass": "Abc12345", "system_disk_size": 60.0, "data_disk_size": 100.0,
		"in_bw": 10.0, "out_bw": 20.0, "ip_num": 2.0, "snap_num": 3.0, "client": 5.0, "network_type": "vpc"} {
		if b[k] != v {
			t.Errorf("create body[%s]=%v want %v", k, b[k], v)
		}
	}
	// 没填主机名 → 前缀 + 实例编号；密码不合规 → 拒绝
	_, err = p.Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "INS10",
		Specs: map[string]any{"cpu": 1, "memory_gb": 1}, Extra: map[string]any{"os": 12, "hostname_prefix": "hk-"}})
	if err != nil || f.body["POST /v1/clouds"]["hostname"] != "hk-INS10" {
		t.Fatalf("hostname 应为 前缀+编号: %v %v", f.body["POST /v1/clouds"]["hostname"], err)
	}
	if _, err := p.Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "INS11",
		Specs: map[string]any{"cpu": 1, "memory_gb": 1, "password": "weak"}, Extra: map[string]any{"os": 12}}); err == nil {
		t.Fatal("不合规的客户密码应拒绝")
	}
}

func TestMofangProvisionIDArray(t *testing.T) {
	_, p := newFakeMofang(t, map[string]any{"POST /v1/clouds": map[string]any{"num": 1, "id": []int{777}}})
	res, err := p.Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: "INS2",
		Specs: map[string]any{"cpu": 1, "memory_gb": 1}, Extra: map[string]any{"os": 12}})
	if err != nil || res.ExternalID != "777" {
		t.Fatalf("id 为数组时应取第一个: %+v %v", res, err)
	}
}

func TestMofangIPsResetPasswordRescue(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{
		"GET /v1/clouds/42/ip": map[string]any{"network_type": "normal",
			"public_ip": []map[string]any{{"id": 259, "ip": "203.0.113.139"}, {"id": 260, "ip": "203.0.113.140"}}},
		"GET /v1/clouds/42":          detail2015,
		"PUT /v1/clouds/42/password": map[string]any{"taskid": 5},
		"POST /v1/clouds/42/rescue":  map[string]any{"taskid": 6},
	})
	ref := plugin.ResourceRef{ExternalID: "42", InstanceNo: "INS1"}
	ips, err := p.ListIPs(context.Background(), ref)
	if err != nil || len(ips) != 2 || !ips[0].Primary || ips[0].Gateway != "203.0.113.254" || ips[1].Primary {
		t.Fatalf("ips: %+v %v", ips, err)
	}
	if err := p.AttachIP(context.Background(), ref, plugin.IPAddress{IP: "9.9.9.9"}); err == nil {
		t.Fatal("魔方云按数量分配 IP，Attach 应判不支持")
	}
	pw, err := p.ResetPassword(context.Background(), ref)
	if err != nil || len(pw) != 16 {
		t.Fatalf("reset password: %q %v", pw, err)
	}
	if b := f.body["PUT /v1/clouds/42/password"]; b["password"] != pw || b["password_type"] != float64(0) {
		t.Fatalf("reset body: %v", b)
	}
	tmp, err := p.EnterRescue(context.Background(), ref)
	if err != nil || len(tmp) != 16 {
		t.Fatalf("rescue: %q %v", tmp, err)
	}
	if b := f.body["POST /v1/clouds/42/rescue"]; b["type"] != float64(0) || b["temp_pass"] != tmp {
		t.Fatalf("rescue body: %v", b)
	}
	if err := p.ExitRescue(context.Background(), ref); err != nil || !f.has("DELETE /v1/clouds/42/rescue") {
		t.Fatalf("exit rescue: %v %v", err, f.calls)
	}
}

func TestMofangMetricsAndStatus(t *testing.T) {
	cases := map[string]string{"on": "running", "wait_reboot": "running", "paused": "running", "off": "stopped",
		"suspend": "suspended", "task": "operating", "hot_migrate": "operating", "recycle": "terminated", "": "unknown"}
	for in, want := range cases {
		if got := mofangStatus(in); got != want {
			t.Errorf("status %q → %q, want %q", in, got, want)
		}
	}
	f, p := newFakeMofang(t, map[string]any{
		"GET /v1/clouds/1/status":   map[string]any{"status": "task", "task": "reinstall", "task_name": "重装"},
		"POST /v1/clouds/real_data": []map[string]any{{"id": 1, "cpu_usage": 3.5, "memory_usage": 20.0, "memory_total": "15.61GB"}},
	})
	st, err := p.QueryStatus(context.Background(), plugin.ResourceRef{ExternalID: "1"})
	if err != nil || st.Status != "operating" || st.Metrics["cpu_usage"] != 3.5 || st.Metrics["task"] != "reinstall" {
		t.Fatalf("QueryStatus 应映射状态并并入 real_data: %+v %v", st, err)
	}
	if b := f.body["POST /v1/clouds/real_data"]; b == nil {
		t.Fatal("应调用 real_data")
	}
	f.mu.Lock()
	for k := range f.resp {
		if strings.HasPrefix(k, "GET /v1/clouds/1/flow_data") {
			delete(f.resp, k)
		}
	}
	f.mu.Unlock()
	// flow_data 的 query 含时间戳，匹配不了固定 key：用 handler 的默认 {} 走空列表路径即可验证不报错；
	// 解析逻辑单独验证。
	pts, err := p.MetricsHistory(context.Background(), plugin.ResourceRef{ExternalID: "1"}, plugin.TimeframeDay)
	if err != nil || len(pts) != 0 {
		t.Fatalf("空 flow_data 应返回空序列: %v %v", pts, err)
	}
	if ts := parseMofangTime("2026-08-29 18:00:00"); ts == 0 {
		t.Fatal("flow_data 的 time 格式应能解析")
	}
}

func TestMofangFirewallViaSecurityGroup(t *testing.T) {
	noSG := map[string]any{}
	for k, v := range detail2015 {
		noSG[k] = v
	}
	f, p := newFakeMofang(t, map[string]any{
		"GET /v1/clouds/42":        noSG,
		"POST /v1/security_groups": map[string]any{"id": 55},
		"GET /v1/security_groups/55/rules?list_type=all&per_page=999": map[string]any{"data": []map[string]any{
			{"id": 901, "direction": "in", "protocol": "tcp", "port": "22", "ip": "0.0.0.0/0", "description": "ssh"},
			{"id": 902, "direction": "in", "protocol": "all_udp", "port": "1-65535", "ip": "10.0.0.0/8"},
		}},
	})
	ref := plugin.ResourceRef{ExternalID: "42", InstanceNo: "INS1"}
	rules, err := p.ListFirewallRules(context.Background(), ref)
	if err != nil || len(rules) != 0 {
		t.Fatalf("没有安全组时列表应为空且不创建: %+v %v", rules, err)
	}
	if f.has("POST /v1/security_groups") {
		t.Fatal("只读列表不该创建安全组")
	}
	if err := p.AddFirewallRule(context.Background(), ref, plugin.FirewallRule{Type: "in", Proto: "tcp", DPort: "22", Source: "0.0.0.0/0", Comment: "ssh", Action: "ACCEPT"}); err != nil {
		t.Fatal(err)
	}
	if b := f.body["POST /v1/security_groups"]; b == nil || b["hostid"] != "42" || b["uid"] != float64(7) || b["create_default_rule"] != float64(0) {
		t.Fatalf("添加规则前应按实例建安全组并关联: %v", b)
	}
	if b := f.body["POST /v1/security_groups/55/rules"]; b == nil || b["direction"] != "in" || b["protocol"] != "tcp" || b["port"] != "22" || b["ip"] != "0.0.0.0/0" {
		t.Fatalf("规则 body 与文档不一致: %v", b)
	}
	if err := p.AddFirewallRule(context.Background(), ref, plugin.FirewallRule{Type: "in", Action: "DROP"}); err == nil {
		t.Fatal("加强版安全组只有放行规则，DROP 应拒绝")
	}
	// 关联之后详情里 security=55
	f.mu.Lock()
	withSG := map[string]any{}
	for k, v := range detail2015 {
		withSG[k] = v
	}
	withSG["security"] = 55
	f.resp["GET /v1/clouds/42"] = withSG
	f.mu.Unlock()
	rules, err = p.ListFirewallRules(context.Background(), ref)
	if err != nil || len(rules) != 2 || rules[0].Pos != 901 || rules[0].Proto != "tcp" || rules[0].DPort != "22" || rules[1].Proto != "udp" || rules[1].Source != "10.0.0.0/8" {
		t.Fatalf("rules: %+v %v", rules, err)
	}
	if err := p.DeleteFirewallRule(context.Background(), ref, 901); err != nil || !f.has("DELETE /v1/security_group_rules/901") {
		t.Fatalf("delete rule: %v %v", err, f.calls)
	}
}

func TestMofangPasswordComplexity(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		pw := mofangPassword()
		if len(pw) != 16 || seen[pw] {
			t.Fatalf("密码长度/重复异常: %q", pw)
		}
		seen[pw] = true
		var up, lo, di, sy bool
		for _, r := range pw {
			switch {
			case r >= 'A' && r <= 'Z':
				up = true
			case r >= 'a' && r <= 'z':
				lo = true
			case r >= '0' && r <= '9':
				di = true
			default:
				sy = true
			}
		}
		if !(up && lo && di && sy) {
			t.Fatalf("密码应含大小写字母、数字、符号: %q", pw)
		}
		// 魔方云白名单：~!@#$&*()_-+=|{}[];:<>?,./ ；且不能以 / 开头，首字符这里固定为字母
		for _, r := range pw {
			if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || strings.ContainsRune("~!@#$&*()_-+=|{}[];:<>?,./", r)) {
				t.Fatalf("密码含魔方云不允许的字符 %q: %q", r, pw)
			}
		}
		if c := pw[0]; !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			t.Fatalf("密码首字符应为字母: %q", pw)
		}
	}
}

// 向导里的可选项以档位编号存进规格：网络类型 1/2、快照/备份 -1/0/n、盘性能 1/2/3，插件要翻译成魔方云字段。
func TestMofangProvisionOptionalSpecMapping(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{"POST /v1/clouds": map[string]any{"num": 1, "id": 901}})
	_, err := p.Provision(context.Background(), plugin.ProvisionRequest{
		InstanceNo: "INS11",
		Specs:      map[string]any{"cpu": 2, "memory_gb": 4, "network_type": "2", "snap_num": "-1", "backup_num": "3", "system_disk_perf": "2", "data_disk_perf": "1"},
		Extra:      map[string]any{"os": 12, "network_type": "normal", "snap_num": 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	b := f.body["POST /v1/clouds"]
	for k, v := range map[string]any{"network_type": "vpc", "snap_num": -1.0, "backup_num": 3.0,
		"system_read_bytes_sec": 200.0, "system_write_iops_sec": 3000.0} {
		if b[k] != v {
			t.Errorf("create body[%s]=%v want %v", k, b[k], v)
		}
	}
	if _, ok := b["data_read_bytes_sec"]; ok {
		t.Errorf("普通硬盘档不应传数据盘限速: %v", b["data_read_bytes_sec"])
	}
	if mofangNetworkType("VPC") != "vpc" || mofangNetworkType("") != "normal" || mofangNetworkType("1") != "normal" {
		t.Errorf("mofangNetworkType 映射错误")
	}
}
