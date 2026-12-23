package provisioner

// 同一个上游账号只有一个购物车（#124 exec-15）：几单同时开通，清空 → 加购 → 结算不能交错。
//
// 走真下单 → 真开通任务 → 真驱动，假上游的购物车按各自的真实行为写：
//   - 魔方业务系统 v10：每个客户账号一份；新加的放最前，商品和配置完全相同的合并成一行、数量相加；
//     结算只办指定位置那一行，按数量建几台；车空了回 400；
//   - 老魔方财务：每个客户账号一份；加购回这一件的位置 i（旧版不回）；结算带 pos 只办那几件，不带就整车结算。
//
// 需要真实 PostgreSQL 和本机回环，不连真实上游。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
)

type cartLine struct {
	pos int
	cfg string
	qty int
}

type cartHost struct {
	id   int64
	cfg  string
	paid bool
}

type cartUp struct {
	sync.Mutex
	latency   time.Duration
	noPos     bool // 老财务旧版：加购不回位置
	stale     bool // 车里先放一件上次结算失败留下的
	lines     []cartLine
	nextPos   int
	hosts     []*cartHost
	orders    map[string][]*cartHost
	log       []string
	settlePos []string
}

func newCartUp() *cartUp {
	return &cartUp{latency: 60 * time.Millisecond, orders: map[string][]*cartHost{}}
}

func (u *cartUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	form := fzForm(r)
	time.Sleep(u.latency)
	u.Lock()
	defer u.Unlock()
	w.Header().Set("Content-Type", "application/json")
	out := func(v map[string]any) { b, _ := sonic.Marshal(v); _, _ = w.Write(b) }
	build := func(ls []cartLine) (string, []any) {
		no := strconv.Itoa(900 + len(u.orders))
		ids := []any{}
		for _, l := range ls {
			for i := 0; i < l.qty; i++ {
				h := &cartHost{id: int64(300 + len(u.hosts)), cfg: l.cfg}
				u.hosts = append(u.hosts, h)
				u.orders[no] = append(u.orders[no], h)
				ids = append(ids, h.id)
			}
		}
		return no, ids
	}
	pay := func(no string) []any {
		ids := []any{}
		for _, h := range u.orders[no] {
			h.paid = true
			ids = append(ids, h.id)
		}
		return ids
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /api/v1/auth":
		out(map[string]any{"status": 200, "data": map[string]any{"jwt": "J"}})
	case "POST /zjmf_api_login":
		out(map[string]any{"status": 200, "jwt": "J"})
	case "DELETE /console/v1/cart", "POST /cart/clear":
		u.lines = nil
		u.log = append(u.log, "清空")
		out(map[string]any{"status": 200, "data": map[string]any{}})
	case "POST /console/v1/cart":
		cfg := form.Get("config_options[cpu]")
		u.log = append(u.log, "加购 "+cfg)
		merged := false
		for i := range u.lines {
			if u.lines[i].cfg == cfg {
				u.lines[i].qty++
				merged = true
			}
		}
		if !merged {
			u.lines = append([]cartLine{{cfg: cfg, qty: 1}}, u.lines...)
		}
		out(map[string]any{"status": 200})
	case "POST /console/v1/cart/settle":
		if len(u.lines) == 0 {
			out(map[string]any{"status": 400, "msg": "购物车中没有商品"})
			return
		}
		l := u.lines[0]
		u.lines = u.lines[1:]
		u.log = append(u.log, fmt.Sprintf("结算 %s×%d", l.cfg, l.qty))
		no, ids := build([]cartLine{l})
		out(map[string]any{"status": 200, "data": map[string]any{"order_id": no, "amount": 10 * l.qty, "host_ids": ids}})
	case "POST /console/v1/pay":
		pay(form.Get("id"))
		out(map[string]any{"status": 200, "code": "Paid"})
	case "POST /cart/add_to_shop":
		if u.stale {
			u.stale = false
			u.lines = append(u.lines, cartLine{pos: u.nextPos, cfg: "别的单", qty: 1})
			u.nextPos++
		}
		cfg := form.Get("configoption[12]")
		u.log = append(u.log, "加购 "+cfg)
		u.lines = append(u.lines, cartLine{pos: u.nextPos, cfg: cfg, qty: 1})
		data := map[string]any{}
		if !u.noPos {
			data["i"] = u.nextPos
		}
		u.nextPos++
		out(map[string]any{"status": 200, "data": data})
	case "POST /cart/settle":
		pos := form.Get("pos[0]")
		u.settlePos = append(u.settlePos, pos)
		var take, keep []cartLine
		for _, l := range u.lines {
			if pos == "" || strconv.Itoa(l.pos) == pos {
				take = append(take, l)
			} else {
				keep = append(keep, l)
			}
		}
		if len(take) == 0 {
			out(map[string]any{"status": 400, "msg": "购物车中没有商品"})
			return
		}
		u.lines = keep
		u.log = append(u.log, fmt.Sprintf("结算 %d 件", len(take)))
		no, ids := build(take)
		out(map[string]any{"status": 200, "data": map[string]any{"invoiceid": no, "hostid": ids}})
	case "POST /apply_credit":
		out(map[string]any{"status": 1001, "data": map[string]any{"hostid": pay(form.Get("invoiceid"))}})
	default:
		out(map[string]any{"status": 200, "data": map[string]any{"host": map[string]any{"status": "Active"},
			"host_data": map[string]any{"domainstatus": "Active"}}})
	}
}

