package zjmfcompat

// #127：下游站点的客户自己管机器。两种协议（v10、老财务）走同一批用例；渠道是假的，不连任何上游。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/crypto"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	fakeVMName  = "zjmffakevm"
	fakeVMPlain = "zjmffakeplain" // 只会开通，什么机器操作都不支持
)

// fakeVM 记下渠道收到的每个动作；reinstall 可以卡住，用来测「先受理、后台做」。
type fakeVM struct{ plain bool }

var fakeState struct {
	sync.Mutex
	calls   []string
	power   string
	fail    string        // 非空 = 所有动作都报这个错
	wsURL   string        // 控制台连到哪
	hold    chan struct{} // 非空 = 重装等它关闭才继续
	started chan struct{}
}

func fakeReset() {
	fakeState.Lock()
	defer fakeState.Unlock()
	fakeState.calls, fakeState.power, fakeState.fail, fakeState.hold, fakeState.started = nil, plugin.PowerOn, "", nil, nil
	fakeState.wsURL = "wss://node.internal.example.com/vnc"
}

func fakeCall(s string) error {
	fakeState.Lock()
	defer fakeState.Unlock()
	fakeState.calls = append(fakeState.calls, s)
	if fakeState.fail != "" {
		return errors.New(fakeState.fail)
	}
	return nil
}

func fakeCalls() []string {
	fakeState.Lock()
	defer fakeState.Unlock()
	return slices.Clone(fakeState.calls)
}

type fakePlainVM struct{}

func (fakePlainVM) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fakeVMPlain, Type: plugin.TypeProvisioner, Title: "只会开通", Version: "0"}
}
func (fakePlainVM) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "x", Status: "active"}, nil
}
func (fakePlainVM) Suspend(context.Context, plugin.ResourceRef, string) error            { return nil }
func (fakePlainVM) Unsuspend(context.Context, plugin.ResourceRef) error                  { return nil }
func (fakePlainVM) Terminate(context.Context, plugin.ResourceRef, string) error          { return nil }
func (fakePlainVM) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error { return nil }
func (fakePlainVM) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}

type fakeFullVM struct{ fakePlainVM }

