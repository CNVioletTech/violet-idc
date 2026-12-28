package zjmfcompat

// 整条链：魔方下游 → 本站（机器是从上级 Smart 进的货）→ 上级 Smart → 渠道（假的）。
// 两个 Smart 用同一个库、不同租户，中间走真 HTTP：真的 upstream 插件、真的验签、真的开放接口处理函数。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/handler/accesskey"
	sihandler "Printf/backend_template/biz/handler/service_instance"
	"Printf/backend_template/biz/handler/vmconsole"
	"Printf/backend_template/biz/handler/vmops"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app/server"
	gws "github.com/gorilla/websocket"
)

// openSite 起一个带开放接口和控制台的站，路由与 internal/app 里注册的一致；返回 http://127.0.0.1:端口。
func openSite(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(server.WithListener(ln))
	accesskey_service.Install()
	t.Cleanup(func() { middleware.SetOpenAPIKeyPolicy(nil, nil) })
	h.GET("/api/open/v1/instances/:id", middleware.ApiKeyAuth(), middleware.TenantResolver(), sihandler.GetServiceInstance)
	o := h.Group("/api/open/v1/instances", middleware.ApiKeyAuth(), middleware.TenantResolver(), accesskey.OpenAPIActor(), vmops.ActionLog(entity.ActorOpenAPI))
	o.GET("/:id/remote-status", vmops.RemoteStatus)
	o.POST("/:id/power", vmops.Power)
	o.GET("/:id/os-images", vmops.OSImages)
	o.POST("/:id/reinstall", vmops.Reinstall)
	o.POST("/:id/reset-password", vmops.ResetPassword)
	o.GET("/:id/capabilities", vmops.OpenCapabilities)
	o.GET("/:id/host", vmops.OpenHost)
	o.POST("/:id/console", vmops.Console)
	h.GET("/api/v1/console/ws/:token", vmconsole.WS)
	go func() { _ = h.Run() }()
	t.Cleanup(func() { _ = h.Close() })
	time.Sleep(200 * time.Millisecond)
	return "http://" + ln.Addr().String()
}

// resold 本站一台从上级进货的机器：上级那台是 m 名下的 upSI。
func (m *machineFx) resold(shop *machineFx, base string, upSI int64) (host, si int64) {
	m.f.T.Helper()
	ep := m.f.Endpoint("upstream")
	m.f.Exec(`UPDATE provisioner_endpoints SET config = jsonb_build_object('base_url', $2::text, 'api_key', $3::text, 'api_secret', $4::text) WHERE id = $1`,
		ep, base, m.KeyID, m.KeyValue)
	host, si = shop.host(1, "active", `{}`)
	m.f.Exec(`INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status) VALUES ($1, 'upstream', $2, $3, 'active')`,
		si, ep, fmt.Sprint(upSI))
	return
}

