package provisioner

// 2.6.1 #110 B1 / B2：老财务的快照 / 备份 / 救援，全部对模拟上游测（字段照对一个老财务 3.x
// 对接站点的只读探测结果，不连任何真实上游）。
//
// 探测里有、这里照着模拟的：
//   - listSnapBackup：浏览器里 data 是 JSON 字符串（"[]"），API 令牌下是数组；项有 type=snap|backup、disk_name、remarks、status(0 创建中)
//   - 建快照 / 备份表单：id = 磁盘 id（「19105 = kvm12469-system」），name = 名称 / 备注
//   - 磁盘下拉只在 GET provision/custom/content?id=&key=snapshot 的 HTML 里（#addModal / #addBackupModal 的 select[name=id]）
//   - 进救援 provision/default func=rescue_system {system 1=Windows 2=Linux, temp_pass, force}；出 provision/custom func=exitRescue；
//     状态 provision/custom func=remoteInfo → data.rescue
//
// 2.6.1 快照 / 备份**默认关着**（financeSnapshotsEnabled=false，API 令牌拿不到磁盘 id，见 mofang_finance_snap.go）。
// 下面快照 / 备份的用例都是「开关打开时」的行为（withFinanceSnapshots），默认关的行为见 TestFinanceSnapshotsOffByDefault。
//
// **推断**（探测里没有，单测按推断写）：
//   - 列表项除 type/disk_name/remarks/status 外还有 id、name、create_time、size（同魔方云快照列表的字段）；
//   - restoreSnap / deleteSnap / restoreBackup / deleteBackup 的参数是 id = 列表项 id；
//   - host/header 里如果给了磁盘，会是 data.disk / data.dcimcloud.disk 这种 [{id, name}]（探测到的 host_data 没有）。

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"

	"github.com/bytedance/sonic"
)

const ffSnapHTML = `<div class="modal" id="addModal"><form>
<input type="text" class="form-control" value="kvm12469" disabled>
<select name="id" class="form-control"><option value="19106">kvm12469-data1</option><option value="19105" selected>kvm12469-system</option></select>
<input type="text" name="name" placeholder="名称 / 备注"></form></div>
<div class="modal" id="addBackupModal"><form><select name="id"><option value="19105">kvm12469-system</option></select><input name="name"></form></div>
<div class="modal" id="moduleDcimCloudRescue"><select name="system"><option value="1">Windows</option><option value="2">Linux</option></select></div>`

// finSnapUpstream 只模拟这次用到的老财务客户端接口。
type finSnapUpstream struct {
	mu        sync.Mutex
	calls     []string     // "METHOD path func"
	forms     []url.Values // 与 calls 一一对应
	header    string       // host/header 的 data（JSON），空 = 默认
	listData  any          // listSnapBackup 的 data 原样
	html      string       // provision/custom/content 回的页面；"-" = 回 HTTP 404
	power     string       // func=status 的 data.status
	rescue    int          // remoteInfo.data.rescue
	createErr string       // 非空：createSnap / createBackup 回 status 400 + 这句
}