func (fakeFullVM) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fakeVMName, Type: plugin.TypeProvisioner, Title: "什么都会", Version: "0"}
}
func (fakeFullVM) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	fakeState.Lock()
	defer fakeState.Unlock()
	if fakeState.power == plugin.PowerOff {
		return &plugin.ResourceStatus{Status: "stopped"}, nil
	}
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (fakeFullVM) Power(_ context.Context, ref plugin.ResourceRef, action string) error {
	if err := fakeCall(action + " " + ref.ExternalID); err != nil {
		return err
	}
	fakeState.Lock()
	defer fakeState.Unlock()
	fakeState.power = plugin.PowerOn
	if strings.Contains(action, "stop") {
		fakeState.power = plugin.PowerOff
	}
	return nil
}
func (fakeFullVM) SupportsHardPower() bool { return true }
func (p fakeFullVM) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	return p.SetPassword(ctx, ref, "Random12345")
}
func (fakeFullVM) SetPassword(_ context.Context, ref plugin.ResourceRef, pw string) (string, error) {
	fakeState.Lock()
	fail := fakeState.fail
	fakeState.Unlock()
	if fail != "" {
		return "", fmt.Errorf("%s {\"password\":%q}", fail, pw) // 渠道把请求参数原样带回来
	}
	return pw, fakeCall("password " + ref.ExternalID)
}
func (fakeFullVM) ListOSImages(context.Context) ([]plugin.OSImage, error) {
	return []plugin.OSImage{{ID: "Tpl-Deb12", Name: "Debian 12"}, {ID: "9001", Name: "Rocky Linux 9"}, {ID: "9002", Name: "Windows Server 2022"}, {ID: "9003", Name: "自制镜像"}}, nil
}
func (fakeFullVM) Reinstall(ctx context.Context, ref plugin.ResourceRef, image string, _ plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	fakeState.Lock()
	hold, started := fakeState.hold, fakeState.started
	fakeState.Unlock()
	err := fakeCall("reinstall " + ref.ExternalID + " " + image)
	if started != nil {
		close(started)
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return &plugin.ProvisionResult{ExternalID: ref.ExternalID, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.30", plugin.AccessUsername: "root", plugin.AccessPassword: "AfterReinstall1"}}, nil
}
func (fakeFullVM) ConsoleTarget(_ context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	if err := fakeCall("console " + ref.ExternalID); err != nil {
		return nil, err
	}
	fakeState.Lock()
	defer fakeState.Unlock()
	return &plugin.ConsoleTarget{URL: fakeState.wsURL, Subprotocols: []string{"binary"}, Password: "vncpass"}, nil
}

func init() {
	plugin.Register(fakePlainVM{})
	plugin.Register(fakeFullVM{})
}

// machineFx 一个代理商 + 一台装在假渠道上的机器。
type machineFx struct {
	*supplierFx
	tok  string
	logs *bytes.Buffer
}

func newMachineFx(t *testing.T, tag string) *machineFx {
	t.Helper()
	s := newSupplier(t, tag)
	if err := globals.InitPluginManager(s.f.Ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	for _, n := range []string{fakeVMName, fakeVMPlain} {
		if err := globals.PluginManager.SetEnabled(s.f.Ctx, n, true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), n, false) })
	}
	if globals.RealKycCipher == nil {
		c, err := crypto.NewCipher("AES-256-CFB", strings.Repeat("k", 32), strings.Repeat("v", 16))
		if err != nil {
			t.Fatal(err)
		}
		globals.RealKycCipher = c
		t.Cleanup(func() { globals.RealKycCipher = nil })
	}
	s.f.Later(fmt.Sprintf(`DELETE FROM instance_action_logs WHERE tenant_id = %d`, s.Tenant))
	fakeReset()
	s.Product = s.f.Product(fakeVMName, nil, "100.00")
	s.f.SelectSpec(s.Product, "cpu", "2", "4")
	m := &machineFx{supplierFx: s, tok: s.token(), logs: &bytes.Buffer{}}
	hlog.SetOutput(m.logs)
	t.Cleanup(func() { hlog.SetOutput(os.Stderr) })
	return m
}