func TestSmartToSmart_Machine(t *testing.T) {
	m := newMachineFx(t, "s2su")
	if err := globals.PluginManager.SetEnabled(m.f.Ctx, "upstream", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), "upstream", false) })
	seller := newSupplierOn(t, m.f, "s2sd")
	m.f.Later(fmt.Sprintf(`DELETE FROM instance_action_logs WHERE tenant_id = %d`, seller.Tenant))
	shop := &machineFx{supplierFx: seller, tok: seller.token(), logs: m.logs}
	base := openSite(t)

	// 渠道的 VNC：回显
	up := gws.Upgrader{Subprotocols: []string{"binary"}, CheckOrigin: func(*http.Request) bool { return true }}
	vnc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			mt, b, err := c.ReadMessage()
			if err != nil || c.WriteMessage(mt, append([]byte("vnc:"), b...)) != nil {
				return
			}
		}
	}))
	defer vnc.Close()
	fakeState.wsURL = "ws" + strings.TrimPrefix(vnc.URL, "http")

	_, upSI := m.machine(1, fakeVMName, `{}`)
	host, si := m.resold(shop, base, upSI)
	vm := fmt.Sprintf("vm-%d", upSI)
	face := machineFaces[0]
	load := func(id int64) *entity.ServiceInstance { return repo.NewServiceInstanceRepo().FindByID(m.f.Ctx, id) }

	// 拉取信息：IP、账号、系统到了本站
	if err := service_instance_service.SyncHost(m.f.Ctx, load(si)); err != nil {
		t.Fatal(err)
	}
	h, ctl, con, r := face.detail(shop, host)
	if h["dedicatedip"] != "203.0.113.10" || h["username"] != "root" || h["os"] != "Debian 11" || !strings.Contains(fmt.Sprint(h["assignedips"]), "203.0.113.11") {
		t.Errorf("取回的资料不对：%v", h)
	}
	if fmt.Sprint(ctl) != "[on off reboot hard_off hard_reboot]" || fmt.Sprint(con) != "[crack_pass reinstall vnc]" || !strings.Contains(r.Raw, "Tpl-Deb12") {
		t.Errorf("按钮、系统不对：%v %v", ctl, con)
	}

	// 开关机、看状态
	for _, x := range [][3]string{{"off", "stop", "off"}, {"on", "start", "on"}, {"hard_off", "hard_stop", "off"}, {"hard_reboot", "hard_reboot", "on"}} {
		if r := face.do(shop, host, x[0], nil); r.Status != 200 {
			t.Fatalf("%s: %s", x[0], r)
		}
		if c := fakeCalls(); c[len(c)-1] != x[1]+" "+vm {
			t.Errorf("%s 发给渠道的是 %v", x[0], c)
		}
		if r := face.do(shop, host, "status", nil); r.Data["status"] != x[2] {
			t.Errorf("%s 之后状态应为 %s：%s", x[0], x[2], r)
		}
	}

	// 重置密码：两边都存成新的
	const pw = "K0abCD12xyz"
	if r := face.do(shop, host, "crack_pass", map[string]string{"password": pw}); r.Status != 200 {
		t.Fatalf("重置密码：%s", r)
	}
	for who, id := range map[string]int64{"上级": upSI, "本站": si} {
		if got := service_instance_service.HostCredentials(m.f.Ctx, load(id))["password"]; got != pw {
			t.Errorf("%s存的密码是 %v", who, got)
		}
	}

	// 控制台：给客户的是本站网址，两级中转后真能连到渠道
	r = face.do(shop, host, "vnc", nil)
	u, _ := url.Parse(fmt.Sprint(r.Data["url"]))
	if r.Status != 200 || u.Host != "supplier.example.com" || u.Query().Get("password") != "vncpass" || strings.Contains(r.Raw, "127.0.0.1") {
		t.Fatalf("控制台：%s", r)
	}
	ws := "ws" + strings.TrimPrefix(base, "http") + "/api/v1/console/ws/" + u.Query().Get("token")
	d := gws.Dialer{Subprotocols: []string{"binary"}, HandshakeTimeout: 5 * time.Second}
	conn, _, err := d.Dial(ws, nil)
	if err != nil {
		t.Fatalf("连控制台：%v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_ = conn.WriteMessage(gws.BinaryMessage, []byte("hi"))
	if _, b, err := conn.ReadMessage(); err != nil || string(b) != "vnc:hi" {
		t.Errorf("控制台没接到渠道：%q %v", b, err)
	}
	conn.Close()
	if _, _, err := d.Dial(ws, nil); err == nil {
		t.Error("控制台网址只能用一次")
	}

	// 重装：上级先受理、后台做，本站等到结果才算装好
	if r := face.do(shop, host, "reinstall", map[string]string{"os": "tpl-deb12"}); r.Status != 200 {
		t.Fatalf("重装：%s", r)
	}
	if r := face.do(shop, host, "on", nil); r.Status != 400 || !strings.Contains(r.Msg, "正在重装") {
		t.Errorf("重装期间应拒绝开机：%s", r)
	}
	for end := time.Now().Add(20 * time.Second); shop.state(si).Status != 1 && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
	}
	h, _, _, _ = face.detail(shop, host)
	if m.state(upSI).Status != 1 || shop.state(si).Status != 1 || h["password"] != "AfterReinstall1" || h["dedicatedip"] != "203.0.113.30" || h["os"] != "Debian 12" {
		t.Errorf("重装后：上级 %+v 本站 %+v %v", m.state(upSI), shop.state(si), h)
	}

	// 渠道报错：原因一路带到客户那里，不带上级的地址和接口路径
	fakeState.fail = "节点维护中"
	r = face.do(shop, host, "off", nil)
	fakeState.fail = ""
	if r.Status != 400 || !strings.Contains(r.Msg, "节点维护中") || strings.Contains(r.Msg, "/instances/") || strings.Contains(r.Msg, "127.0.0.1") {
		t.Errorf("渠道报错：%s", r)
	}

	// 上级的操作记录：操作人是本站的密钥，没有密码
	for _, a := range m.actions(upSI) {
		if a.Actor != "openapi" || a.Name != "访问密钥 "+m.KeyID || strings.Contains(a.Params, pw) {
			t.Errorf("上级的操作记录：%+v", a)
		}
	}
	if !slices.ContainsFunc(m.actions(upSI), func(a actionRow) bool { return a.Action == "console.read" && a.Result == "ok" }) {
		t.Errorf("上级应记下开控制台：%+v", m.actions(upSI))
	}
	if strings.Contains(m.logs.String(), pw) || strings.Contains(m.logs.String(), "AfterReinstall1") {
		t.Error("日志里有密码")
	}

	// 上级停了这台：按钮没了（能力有几分钟缓存，这里直接换个空的），操作被上级拒
	m.f.Exec(`UPDATE service_instances SET status = 2 WHERE id = $1`, upSI)
	globals.CacheClient = cache.NewMemory("s2s", time.Minute)
	n := len(fakeCalls())
	if _, ctl, con, _ := face.detail(shop, host); len(ctl)+len(con) > 0 {
		t.Errorf("上级停了的机器不该有按钮：%v %v", ctl, con)
	}
	for _, fn := range []string{"on", "vnc", "crack_pass", "reinstall"} {
		if r := face.do(shop, host, fn, map[string]string{"password": pw, "os": "9001"}); r.Status != 400 {
			t.Errorf("上级停了的机器 %s 应拒绝：%s", fn, r)
		}
	}
	if r := face.do(shop, host, "status", nil); r.Data["status"] != "suspend" {
		t.Errorf("状态应是已暂停：%s", r)
	}
	if len(fakeCalls()) != n {
		t.Errorf("动作发到了渠道：%v", fakeCalls()[n:])
	}
}