func (u *finSnapUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls = append(u.calls, r.Method+" "+r.URL.Path+" "+r.Form.Get("func"))
	u.forms = append(u.forms, r.Form)
	write := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := sonic.Marshal(v)
		_, _ = w.Write(b)
	}
	if r.URL.Path == "/zjmf_api_login" {
		write(map[string]any{"status": 200, "jwt": "J1"})
		return
	}
	if r.Header.Get("Authorization") != "Bearer J1" {
		write(map[string]any{"status": 401, "msg": "login"})
		return
	}
	switch {
	case r.URL.Path == "/host/header":
		data := u.header
		if data == "" {
			data = `{"host_data":{"os":"CentOS 7.6","domainstatus":"Active","bwusage":153.96,"bwlimit":1000},
				"config_options":[{"name":"CPU","name_k":"cpu","sub_name":"2核"},
				{"name":"快照数量","name_k":"snap_num","sub_name":"2个"},{"name":"备份数量","name_k":"backup_num","sub_name":"无"}]}`
		}
		_, _ = w.Write([]byte(`{"status":200,"msg":"","data":` + data + `}`))
	case r.URL.Path == "/host/trafficusage":
		// 探测：[{time, in, out}]（GB），12-01 起 11 天；这里两天，第二天故意给成字符串 / 带时分秒
		write(map[string]any{"status": 200, "data": []any{
			map[string]any{"time": "2026-12-01", "in": 15.13, "out": 15.31},
			map[string]any{"time": "2026-12-02 00:00:00", "in": "1.5", "out": 2},
		}})
	case r.URL.Path == "/provision/custom/content":
		if u.html == "-" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(u.html))
	case r.URL.Path == "/provision/custom/16790":
		switch fn := r.Form.Get("func"); fn {
		case "listSnapBackup":
			write(map[string]any{"status": 200, "msg": "获取成功", "data": u.listData})
		case "remoteInfo":
			write(map[string]any{"status": 200, "msg": "获取成功", "data": map[string]any{"rescue": u.rescue}})
		case "createSnap", "createBackup":
			if u.createErr != "" {
				write(map[string]any{"status": 400, "msg": u.createErr})
				return
			}
			write(map[string]any{"status": 200, "msg": "创建成功"})
		case "restoreSnap", "deleteSnap", "restoreBackup", "deleteBackup", "exitRescue":
			write(map[string]any{"status": 200, "msg": "操作成功"})
		default:
			write(map[string]any{"status": 400, "msg": "未知方法 " + fn})
		}
	case r.URL.Path == "/provision/default":
		switch r.Form.Get("func") {
		case "status":
			write(map[string]any{"status": 200, "data": map[string]any{"status": u.power}})
		case "rescue_system":
			write(map[string]any{"status": 200, "msg": "已提交"})
		default:
			write(map[string]any{"status": 400, "msg": "未知方法"})
		}
	default:
		http.NotFound(w, r)
	}
}