// machine 一台机器：主机行里有渠道、IP；返回（下游眼里的主机 id, 实例 id）。
func (m *machineFx) machine(status int, prov, extra string) (host, si int64) {
	m.f.T.Helper()
	host, si = m.host(status, "active", extra)
	m.f.Exec(`UPDATE service_instances SET specs = '{"cpu": "4"}'::jsonb WHERE id = $1`, si)
	m.f.Exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, main_ip, extra_ips, username, port, os_name, provision_status)
		VALUES ($1, $2, 0, $3, '203.0.113.10', '["203.0.113.11"]'::jsonb, 'root', 22, 'Debian 11', 'active')`, si, prov, fmt.Sprintf("vm-%d", si))
	return
}

// 两种协议怎么发动作、怎么读详情。
var machineFaces = []struct {
	name   string
	do     func(m *machineFx, host int64, fn string, f map[string]string) supplierResp
	detail func(m *machineFx, host int64) (host_ map[string]any, control, console []string, r supplierResp)
}{
	{"v10", func(m *machineFx, host int64, fn string, f map[string]string) supplierResp {
		return m.call("POST", fmt.Sprintf("/console/v1/reidcsmart_common/host/%d/provision/%s", host, fn), m.tok, f)
	}, func(m *machineFx, host int64) (map[string]any, []string, []string, supplierResp) {
		r := m.call("GET", fmt.Sprintf("/console/v1/reidcsmart_common/host/%d/configoption", host), m.tok, nil)
		h, _ := r.Data["host"].(map[string]any)
		ctl, con := buttonFuncs(r.Data["client_button"])
		return h, ctl, con, r
	}},
	{"v10 同步代理", func(m *machineFx, host int64, fn string, f map[string]string) supplierResp {
		return m.call("POST", fmt.Sprintf("/console/v1/idcsmart_common/host/%d/provision/%s", host, fn), m.tok, f)
	}, func(m *machineFx, host int64) (map[string]any, []string, []string, supplierResp) {
		r := m.call("GET", fmt.Sprintf("/console/v1/idcsmart_common/host/%d/configoption", host), m.tok, nil)
		h, _ := r.Data["host"].(map[string]any)
		ctl, con := buttonFuncs(r.Data["client_button"])
		return h, ctl, con, r
	}},
	{"老财务", func(m *machineFx, host int64, fn string, f map[string]string) supplierResp {
		all := map[string]string{"id": fmt.Sprint(host), "func": fn, "is_api": "1"}
		for k, v := range f {
			all[k] = v
		}
		return m.call("POST", "/provision/default", m.tok, all)
	}, func(m *machineFx, host int64) (map[string]any, []string, []string, supplierResp) {
		r := m.call("GET", "/host/header", m.tok, map[string]string{"host_id": fmt.Sprint(host)})
		h, _ := r.Data["host_data"].(map[string]any)
		ctl, con := buttonFuncs(r.Data["module_button"])
		return h, ctl, con, r
	}},
}

func buttonFuncs(v any) (control, console []string) {
	m, _ := v.(map[string]any)
	get := func(k string) (out []string) {
		list, _ := m[k].([]any)
		for _, it := range list {
			b, _ := it.(map[string]any)
			s, _ := b["func"].(string)
			out = append(out, s)
		}
		return
	}
	return get("control"), get("console")
}

type actionRow struct{ Action, Actor, Name, Params, Result, Err string }

func (m *machineFx) actions(si int64) []actionRow {
	m.f.T.Helper()
	rows, err := globals.DB.Pool.Query(m.f.Ctx, `SELECT action, actor_type, actor_name, params::text, result, COALESCE(error, '')
		FROM instance_action_logs WHERE service_instance_id = $1 ORDER BY id`, si)
	if err != nil {
		m.f.T.Fatal(err)
	}
	defer rows.Close()
	var out []actionRow
	for rows.Next() {
		var a actionRow
		if err := rows.Scan(&a.Action, &a.Actor, &a.Name, &a.Params, &a.Result, &a.Err); err != nil {
			m.f.T.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("等不到：%s", what)
}

func TestMachine_EveryOperation(t *testing.T) {
	m := newMachineFx(t, "mops")
	for _, face := range machineFaces {
		t.Run(face.name, func(t *testing.T) {
			fakeReset()
			host, si := m.machine(1, fakeVMName, `{}`)
			vm := fmt.Sprintf("vm-%d", si)

			// 详情：IP、账号、按钮、系统
			h, ctl, con, r := face.detail(m, host)
			if h["dedicatedip"] != "203.0.113.10" || !strings.Contains(fmt.Sprint(h["assignedips"]), "203.0.113.11") || h["username"] != "root" || h["os"] != "Debian 11" {
				t.Errorf("机器资料不对：%v", h)
			}
			if fmt.Sprint(ctl) != "[on off reboot hard_off hard_reboot]" || fmt.Sprint(con) != "[crack_pass reinstall vnc]" {
				t.Errorf("按钮不对：%v %v", ctl, con)
			}
			for _, want := range []string{"Debian 12", "Tpl-Deb12", "cpu-4"} {
				if !strings.Contains(r.Raw, want) {
					t.Errorf("详情里应有 %s：%s", want, r)
				}
			}

			// 电源
			for _, x := range [][3]string{{"off", "stop", "off"}, {"on", "start", "on"}, {"hard_off", "hard_stop", "off"}, {"hard_reboot", "hard_reboot", "on"}, {"reboot", "reboot", "on"}} {
				if r := face.do(m, host, x[0], nil); r.Status != 200 {
					t.Fatalf("%s: %s", x[0], r)
				}
				if c := fakeCalls(); c[len(c)-1] != x[1]+" "+vm {
					t.Errorf("%s 发给渠道的是 %v", x[0], c)
				}
				if r := face.do(m, host, "status", nil); r.Status != 200 || r.Data["status"] != x[2] || r.Data["des"] == "" {
					t.Errorf("%s 之后状态应为 %s：%s", x[0], x[2], r)
				}
			}

			// 重置密码：客户填的，页面上马上看得到新密码
			const pw = "K0abCD12xyz"
			if r := face.do(m, host, "crack_pass", map[string]string{"password": pw}); r.Status != 200 {
				t.Fatalf("重置密码：%s", r)
			}
			if h, _, _, _ := face.detail(m, host); h["password"] != pw {
				t.Errorf("详情里应是新密码，得到 %v", h["password"])
			}
			n := len(fakeCalls())
			for _, bad := range []string{"", "abc1", "12345678", "abc 12345"} {
				if r := face.do(m, host, "crack_pass", map[string]string{"password": bad}); r.Status != 400 || r.Msg == "" {
					t.Errorf("密码 %q 应被拒：%s", bad, r)
				}
			}
			if len(fakeCalls()) != n {
				t.Errorf("不合规的密码不该发给渠道")
			}

			// 控制台：完整网址，两处都有；不露渠道地址
			r = face.do(m, host, "vnc", nil)
			u, _ := r.Data["url"].(string)
			if r.Status != 200 || u == "" || r.top()["url"] != u || !strings.HasPrefix(u, "http") || !strings.Contains(u, "/console/novnc/console.html?") || strings.Contains(r.Raw, "node.internal") {
				t.Errorf("控制台：%s", r)
			}

			// 重装：老财务页面会把系统编号转成小写
			image := "Tpl-Deb12"
			if face.name == "老财务" {
				image = strings.ToLower(image)
			}
			if r := face.do(m, host, "reinstall", map[string]string{"os": image}); r.Status != 200 {
				t.Fatalf("重装：%s", r)
			}
			waitFor(t, "重装做完", func() bool { return m.state(si).Status == 1 })
			if c := fakeCalls(); c[len(c)-1] != "reinstall "+vm+" Tpl-Deb12" {
				t.Errorf("重装发给渠道的是 %v", c)
			}
			if h, _, _, _ := face.detail(m, host); h["password"] != "AfterReinstall1" || h["os"] != "Debian 12" || h["dedicatedip"] != "203.0.113.30" {
				t.Errorf("重装后详情应更新：%v", h)
			}
			if r := face.do(m, host, "reinstall", map[string]string{"os": "9999"}); r.Status != 400 || m.state(si).Status != 1 {
				t.Errorf("不在列表里的系统应拒绝、机器不动：%s", r)
			}
			if r := face.do(m, host, "rescue_system", nil); r.Status != 400 || r.Msg != "func_not_supported" {
				t.Errorf("没做的动作应回不支持：%s", r)
			}

			// 操作记录：每个动作一条，操作人是下游密钥
			waitFor(t, "重装记录", func() bool {
				return slices.ContainsFunc(m.actions(si), func(a actionRow) bool { return a.Action == "reinstall" && a.Result == "ok" })
			})
			seen := map[string]bool{}
			for _, a := range m.actions(si) {
				seen[a.Action+"/"+a.Result] = true
				if a.Actor != "openapi" || a.Name != "下游（"+m.KeyID+"）" {
					t.Errorf("操作人不对：%+v", a)
				}
				if strings.Contains(a.Params+a.Err, pw) {
					t.Errorf("操作记录里有密码：%+v", a)
				}
			}
			for _, want := range []string{"power.stop/ok", "power.start/ok", "power.hard_stop/ok", "power.hard_reboot/ok", "power.reboot/ok",
				"reset-password/ok", "reset-password/fail", "console.read/ok", "reinstall/ok", "reinstall/fail"} {
				if !seen[want] {
					t.Errorf("操作记录缺 %s：%v", want, seen)
				}
			}
		})
	}
}

// 渠道把请求里的密码原样带进报错：回给下游的话、操作记录、日志里都不能有。
func TestMachine_PasswordNeverLeaks(t *testing.T) {
	m := newMachineFx(t, "mpwd")
	const pw = "Secret0Want9"
	for _, face := range machineFaces {
		host, si := m.machine(1, fakeVMName, `{}`)
		fakeReset()
		fakeState.fail = "http 500 boom"
		r := face.do(m, host, "crack_pass", map[string]string{"password": pw})
		if r.Status != 400 || !strings.Contains(r.Msg, "boom") || strings.Contains(r.Raw, pw) {
			t.Errorf("%s：应失败并带上渠道原话、不带密码：%s", face.name, r)
		}
		for _, a := range m.actions(si) {
			if strings.Contains(a.Params+a.Err, pw) {
				t.Errorf("%s：操作记录里有密码：%+v", face.name, a)
			}
		}
		fakeReset()
		if r := face.do(m, host, "crack_pass", map[string]string{"password": pw}); r.Status != 200 || strings.Contains(r.Raw, pw) {
			t.Errorf("%s：重置应成功：%s", face.name, r)
		}
	}
	if strings.Contains(m.logs.String(), pw) {
		t.Errorf("日志里有密码：%s", m.logs)
	}
	var n int
	if err := globals.DB.Pool.QueryRow(m.f.Ctx, `SELECT COUNT(*) FROM service_instances si LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		WHERE si.tenant_id = $1 AND (si.extra::text LIKE '%' || $2 || '%' OR h.password_enc LIKE '%' || $2 || '%')`, m.Tenant, pw).Scan(&n); err != nil || n > 0 {
		t.Errorf("库里有明文密码：%d 条 %v", n, err)
	}
}

// 不在运行中的机器：没有按钮，直接调接口也拒，一个动作都不能发到渠道。
func TestMachine_NotRunningRefused(t *testing.T) {
	m := newMachineFx(t, "mstop")
	cases := []struct {
		name          string
		status        int
		extra, reason string
		power         string // v10 的状态词
	}{
		{"平台停的", 2, marker(suspendreason.CodeOverdue), "已暂停", "suspend"},
		{"下游自己停的", 2, marker(suspendreason.CodeDownstream), "已暂停", "suspend"},
		{"已到期", 3, `{}`, "已到期", "suspend"},
		{"开通中", 0, `{}`, "正在开通", "operating"},
		{"重装中", 0, `{"reinstalling_at": "2026-12-23 10:00:00"}`, "正在重装", "operating"},
		{"重装失败", 0, `{"reinstall_failed": true}`, "重装未成功", "fault"},
	}
	for _, tc := range cases {
		for _, face := range machineFaces {
			fakeReset()
			host, si := m.machine(tc.status, fakeVMName, tc.extra)
			_, ctl, con, _ := face.detail(m, host)
			if len(ctl)+len(con) > 0 {
				t.Errorf("%s / %s：不该有按钮：%v %v", tc.name, face.name, ctl, con)
			}
			for _, fn := range []string{"on", "off", "reboot", "hard_off", "hard_reboot", "vnc", "crack_pass", "reinstall"} {
				r := face.do(m, host, fn, map[string]string{"password": "K0abCD12xyz", "os": "9001"})
				if r.Status != 400 || !strings.Contains(r.Msg, tc.reason) {
					t.Errorf("%s / %s / %s 应拒绝并说明「%s」：%s", tc.name, face.name, fn, tc.reason, r)
				}
			}
			r := face.do(m, host, "status", nil)
			want := tc.power
			if face.name == "老财务" && want == "operating" {
				want = "off" // 老财务页面不认操作中
			}
			if r.Data["status"] != want {
				t.Errorf("%s / %s 状态应为 %s：%s", tc.name, face.name, want, r)
			}
			if c := fakeCalls(); len(c) > 0 || int(m.state(si).Status) != tc.status {
				t.Errorf("%s / %s：不该动渠道、不该改状态：%v %+v", tc.name, face.name, c, m.state(si))
			}
		}
	}
}

// 别人的机器、过户走的机器、已删的机器：看不到密码，也操作不了。
func TestMachine_OnlyOwn(t *testing.T) {
	m := newMachineFx(t, "mown")
	other := newSupplierOn(t, m.f, "mown2")
	host, si := m.machine(1, fakeVMName, `{}`)
	const pw = "OwnerPass123"
	if r := machineFaces[0].do(m, host, "crack_pass", map[string]string{"password": pw}); r.Status != 200 {
		t.Fatal(r)
	}
	fns := []string{"on", "off", "status", "vnc", "crack_pass", "reinstall"}
	check := func(who string, x *machineFx, wantHidden bool) {
		t.Helper()
		n := len(fakeCalls())
		for _, face := range machineFaces {
			for _, fn := range fns {
				if r := face.do(x, host, fn, map[string]string{"password": "K0abCD12xyz", "os": "9001"}); r.Status != 400 {
					t.Errorf("%s / %s / %s 应拒绝：%s", who, face.name, fn, r)
				}
			}
			_, ctl, con, r := face.detail(x, host)
			if len(ctl)+len(con) > 0 || strings.Contains(r.Raw, pw) || strings.Contains(r.Raw, `"username":"root"`) {
				t.Errorf("%s / %s 不该看到按钮和登录信息：%s", who, face.name, r)
			}
			if strings.Contains(r.Raw, "203.0.113.1") {
				t.Errorf("%s / %s 不该看到 IP：%s", who, face.name, r)
			}
			if wantHidden && r.Status != 400 {
				t.Errorf("%s / %s 应回主机不存在：%s", who, face.name, r)
			}
		}
		if c := fakeCalls(); len(c) != n {
			t.Errorf("%s 的动作发到了渠道：%v", who, c[n:])
		}
	}
	check("别的代理商", &machineFx{supplierFx: other, tok: other.token(), logs: m.logs}, true)

	m.f.Exec(`UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, other.Tenant)
	check("过户后的原代理商", m, true)
	m.f.Exec(`UPDATE service_instances SET tenant_id = $2, deleted_at = NOW(), status = 4 WHERE id = $1`, si, m.Tenant)
	check("已删的机器", m, false)

	// 带访问限制的密钥整个兼容层都不能用
	host2, _ := m.machine(1, fakeVMName, `{}`)
	key := m.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, m.KeyID)
	m.f.Exec(`INSERT INTO api_key_policies (api_key_id, tenant_id, created_by, scopes, ip_whitelist) VALUES ($1, $2, $3, '["read"]'::jsonb, '[]'::jsonb)`, key, m.Tenant, m.UserID)
	m.f.Later(fmt.Sprintf(`DELETE FROM api_key_policies WHERE api_key_id = %d`, key))
	accesskey_service.Install()
	t.Cleanup(func() { middleware.SetOpenAPIKeyPolicy(nil, nil) })
	n := len(fakeCalls())
	for _, face := range machineFaces {
		if r := face.do(m, host2, "off", nil); r.Status != 401 {
			t.Errorf("%s：受限密钥应被拒：%s", face.name, r)
		}
	}
	if len(fakeCalls()) != n {
		t.Error("受限密钥的动作发到了渠道")
	}
}