type cartBuy struct {
	f  *routefix.Fix
	si []int64
}

// buyCart 一个客户把几种配置各一台放进购物车，一张单付款（开通时同一瞬间给每台各起一个任务）。
func buyCart(t *testing.T, plug string, up http.Handler, cpus ...string) *cartBuy {
	t.Helper()
	return buyCartWith(t, plug, up, nil, cpus...)
}

// buyCartWith 同 buyCart；before 在下单之前拿到上游地址和账号（测试用来先占住这个账号）。
func buyCartWith(t *testing.T, plug string, up http.Handler, before func(baseURL, account string), cpus ...string) *cartBuy {
	t.Helper()
	shortReplayWindow(t)
	f := routefix.New(t)
	if err := globals.InitPluginManager(f.Ctx); err != nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if !globals.PluginManager.IsEnabled(plug) {
		if err := globals.PluginManager.SetEnabled(f.Ctx, plug, true); err != nil {
			t.Skipf("skip: 启用 %s 失败: %v", plug, err)
		}
		t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(f.Ctx, plug, false) })
	}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	b := &cartBuy{f: f}
	if before != nil {
		before(srv.URL, "agent")
	}
	raw, _ := sonic.MarshalString(map[string]string{"username": "agent", "api_token": "k", "api_password": "k", "base_url": srv.URL})
	ep := f.ID(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, $3::jsonb, true) RETURNING id`,
		plug, "购物车模拟上游-"+f.Sfx, raw)
	f.Later(fmt.Sprintf(`DELETE FROM provisioner_endpoints WHERE id = %d`, ep))
	params := map[string]any{"endpoint_id": ep, "upstream_product_id": "1", "upstream_module": "idcsmart_common",
		"config_options": `{"cycle":"monthly"}`, "spec_map": `{"cpu":"cpu"}`}
	if plug == "mofang_finance" {
		params = map[string]any{"endpoint_id": ep, "upstream_pid": "1", "billingcycle": "monthly", "spec_map": `{"cpu":"12"}`}
	}
	p := f.Product(plug, params, "10.00")
	f.SelectSpec(p, "cpu", cpus...)
	uid, tid := f.Tenant("cart")
	for _, cpu := range cpus {
		if rc := cart_service.Get().Add(f.Ctx, f.Req(uid, tid), &cart_service.AddReq{ProductId: p, BillingType: 1, BillingCycle: 1,
			Specs: map[string]any{"cpu": cpu}}); rc != code.CartSuccess {
			t.Fatalf("加购 %d", rc)
		}
	}
	if _, rc := cart_service.Get().Checkout(f.Ctx, f.Req(uid, tid), nil); rc != code.CartSuccess {
		t.Fatalf("结算 %d", rc)
	}
	oid := f.ID(`SELECT id FROM orders WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, tid)
	var amt string
	if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT payable_amount::text FROM orders WHERE id = $1`, oid).Scan(&amt); err != nil {
		t.Fatal(err)
	}
	if !repo.NewOrderRepo().MarkPaid(f.Ctx, oid, "balance", amt) {
		t.Fatal("记已付款失败")
	}
	if err := service_instance_service.ProvisionFromOrder(f.Ctx, oid); err != nil {
		t.Fatal(err)
	}
	rows, err := globals.DB.Pool.Query(f.Ctx, `SELECT service_instance_id FROM order_items WHERE order_id = $1 AND service_instance_id > 0 ORDER BY id`, oid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		b.si = append(b.si, id)
	}
	if len(b.si) != len(cpus) {
		t.Fatalf("应建 %d 台实例，建了 %d", len(cpus), len(b.si))
	}
	return b
}

type cartTask struct {
	status, lastErr, ext, cpu, result string
	attempts                          int
}

func (b *cartBuy) task(t *testing.T, si int64) (v cartTask) {
	t.Helper()
	if err := globals.DB.Pool.QueryRow(b.f.Ctx, `SELECT t.status, COALESCE(t.last_error, ''), t.attempts, COALESCE(h.external_id, ''),
		       si.specs->>'cpu', COALESCE(t.result, '{}'::jsonb)::text
		  FROM service_instances si JOIN provision_tasks t ON t.service_instance_id = si.id AND t.verb = 'provision'
		  LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		 WHERE si.id = $1 ORDER BY t.id DESC LIMIT 1`, si).Scan(&v.status, &v.lastErr, &v.attempts, &v.ext, &v.cpu, &v.result); err != nil {
		t.Fatal(err)
	}
	return v
}

// settled 等到每台的开通任务有结果（成功、轮询中或失败）。
func (b *cartBuy) settled(t *testing.T) []cartTask {
	t.Helper()
	out := make([]cartTask, len(b.si))
	for i, si := range b.si {
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			out[i] = b.task(t, si)
			if (out[i].status != "queued" && out[i].status != "running") || time.Now().After(end) {
				break
			}
		}
	}
	return out
}

// checkCart 每台拿到的都是自己买的配置，上游没有付了钱却没人认领的机器。
func checkCart(t *testing.T, up *cartUp, tasks []cartTask) {
	t.Helper()
	up.Lock()
	defer up.Unlock()
	owned := map[string]bool{}
	for _, k := range tasks {
		got := "没有"
		for _, h := range up.hosts {
			if strconv.FormatInt(h.id, 10) == k.ext {
				got = h.cfg
			}
		}
		if got != k.cpu {
			t.Errorf("买 cpu=%s，拿到 %s（任务 %s，%s）", k.cpu, got, k.status, k.lastErr)
		}
		if k.ext != "" && owned[k.ext] {
			t.Errorf("上游主机 %s 给了两台实例", k.ext)
		}
		owned[k.ext] = true
	}
	for _, h := range up.hosts {
		if h.paid && !owned[strconv.FormatInt(h.id, 10)] {
			t.Errorf("上游主机 %d（cpu=%s）已经付了钱，没有实例认领", h.id, h.cfg)
		}
	}
	if t.Failed() {
		t.Logf("上游收到的顺序：%s", strings.Join(up.log, " → "))
	}
}

func TestUpstreamCartOneOrderAtATime(t *testing.T) {
	for _, plug := range []string{"zjmf", "mofang_finance"} {
		t.Run(plug, func(t *testing.T) {
			up := newCartUp()
			b := buyCart(t, plug, up, "1", "8", "16", "32")
			checkCart(t, up, b.settled(t))
		})
	}
	t.Run("mofang_finance 旧版不回位置", func(t *testing.T) {
		up := newCartUp()
		up.noPos = true
		b := buyCart(t, "mofang_finance", up, "1", "8", "16")
		checkCart(t, up, b.settled(t))
		if up.settlePos[0] != "" {
			t.Errorf("上游没回位置，结算不该带 pos: %v", up.settlePos)
		}
	})
	t.Run("对照：单台", func(t *testing.T) {
		for _, plug := range []string{"zjmf", "mofang_finance"} {
			up := newCartUp()
			b := buyCart(t, plug, up, "8")
			checkCart(t, up, b.settled(t))
			if got := strings.Join(up.log, " "); !strings.HasPrefix(got, "清空 加购 8 结算") {
				t.Errorf("%s 单台开通的步骤变了: %s", plug, got)
			}
		}
	})
}

// 老财务结算只办自己加的那一件：车里混进别的东西也不会一起买下来。
func TestFinanceSettlesOnlyItsOwnLine(t *testing.T) {
	up := newCartUp()
	up.stale = true
	b := buyCart(t, "mofang_finance", up, "8")
	checkCart(t, up, b.settled(t))
	if len(up.hosts) != 1 {
		t.Errorf("上游应只开 1 台，开了 %d 台", len(up.hosts))
	}
}

// 同一个上游账号配成两个接入点，也要排同一个队。
func TestUpstreamCartSameAccountTwoEndpoints(t *testing.T) {
	shortReplayWindow(t)
	up := newCartUp()
	srv := httptest.NewServer(up)
	defer srv.Close()
	mk := func(base, user string) *zjmfPlugin {
		return &zjmfPlugin{cfgOverride: map[string]string{"base_url": base, "username": user, "api_token": "k"}}
	}
	ps := []*zjmfPlugin{mk(srv.URL, "agent"), mk(srv.URL+"/", " Agent ")}
	var wg sync.WaitGroup
	ext := make([]string, 6)
	for i := range ext {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := ps[i%2].Provision(context.Background(), plugin.ProvisionRequest{InstanceNo: fmt.Sprintf("INS%d", i+1),
				BillingCycle: "monthly", Specs: map[string]any{"cpu": strconv.Itoa(i + 1)},
				Extra: map[string]any{"upstream_product_id": "1", "upstream_module": "idcsmart_common", "config_options": `{"cycle":"monthly"}`, "spec_map": `{"cpu":"cpu"}`}})
			if err != nil {
				t.Errorf("第 %d 台: %v", i+1, err)
				return
			}
			ext[i] = res.ExternalID
		}()
	}
	wg.Wait()
	for i, e := range ext {
		for _, h := range up.hosts {
			if strconv.FormatInt(h.id, 10) == e && h.cfg != strconv.Itoa(i+1) {
				t.Errorf("第 %d 台拿到 cpu=%s", i+1, h.cfg)
			}
		}
	}
	if len(up.hosts) != len(ext) {
		t.Errorf("应开 %d 台，开了 %d 台", len(ext), len(up.hosts))
	}
}

// holdCartElsewhere 另开一个数据库会话占住这个上游账号，相当于别的副本正在开通。
func holdCartElsewhere(t *testing.T, base, account string) (release func()) {
	t.Helper()
	conn, err := pgx.ConnectConfig(context.Background(), globals.DB.Pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(context.Background(), `SELECT pg_advisory_lock(`+cartLockIDSQL+`)`, cartLockKey(base, account)); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release = func() { once.Do(func() { _ = conn.Close(context.Background()) }) }
	t.Cleanup(release)
	return release
}

// 别的副本正占着这个上游账号：等不到就放回队列，不发给上游、不算失败次数、不转待人工；对方放开后接着开通。
// 老财务的开通不能安全重试，最怕被当成「发到过上游」转待人工，所以两种渠道都测。
func TestUpstreamCartBusyElsewhereGoesBackToQueue(t *testing.T) {
	old := cartWaitMax
	cartWaitMax = 300 * time.Millisecond
	t.Cleanup(func() { cartWaitMax = old })
	for _, plug := range []string{"zjmf", "mofang_finance"} {
		t.Run(plug, func(t *testing.T) {
			up := newCartUp()
			var release func()
			b := buyCartWith(t, plug, up, func(base, account string) { release = holdCartElsewhere(t, base, account) }, "8")
			si := b.si[0]
			var k cartTask
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if k = b.task(t, si); k.status != "running" && k.lastErr != "" {
					break
				}
			}
			if k.status != "queued" || k.attempts != 0 || !strings.Contains(k.lastErr, "排队") {
				t.Errorf("应放回队列、不算失败次数：%+v", k)
			}
			if strings.Contains(k.result, "upstream_called") {
				t.Errorf("没发到上游，不该记成发过: %s", k.result)
			}
			up.Lock()
			if len(up.log) != 0 {
				t.Errorf("别的副本占着时不该动购物车: %v", up.log)
			}
			up.Unlock()
			release()
			b.f.Exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE service_instance_id = $1 AND status = 'queued'`, si)
			pushTasks(t, si)
			checkCart(t, up, b.settled(t))
		})
	}
}