// count 某个调用（"METHOD path func" 前缀）发生了几次。
func (u *finSnapUpstream) count(prefix string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := 0
	for _, c := range u.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// lastForm 最后一次某个 func 的表单。
func (u *finSnapUpstream) lastForm(fn string) url.Values {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i := len(u.calls) - 1; i >= 0; i-- {
		if strings.HasSuffix(u.calls[i], " "+fn) {
			return u.forms[i]
		}
	}
	return nil
}

// withFinanceSnapshots 本用例里把老财务快照 / 备份开关打开（结束恢复）。
func withFinanceSnapshots(t *testing.T) {
	t.Helper()
	old := financeSnapshotsEnabled
	financeSnapshotsEnabled = true
	t.Cleanup(func() { financeSnapshotsEnabled = old })
}

func newFinSnap(t *testing.T, up *finSnapUpstream) (*mofangFinancePlugin, plugin.ResourceRef) {
	t.Helper()
	old := mfapi.SetReplayWindowForTest(0)
	t.Cleanup(func() { mfapi.SetReplayWindowForTest(old) })
	p := &mofangFinancePlugin{cfgOverride: map[string]string{"base_url": "http://fin.test", "username": "agent", "api_password": "pw"}}
	p.client = &mfapi.Client{Kind: mfapi.KindFinance, BaseURL: "http://fin.test", Username: "agent", Password: "pw", Transport: handlerTransport{up}}
	return p, plugin.ResourceRef{InstanceID: 7, InstanceNo: "INS7", ExternalID: "16790"}
}

// 列表：data 是 JSON 字符串（浏览器）/ 数组（API 令牌）/ {list:[…]} 都认，按 type 分快照和备份。
func TestFinanceListSnapBackup(t *testing.T) {
	withFinanceSnapshots(t)
	items := `[{"id":8812,"type":"snap","name":"snap-a","remarks":"升级 nginx 之前","disk_name":"kvm12469-system","status":1,"create_time":"2026-12-08 21:30:00"},
		{"id":"8813","type":"snap","name":"snap-b","remarks":"","disk_name":"kvm12469-system","status":0,"create_time":1765201800},
		{"id":9001,"type":"backup","remarks":"","name":"backup-x","disk_name":"kvm12469-system","size":"3.2","status":"1","create_time":"2026-12-06 03:00"},
		{"type":"snap","name":"缺 id 的丢掉"}]`
	var arr any
	_ = sonic.UnmarshalString(items, &arr)
	for name, data := range map[string]any{"json 字符串": items, "数组": arr, "对象包一层": map[string]any{"list": arr}} {
		up := &finSnapUpstream{listData: data}
		p, ref := newFinSnap(t, up)
		snaps, err := p.ListSnapshots(context.Background(), ref)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(snaps) != 2 || snaps[0].Name != "8812" || snaps[0].Description != "升级 nginx 之前" || snaps[0].Disk != "kvm12469-system" {
			t.Fatalf("%s: 快照列表不对: %+v", name, snaps)
		}
		if snaps[0].CreatedAt != 1796736600 { // 2026-12-08 21:30:00 东八区
			t.Fatalf("%s: 上游时区的时间应按东八区解析: %d", name, snaps[0].CreatedAt)
		}
		if snaps[1].Description != "snap-b（创建中）" || snaps[1].CreatedAt != 1765201800 {
			t.Fatalf("%s: 创建中 / Unix 秒: %+v", name, snaps[1])
		}
		sizeGB := 3.2
		backups, err := p.ListBackups(context.Background(), ref)
		if err != nil || len(backups) != 1 || backups[0].ID != "9001" || backups[0].Note != "backup-x" ||
			backups[0].SizeBytes != int64(sizeGB*(1<<30)) || backups[0].Disk != "kvm12469-system" {
			t.Fatalf("%s: 备份列表不对: %+v %v", name, backups, err)
		}
		if f := up.lastForm("listSnapBackup"); f.Get("is_api") != "1" {
			t.Fatalf("%s: 应带 is_api=1: %v", name, f)
		}
	}
	// 空列表（这台机器 0 条，探测原样）
	for _, empty := range []any{"[]", []any{}, ""} {
		up := &finSnapUpstream{listData: empty}
		p, ref := newFinSnap(t, up)
		if s, err := p.ListSnapshots(context.Background(), ref); err != nil || len(s) != 0 {
			t.Fatalf("空列表 %#v: %+v %v", empty, s, err)
		}
	}
}

// 建快照 / 备份：host/header 没给磁盘 → 解析 HTML 的 select[name=id]，系统盘优先；name = 备注（没填退回名字）。
func TestFinanceCreateSnapDiskFromHTML(t *testing.T) {
	withFinanceSnapshots(t)
	up := &finSnapUpstream{listData: "[]", html: ffSnapHTML}
	p, ref := newFinSnap(t, up)
	ctx := context.Background()
	if err := p.CreateSnapshot(ctx, ref, "before-upgrade", "升级 nginx 之前"); err != nil {
		t.Fatal(err)
	}
	f := up.lastForm("createSnap")
	if f.Get("id") != "19105" || f.Get("name") != "升级 nginx 之前" || f.Get("is_api") != "1" {
		t.Fatalf("建快照表单不对（应是系统盘 19105 + 备注）: %v", f)
	}
	if err := p.CreateSnapshot(ctx, ref, "before-upgrade", "  "); err != nil {
		t.Fatal(err)
	}
	if f := up.lastForm("createSnap"); f.Get("name") != "before-upgrade" {
		t.Fatalf("没填备注应退回名字: %v", f)
	}
	if err := p.CreateBackupWithNote(ctx, ref, "升级前"); err != nil {
		t.Fatal(err)
	}
	if f := up.lastForm("createBackup"); f.Get("id") != "19105" || f.Get("name") != "升级前" {
		t.Fatalf("建备份表单不对: %v", f)
	}
	if err := p.CreateBackup(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if f := up.lastForm("createBackup"); !strings.HasPrefix(f.Get("name"), "backup-INS7-") {
		t.Fatalf("没备注时给个默认名: %v", f)
	}
	if up.count("GET /provision/custom/content") == 0 {
		t.Fatal("应去解析 content?key=snapshot 的 HTML")
	}
	if reason := p.CreateBlockedReason(ctx, ref); reason != "" {
		t.Fatalf("拿得到磁盘时不该拦: %q", reason)
	}
	// 上游拒绝时把原话带出来
	up.createErr = "快照数量已达上限"
	if err := p.CreateSnapshot(ctx, ref, "x1", ""); err == nil || !strings.Contains(err.Error(), "快照数量已达上限") {
		t.Fatalf("上游失败应带原话: %v", err)
	}
}

// host/header 里给了磁盘（推断的结构）就直接用，不去拉 HTML。
func TestFinanceCreateSnapDiskFromHeader(t *testing.T) {
	withFinanceSnapshots(t)
	up := &finSnapUpstream{listData: "[]", html: "-",
		header: `{"host_data":{"os":"Debian 12"},"dcimcloud":{"disk":[{"id":501,"name":"data-1","type":"data"},{"id":500,"name":"sys","type":"system"}]}}`}
	p, ref := newFinSnap(t, up)
	if err := p.CreateSnapshot(context.Background(), ref, "s1", "备注"); err != nil {
		t.Fatal(err)
	}
	if f := up.lastForm("createSnap"); f.Get("id") != "500" {
		t.Fatalf("应用 host/header 给的系统盘 500: %v", f)
	}
	if n := up.count("GET /provision/custom/content"); n != 0 {
		t.Fatalf("host/header 有磁盘就不该再拉 HTML（拉了 %d 次）", n)
	}
}

// 拿不到磁盘 id：创建明确报「上游没给磁盘信息」，列表 / 恢复 / 删除照常；CreateBlockedReason 给前端隐藏按钮。
func TestFinanceCreateSnapNoDisk(t *testing.T) {
	withFinanceSnapshots(t)
	ctx := context.Background()
	for name, page := range map[string]string{"页面里没有下拉": `<div id="addModal"><input name="name"></div>`, "页面 404": "-", "下拉是空的": `<select name="id"></select>`} {
		up := &finSnapUpstream{listData: `[{"id":8812,"type":"snap"},{"id":9001,"type":"backup"}]`, html: page}
		p, ref := newFinSnap(t, up)
		err := p.CreateSnapshot(ctx, ref, "s1", "x")
		if err == nil || err.Error() != "上游没给磁盘信息，暂不能创建快照" {
			t.Fatalf("%s: 应明确报上游没给磁盘信息，得到 %v", name, err)
		}
		if err := p.CreateBackupWithNote(ctx, ref, "x"); err == nil || err.Error() != "上游没给磁盘信息，暂不能创建备份" {
			t.Fatalf("%s: 备份同理，得到 %v", name, err)
		}
		if up.count("POST /provision/custom/16790 createSnap")+up.count("POST /provision/custom/16790 createBackup") != 0 {
			t.Fatalf("%s: 没磁盘不该发创建请求", name)
		}
		if reason := p.CreateBlockedReason(ctx, ref); reason != finNoDiskReason {
			t.Fatalf("%s: CreateBlockedReason = %q", name, reason)
		}
		if s, err := p.ListSnapshots(ctx, ref); err != nil || len(s) != 1 {
			t.Fatalf("%s: 列表照常: %v %v", name, s, err)
		}
		if err := p.RollbackSnapshot(ctx, ref, "8812"); err != nil {
			t.Fatalf("%s: 回滚照常: %v", name, err)
		}
		if err := p.DeleteBackup(ctx, ref, "9001"); err != nil {
			t.Fatalf("%s: 删除照常: %v", name, err)
		}
	}
}

// 恢复 / 删除：先核对 id 属于这台机器（快照 / 备份分开），再按推断的参数 id = 列表项 id 调上游。
func TestFinanceSnapRestoreDeleteOwnership(t *testing.T) {
	withFinanceSnapshots(t)
	up := &finSnapUpstream{listData: `[{"id":8812,"type":"snap"},{"id":9001,"type":"backup"}]`}
	p, ref := newFinSnap(t, up)
	ctx := context.Background()
	steps := []struct {
		fn  string
		run func() error
		id  string
	}{
		{"restoreSnap", func() error { return p.RollbackSnapshot(ctx, ref, "8812") }, "8812"},
		{"deleteSnap", func() error { return p.DeleteSnapshot(ctx, ref, "8812") }, "8812"},
		{"restoreBackup", func() error { return p.RestoreBackup(ctx, ref, "9001") }, "9001"},
		{"deleteBackup", func() error { return p.DeleteBackup(ctx, ref, "9001") }, "9001"},
	}
	for _, s := range steps {
		if err := s.run(); err != nil {
			t.Fatalf("%s: %v", s.fn, err)
		}
		if f := up.lastForm(s.fn); f.Get("id") != s.id || f.Get("is_api") != "1" {
			t.Fatalf("%s 表单应是 id=%s（推断）: %v", s.fn, s.id, f)
		}
	}
	before := len(up.calls)
	for name, run := range map[string]func() error{
		"别人的快照":      func() error { return p.DeleteSnapshot(ctx, ref, "7777") },
		"拿备份 id 当快照": func() error { return p.RollbackSnapshot(ctx, ref, "9001") },
		"拿快照 id 当备份": func() error { return p.RestoreBackup(ctx, ref, "8812") },
		"空 id":       func() error { return p.DeleteBackup(ctx, ref, "") },
	} {
		if err := run(); err == nil {
			t.Fatalf("%s: 应拒绝", name)
		}
	}
	for _, c := range up.calls[before:] {
		if !strings.HasSuffix(c, " listSnapBackup") {
			t.Fatalf("归属不对时不该发恢复 / 删除: %v", up.calls[before:])
		}
	}
}

// 额度：上游配置项里的快照数量 / 备份数量 → InstanceInfo.SpecLimits（平台写进 specs.snapshot_limit / backup_limit）。
func TestFinanceSnapQuotaFromConfigOptions(t *testing.T) {
	withFinanceSnapshots(t)
	up := &finSnapUpstream{listData: "[]", power: "off"}
	p, ref := newFinSnap(t, up)
	info, err := p.Describe(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if info.SpecLimits["snapshot_limit"] != 2 || info.SpecLimits["backup_limit"] != 0 || len(info.SpecLimits) != 2 {
		t.Fatalf("快照 2 个、备份「无」= 0: %v", info.SpecLimits)
	}
	for _, tc := range []struct {
		nameK, name, sub string
		qty              any
		key              string
		n                int
		ok               bool
	}{
		{"snap_num", "快照数量", "3个", nil, "snapshot_limit", 3, true},
		{"", "快照数量", "5", nil, "snapshot_limit", 5, true},
		{"", "备份个数", "-1|无", nil, "backup_limit", 0, true},
		{"backup_num", "备份数量", "", 4.0, "backup_limit", 4, true},
		{"snap_num", "快照数量", "看情况", nil, "snapshot_limit", 0, false},
		{"cpu", "CPU", "2核", nil, "", 0, false},
		{"", "自动快照策略", "开启", nil, "", 0, false},
	} {
		key := financeQuotaKey(tc.nameK, tc.name)
		if key != tc.key {
			t.Errorf("financeQuotaKey(%q,%q) = %q，想要 %q", tc.nameK, tc.name, key, tc.key)
			continue
		}
		if key == "" {
			continue
		}
		m := map[string]any{}
		if tc.qty != nil {
			m["qty"] = tc.qty
		}
		n, ok := financeQuotaValue(m, tc.sub)
		if n != tc.n || ok != tc.ok {
			t.Errorf("financeQuotaValue(%q) = %d,%v，想要 %d,%v", tc.sub, n, ok, tc.n, tc.ok)
		}
	}
	// 没有这两个配置项：不报配额（按平台默认）
	up2 := &finSnapUpstream{power: "off", header: `{"host_data":{"os":"x"},"config_options":[{"name":"CPU","name_k":"cpu","sub_name":"2核"}]}`}
	p2, ref2 := newFinSnap(t, up2)
	if info, err := p2.Describe(context.Background(), ref2); err != nil || info.SpecLimits != nil {
		t.Fatalf("没有快照 / 备份配置项不该报配额: %v %v", info.SpecLimits, err)
	}
}

// 救援：进 provision/default func=rescue_system（system 按系统名、temp_pass 插件生成、force=0），
// 出 provision/custom func=exitRescue，状态看 remoteInfo.rescue（开机时才问）。
func TestFinanceRescue(t *testing.T) {
	ctx := context.Background()
	for os, sys := range map[string]string{"CentOS 7.6": "2", "Windows Server 2019": "1", "win10": "1"} {
		up := &finSnapUpstream{header: `{"host_data":{"os":"` + os + `"}}`}
		p, ref := newFinSnap(t, up)
		pw, err := p.EnterRescue(ctx, ref)
		if err != nil {
			t.Fatalf("%s: %v", os, err)
		}
		f := up.lastForm("rescue_system")
		if f.Get("system") != sys || f.Get("temp_pass") != pw || pw == "" || f.Get("force") != "0" || f.Get("id") != "16790" {
			t.Fatalf("%s: 进救援表单不对: %v（密码 %q）", os, f, pw)
		}
		if up.count("POST /provision/default rescue_system") != 1 {
			t.Fatalf("%s: 进救援应走 provision/default: %v", os, up.calls)
		}
	}
	up := &finSnapUpstream{}
	p, ref := newFinSnap(t, up)
	if err := p.ExitRescue(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if up.count("POST /provision/custom/16790 exitRescue") != 1 {
		t.Fatalf("出救援应走 provision/custom func=exitRescue: %v", up.calls)
	}

	// 状态：开机 + rescue=1 → rescue；开机 + 0 → on；关机不问
	for _, tc := range []struct {
		power  string
		rescue int
		want   string
		asked  bool
	}{
		{"on", 1, plugin.PowerRescue, true},
		{"on", 0, plugin.PowerOn, true},
		{"off", 1, plugin.PowerOff, false},
	} {
		up := &finSnapUpstream{power: tc.power, rescue: tc.rescue}
		p, ref := newFinSnap(t, up)
		info, err := p.Describe(ctx, ref)
		if err != nil || info.PowerStatus != tc.want {
			t.Fatalf("power=%s rescue=%d: Describe 电源态 %q，想要 %q（%v）", tc.power, tc.rescue, info.PowerStatus, tc.want, err)
		}
		if asked := up.count("POST /provision/custom/16790 remoteInfo") > 0; asked != tc.asked {
			t.Fatalf("power=%s: 问没问 remoteInfo = %v", tc.power, asked)
		}
		st, err := p.QueryStatus(ctx, ref)
		if err != nil || st.Metrics["power_status"] != tc.want || st.Status != "running" {
			t.Fatalf("power=%s rescue=%d: QueryStatus %+v %v（Status 不该被救援改掉）", tc.power, tc.rescue, st, err)
		}
	}
}

func TestFinanceHTMLDisks(t *testing.T) {
	got := financeHTMLDisks([]byte(ffSnapHTML))
	if len(got) != 2 || got[0].ID != "19106" || got[1].ID != "19105" || got[1].Name != "kvm12469-system" {
		t.Fatalf("解析下拉: %+v", got)
	}
	if pickFinDisk(got) != "19105" {
		t.Fatal("系统盘优先")
	}
	// 只认 name=id 的下拉；值里有怪字符的丢掉
	odd := financeHTMLDisks([]byte(`<select name="system"><option value="1">Windows</option></select>
		<select name="id"><option value="1 OR 1=1">x</option><option value="88">数据盘</option></select>`))
	if len(odd) != 1 || odd[0].ID != "88" || pickFinDisk(odd) != "88" {
		t.Fatalf("只认 select[name=id]、值要干净: %+v", odd)
	}
	if pickFinDisk(nil) != "" {
		t.Fatal("没有盘返回空")
	}
}

// B5 流量：已用 / 额度取 host/header 的 host_data.bwusage / bwlimit，按天取 GET host/trafficusage?id=&start=&end=。
func TestFinanceTrafficUsage(t *testing.T) {
	up := &finSnapUpstream{}
	p, ref := newFinSnap(t, up)
	tu, err := p.TrafficUsage(context.Background(), ref, plugin.TrafficQuery{Start: "2026-12-01", End: "2026-12-11", Daily: true})
	if err != nil {
		t.Fatal(err)
	}
	if tu.UsedGB != 153.96 || tu.QuotaGB != 1000 || !tu.DailySupported || len(tu.Daily) != 2 {
		t.Fatalf("流量用量不对: %+v", tu)
	}
	if tu.Daily[0] != (plugin.TrafficDay{Date: "2026-12-01", InGB: 15.13, OutGB: 15.31}) || tu.Daily[1] != (plugin.TrafficDay{Date: "2026-12-02", InGB: 1.5, OutGB: 2}) {
		t.Fatalf("按天数据: %+v", tu.Daily)
	}
	f := up.lastForm("")
	for i := len(up.calls) - 1; i >= 0; i-- {
		if strings.HasPrefix(up.calls[i], "GET /host/trafficusage") {
			f = up.forms[i]
			break
		}
	}
	if f.Get("id") != "16790" || f.Get("start") != "2026-12-01" || f.Get("end") != "2026-12-11" {
		t.Fatalf("trafficusage 参数应是 id / start / end: %v", f)
	}
	// 不要按天：只查 host/header
	up2 := &finSnapUpstream{}
	p2, ref2 := newFinSnap(t, up2)
	tu, err = p2.TrafficUsage(context.Background(), ref2, plugin.TrafficQuery{Start: "2026-12-01", End: "2026-12-11"})
	if err != nil || len(tu.Daily) != 0 || up2.count("GET /host/trafficusage") != 0 || tu.UsedGB != 153.96 {
		t.Fatalf("daily=false 不该查按天: %+v %v %v", tu, err, up2.calls)
	}
	// 上游没给额度（bwlimit 缺）→ 0 = 不限
	up3 := &finSnapUpstream{header: `{"host_data":{"bwusage":"12.5"}}`}
	p3, ref3 := newFinSnap(t, up3)
	if tu, err := p3.TrafficUsage(context.Background(), ref3, plugin.TrafficQuery{}); err != nil || tu.UsedGB != 12.5 || tu.QuotaGB != 0 {
		t.Fatalf("没额度: %+v %v", tu, err)
	}
}

// 列表短缓存：快照页签同时拉快照和备份、恢复前平台和插件各核一次归属，都只打一次上游
// （不然 mfapi 的 3 秒防重会让后一次白等 3 秒多）；写操作之后一定现查。
func TestFinanceSnapListCache(t *testing.T) {
	withFinanceSnapshots(t)
	up := &finSnapUpstream{listData: `[{"id":8812,"type":"snap"},{"id":9001,"type":"backup"}]`, html: ffSnapHTML}
	p, ref := newFinSnap(t, up)
	ctx := context.Background()
	_, _ = p.ListSnapshots(ctx, ref)
	_, _ = p.ListBackups(ctx, ref)
	if err := p.RestoreBackup(ctx, ref, "9001"); err != nil {
		t.Fatal(err)
	}
	if n := up.count("POST /provision/custom/16790 listSnapBackup"); n != 1 {
		t.Fatalf("3 秒内同一台机器的列表应只查一次上游，查了 %d 次", n)
	}
	_, _ = p.ListSnapshots(ctx, ref)
	if n := up.count("POST /provision/custom/16790 listSnapBackup"); n != 2 {
		t.Fatalf("恢复之后应现查，列表一共应查 2 次，查了 %d 次", n)
	}
	if err := p.CreateSnapshot(ctx, ref, "s1", "x"); err != nil {
		t.Fatal(err)
	}
	_, _ = p.ListSnapshots(ctx, ref)
	if n := up.count("POST /provision/custom/16790 listSnapBackup"); n != 3 {
		t.Fatalf("建完之后应现查，列表一共应查 3 次，查了 %d 次", n)
	}
}

// 2.6.1 默认关：插件经 FeatureGate 报快照 / 备份关（平台按没实现算，/capabilities 为 false），
// 同步时不报快照 / 备份配额（客户看不到「快照额度 2 个」）；救援、流量不受影响。
func TestFinanceSnapshotsOffByDefault(t *testing.T) {
	if financeSnapshotsEnabled {
		t.Fatal("2.6.1 老财务快照 / 备份应默认关着")
	}
	up := &finSnapUpstream{listData: "[]", power: "on", rescue: 1}
	p, ref := newFinSnap(t, up)
	if !plugin.FeatureOff(p, plugin.FeatureSnapshot) || !plugin.FeatureOff(p, plugin.FeatureBackup) {
		t.Fatal("默认应报快照 / 备份关")
	}
	if plugin.FeatureOff(p, "rescue") || plugin.FeatureOff(p, "traffic") {
		t.Fatal("救援 / 流量不该被关")
	}
	info, err := p.Describe(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if info.SpecLimits != nil {
		t.Fatalf("关着时不该报快照 / 备份配额: %v", info.SpecLimits)
	}
	if info.PowerStatus != plugin.PowerRescue {
		t.Fatalf("救援状态照常: %q", info.PowerStatus)
	}
	if tu, err := p.TrafficUsage(context.Background(), ref, plugin.TrafficQuery{}); err != nil || tu.UsedGB != 153.96 {
		t.Fatalf("流量照常: %+v %v", tu, err)
	}
	// 打开以后：不再报关，配额照报
	withFinanceSnapshots(t)
	if plugin.FeatureOff(p, plugin.FeatureSnapshot) || plugin.FeatureOff(p, plugin.FeatureBackup) {
		t.Fatal("打开后不该再报关")
	}
	if info, _ := p.Describe(context.Background(), ref); info.SpecLimits["snapshot_limit"] != 2 {
		t.Fatalf("打开后配额照报: %v", info.SpecLimits)
	}
}