// 冻结的租户和本站网页一样：不能多花钱，但已有机器照样能管。
func TestMachine_FrozenTenantStillManages(t *testing.T) {
	m := newMachineFx(t, "mfrz")
	host, _ := m.machine(1, fakeVMName, `{}`)
	m.f.Exec(`UPDATE tenants SET status = 2 WHERE id = $1`, m.Tenant)
	for _, face := range machineFaces {
		if r := face.do(m, host, "reboot", nil); r.Status != 200 {
			t.Errorf("%s：%s", face.name, r)
		}
	}
}

// 重装中沿用重装前的按钮和系统列表（魔方页面提交重装后马上重读详情，没有按钮就把「管理」页签收走），点了照样拒；
// 重装失败就收掉。
func TestMachine_ReinstallingKeepsButtons(t *testing.T) {
	m := newMachineFx(t, "mkeep")
	for _, face := range machineFaces {
		fakeReset()
		host, si := m.machine(1, fakeVMName, `{}`)
		_, ctl, con, _ := face.detail(m, host)
		if len(ctl) == 0 || len(con) == 0 {
			t.Fatalf("%s：运行中应有按钮：%v %v", face.name, ctl, con)
		}
		m.f.Exec(`UPDATE service_instances SET status = 0, extra = '{"reinstalling_at": "2026-12-23 10:00:00"}'::jsonb WHERE id = $1`, si)
		_, ctl2, con2, r := face.detail(m, host)
		if fmt.Sprint(ctl2, con2) != fmt.Sprint(ctl, con) || !strings.Contains(r.Raw, "Debian 12") {
			t.Errorf("%s：重装中按钮和系统列表应和重装前一样：%v %v / %v %v", face.name, ctl, con, ctl2, con2)
		}
		if r := face.do(m, host, "off", nil); r.Status != 400 || !strings.Contains(r.Msg, "正在重装") {
			t.Errorf("%s：重装中点按钮应说明正在重装：%s", face.name, r)
		}
		m.f.Exec(`UPDATE service_instances SET extra = '{"reinstall_failed": true}'::jsonb WHERE id = $1`, si)
		if _, ctl, con, _ := face.detail(m, host); len(ctl)+len(con) > 0 {
			t.Errorf("%s：重装失败后不该有按钮：%v %v", face.name, ctl, con)
		}
	}
}