// 只读密钥：看得到机器资料，看不到密码，什么都操作不了；别人的机器看不到。
func TestSmartToSmart_ReadOnlyKey(t *testing.T) {
	m := newMachineFx(t, "s2sr")
	if err := globals.PluginManager.SetEnabled(m.f.Ctx, "upstream", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), "upstream", false) })
	seller := newSupplierOn(t, m.f, "s2sq")
	shop := &machineFx{supplierFx: seller, tok: seller.token(), logs: m.logs}
	base := openSite(t)
	// extra.access 是开通时留下的那份：重置后的新密码也会写进去，实例详情接口就从那里取
	_, upSI := m.machine(1, fakeVMName, `{"access": {"username": "root"}}`)
	if _, rc := service_instance_service.ResetVMPasswordTo(m.f.Ctx, repo.NewServiceInstanceRepo().FindByID(m.f.Ctx, upSI), "K0abCD12xyz"); rc != code.Success {
		t.Fatal(rc)
	}
	key := m.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, m.KeyID)
	m.f.Exec(`INSERT INTO api_key_policies (api_key_id, tenant_id, created_by, scopes, ip_whitelist) VALUES ($1, $2, $3, '["read"]'::jsonb, '[]'::jsonb)`, key, m.Tenant, m.UserID)
	m.f.Later(fmt.Sprintf(`DELETE FROM api_key_policies WHERE api_key_id = %d`, key))
	host, si := m.resold(shop, base, upSI)
	if err := service_instance_service.SyncHost(m.f.Ctx, repo.NewServiceInstanceRepo().FindByID(m.f.Ctx, si)); err != nil {
		t.Fatal(err)
	}
	n := len(fakeCalls())
	face := machineFaces[0]
	if h, ctl, con, _ := face.detail(shop, host); h["dedicatedip"] != "203.0.113.10" || h["password"] != "" || len(ctl)+len(con) > 0 {
		t.Errorf("只读密钥该看到 IP、看不到密码和按钮：%v %v %v", h, ctl, con)
	}
	for _, fn := range []string{"off", "vnc", "crack_pass", "reinstall"} {
		r := face.do(shop, host, fn, map[string]string{"password": "K0abCD12xyz", "os": "9001"})
		if r.Status != 400 || (fn != "reinstall" && !strings.Contains(r.Msg, "管理资源")) {
			t.Errorf("只读密钥 %s 应拒绝并说明缺权限：%s", fn, r)
		}
	}
	if len(fakeCalls()) != n || shop.state(si).Status != 1 {
		t.Errorf("动作发到了渠道、或者机器被锁住了：%v %+v", fakeCalls()[n:], shop.state(si))
	}
	// 上游编号填成别人的：什么都拿不到
	_, foreign := shop.machine(1, fakeVMName, `{}`)
	_, si2 := m.resold(shop, base, foreign)
	if err := service_instance_service.SyncHost(m.f.Ctx, repo.NewServiceInstanceRepo().FindByID(m.f.Ctx, si2)); err == nil {
		t.Error("不是这把密钥名下的机器，应读不到")
	}
}