// 等着的不占数据库连接：一堆单子排队时，连接池里最多多占一个。
func TestUpstreamCartWaitersHoldNoConnection(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	const base, user = "https://cart-wait.example.com", "agent"
	unlock, err := lockUpstreamCart(context.Background(), base, user)
	if err != nil {
		t.Fatal(err)
	}
	before := globals.DB.Pool.Stat().AcquiredConns()
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, err := lockUpstreamCart(context.Background(), base, user)
			if err != nil {
				t.Errorf("应排得到: %v", err)
				return
			}
			u()
		}()
	}
	time.Sleep(200 * time.Millisecond)
	if n := globals.DB.Pool.Stat().AcquiredConns(); n > before {
		t.Errorf("30 单在等，数据库连接从 %d 个涨到 %d 个", before, n)
	}
	unlock()
	unlock() // 重复调用不出错
	wg.Wait()
	if n := globals.DB.Pool.Stat().AcquiredConns(); n >= before {
		t.Errorf("都放完了，还占着 %d 个连接（开始时 %d 个，含持锁那个）", n, before)
	}
}

func TestCartLockKey(t *testing.T) {
	same := []string{"https://up.example.com", "http://UP.example.com/", " https://up.example.com:443 "}
	for _, s := range same {
		if got := cartLockKey(s, " Agent"); got != "up.example.com|agent" {
			t.Errorf("%q → %q", s, got)
		}
	}
	if cartLockKey("https://up.example.com:8443", "agent") == cartLockKey(same[0], "agent") ||
		cartLockKey("https://up.example.com/a", "agent") == cartLockKey(same[0], "agent") ||
		cartLockKey(same[0], "other") == cartLockKey(same[0], "agent") {
		t.Error("端口、目录、账号不同的是不同的上游账号")
	}
}