// 渠道什么都不支持：没有按钮，直接调也拒。
func TestMachine_UnsupportedChannel(t *testing.T) {
	m := newMachineFx(t, "mpln")
	host, _ := m.machine(1, fakeVMPlain, `{}`)
	for _, face := range machineFaces {
		_, ctl, con, r := face.detail(m, host)
		if len(ctl)+len(con) > 0 || r.Status != 200 {
			t.Errorf("%s 不该有按钮：%s", face.name, r)
		}
		for _, fn := range []string{"on", "hard_off", "vnc", "crack_pass", "reinstall"} {
			if r := face.do(m, host, fn, map[string]string{"password": "K0abCD12xyz", "os": "9001"}); r.Status != 400 {
				t.Errorf("%s / %s 应拒绝：%s", face.name, fn, r)
			}
		}
	}
}

// 重装：马上受理、后台做；期间再点被拒；渠道失败时不显示成正常。
func TestMachine_ReinstallInBackground(t *testing.T) {
	m := newMachineFx(t, "mrei")
	for _, face := range machineFaces {
		fakeReset()
		host, si := m.machine(1, fakeVMName, `{}`)
		hold, started := make(chan struct{}), make(chan struct{})
		fakeState.hold, fakeState.started = hold, started
		begin := time.Now()
		if r := face.do(m, host, "reinstall", map[string]string{"os": "9001"}); r.Status != 200 || time.Since(begin) > 3*time.Second {
			t.Fatalf("%s：应马上受理（用了 %v）：%s", face.name, time.Since(begin), r)
		}
		<-started
		if r := face.do(m, host, "reinstall", map[string]string{"os": "9001"}); r.Status != 400 || !strings.Contains(r.Msg, "正在重装") {
			t.Errorf("%s：重复点重装应拒绝：%s", face.name, r)
		}
		if r := face.do(m, host, "on", nil); r.Status != 400 {
			t.Errorf("%s：重装时开机应拒绝：%s", face.name, r)
		}
		close(hold)
		waitFor(t, "重装做完", func() bool { return m.state(si).Status == 1 })
		if n := strings.Count(strings.Join(fakeCalls(), ","), "reinstall"); n != 1 {
			t.Errorf("%s：渠道应只收到一次重装，收到 %d 次", face.name, n)
		}

		// 渠道失败
		fakeReset()
		fakeState.fail = "上游磁盘已满"
		if r := face.do(m, host, "reinstall", map[string]string{"os": "9001"}); r.Status != 200 {
			t.Fatalf("%s：受理应成功：%s", face.name, r)
		}
		waitFor(t, "失败记录", func() bool {
			return slices.ContainsFunc(m.actions(si), func(a actionRow) bool {
				return a.Action == "reinstall" && a.Result == "fail" && strings.Contains(a.Err, "上游磁盘已满")
			})
		})
		if r := face.do(m, host, "status", nil); r.Data["status"] != "fault" || m.state(si).Status != 0 {
			t.Errorf("%s：重装失败不能显示成正常：%s", face.name, r)
		}
	}
}

// 控制台网址：默认用下游连进来的域名，站长设了「下游控制台域名」就用它；库里被改坏的值不用。
func TestMachine_ConsoleDomain(t *testing.T) {
	m := newMachineFx(t, "mcon")
	host, _ := m.machine(1, fakeVMName, `{}`)
	open := func() *url.URL {
		t.Helper()
		r := machineFaces[0].do(m, host, "vnc", nil)
		s, _ := r.Data["url"].(string)
		u, err := url.Parse(s)
		if r.Status != 200 || err != nil {
			t.Fatalf("%s %v", r, err)
		}
		return u
	}
	if _, rc := accesskey_service.SaveDownstreamConsole(m.f.Ctx, ""); rc != code.Success {
		t.Fatalf("清空设置失败 rc=%d", rc)
	}
	def := open()
	if def.Host != "supplier.example.com" {
		t.Errorf("默认应用下游连进来的域名：%s", def)
	}
	if got, _ := accesskey_service.SaveDownstreamConsole(m.f.Ctx, " VNC.example.com/ "); got != "https://vnc.example.com" {
		t.Errorf("保存后的域名：%q", got)
	}
	defer func() { _, _ = accesskey_service.SaveDownstreamConsole(context.Background(), "") }()
	if u := open(); u.Scheme+"://"+u.Host != "https://vnc.example.com" || u.Path != "/console/novnc/console.html" || u.Query().Get("token") == "" {
		t.Errorf("应用站长设置的域名：%s", u)
	}
	m.f.Exec(`UPDATE config SET value = 'https://evil.example.com/x?y=1' WHERE key = $1`, accesskey_service.SettingDownstreamConsole)
	if u := open(); u.Host != def.Host {
		t.Errorf("改坏的设置应忽略：%s", u)
	}
}

func TestGroupImages(t *testing.T) {
	imgs := []plugin.OSImage{{ID: "1", Name: "Win2019 数据中心版"}, {ID: "2", Name: "AlmaLinux 9"}, {ID: "3", Name: "ubuntu-22.04"}, {ID: "4", Name: "私有镜像"}, {ID: "5", Name: "tpl-x", OS: "debian"}}
	names := func(gs []imageGroup) string {
		var s []string
		for _, g := range gs {
			s = append(s, fmt.Sprintf("%s:%d", g.Name, len(g.Images)))
		}
		return strings.Join(s, " ")
	}
	if got := names(groupImages(imgs, nil)); got != "Windows:1 Ubuntu:1 Debian:1 AlmaLinux:1 其他:1" {
		t.Errorf("v10 分组：%s", got)
	}
	if got := names(groupImages(imgs, financeIcons)); got != "Windows:1 Ubuntu:1 Debian:1 其他:2" {
		t.Errorf("老财务分组：%s", got)
	}
}
