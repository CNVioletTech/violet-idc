package provisioner

// 新购一次买几期（#124 exec-17），走真下单 → 真开通任务 → 三种转售渠道各自的假上游：
// 开通后上游要补到和本地同一天到期；只买 1 期的不多买。Smart 对接 Smart 另测「本地年付、商品参数填月付」和后付费。
//
// 需要真实 PostgreSQL 和本机回环，不连真实上游。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/structpb"
)

type termCase struct {
	plugin string
	cfg    map[string]string
	params map[string]any
	spec   string // 商品的下拉规格值（code = cpu）
	cycle  int32  // 1 月付 / 4 年付
	qty    int32
	tick   func() // 每轮执行器之前推进一下假上游（异步开通）
}

// buyTerm 下单、付款、跑到开通完成并且没有排着的任务，返回实例的到期时间、续费同步任务条数。
func buyTerm(t *testing.T, tc termCase) (local time.Time, renewTasks int) {
	t.Helper()
	shortReplayWindow(t)
	f := routefix.New(t)
	if err := globals.InitPluginManager(f.Ctx); err != nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if !globals.PluginManager.IsEnabled(tc.plugin) {
		if err := globals.PluginManager.SetEnabled(f.Ctx, tc.plugin, true); err != nil {
			t.Skipf("skip: 启用 %s 失败: %v", tc.plugin, err)
		}
		t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(f.Ctx, tc.plugin, false) })
	}
	raw, _ := sonic.MarshalString(tc.cfg)
	ep := f.ID(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ($1, $2, $3::jsonb, true) RETURNING id`,
		tc.plugin, "补期数模拟上游-"+f.Sfx, raw)
	f.Later(fmt.Sprintf(`DELETE FROM provisioner_endpoints WHERE id = %d`, ep))
	uid, tid := f.Tenant("term")
	tc.params["endpoint_id"] = ep
	p := f.Product(tc.plugin, tc.params, "10.00")
	f.ID(`INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, currency, priority, status)
		VALUES ($1, '年付', 'prepaid', 'annually', '100', 'CNY', 10, 1) RETURNING id`, p)
	f.SelectSpec(p, "cpu", tc.spec)
	specs, _ := structpb.NewStruct(map[string]any{"cpu": tc.spec})
	resp, rc := order_service.Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, Specs: specs,
		BillingType: 1, BillingCycle: &tc.cycle, Quantity: &tc.qty})
	if rc != code.OrderSuccess {
		t.Fatalf("下单 %d", rc)
	}
	if !repo.NewOrderRepo().MarkPaid(f.Ctx, resp.OrderId, "balance", resp.PayableAmount) {
		t.Fatal("记已付款失败")
	}
	if err := service_instance_service.ProvisionFromOrder(f.Ctx, resp.OrderId); err != nil {
		t.Fatal(err)
	}
	var si int64
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT service_instance_id FROM order_items WHERE order_id = $1`, resp.OrderId).Scan(&si)
	f.Later(fmt.Sprintf(`DELETE FROM service_instance_upstream_expiry WHERE service_instance_id = %d`, si))
	var status, busy int
	var lastErr string
	for i := 0; i < 200; i++ {
		if tc.tick != nil {
			tc.tick()
		}
		f.Exec(`UPDATE provision_tasks SET next_run_at = NOW() WHERE service_instance_id = $1 AND status = 'polling'`, si)
		pushTasks(t, si)
		_ = globals.DB.Pool.QueryRow(f.Ctx, `
			SELECT si.status, si.expires_at,
			       (SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = si.id AND verb = 'renew'),
			       (SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = si.id AND status IN ('queued', 'running', 'polling')),
			       COALESCE((SELECT last_error FROM provision_tasks WHERE service_instance_id = si.id ORDER BY id DESC LIMIT 1), '')
			  FROM service_instances si WHERE si.id = $1`, si).Scan(&status, &local, &renewTasks, &busy, &lastErr)
		if status == 1 && busy == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status != 1 || busy != 0 || lastErr != "" {
		t.Fatalf("没开通好：status=%d 还有 %d 条任务没跑完，最后的错误 %q", status, busy, lastErr)
	}
	return local, renewTasks
}

func checkTerm(t *testing.T, local, upstream time.Time, bought, wantBought, tasks int) {
	t.Helper()
	t.Logf("本地到期 %s，上游到期 %s；开通后在上游补了 %d 期，续费同步任务 %d 条",
		local.Format("2006-01-02 15:04"), upstream.Format("2006-01-02 15:04"), bought, tasks)
	if bought != wantBought {
		t.Errorf("上游应补 %d 期，补了 %d 期", wantBought, bought)
	}
	if upstream.Before(local.Add(-24 * time.Hour)) {
		t.Errorf("上游 %s 就到期了，本地 %s 才到期", upstream.Format("2006-01-02"), local.Format("2006-01-02"))
	}
	if (wantBought == 0) != (tasks == 0) {
		t.Errorf("补 %d 期时续费同步任务有 %d 条", wantBought, tasks)
	}
}

func TestZJMFProvisionTopsUpTerm(t *testing.T) {
	for _, qty := range []int32{1, 3} {
		t.Run(fmt.Sprintf("买%d期", qty), func(t *testing.T) {
			fz, srv := newFakeZJMF(t)
			fz.renewCalendar = true
			local, tasks := buyTerm(t, termCase{plugin: "zjmf", cfg: zjmfTestConfig(srv.URL, false), spec: "2", cycle: 1, qty: qty,
				params: map[string]any{"upstream_product_id": "1", "config_options": `{"cycle":"monthly"}`, "spec_map": `{"cpu":"cpu"}`},
				tick: func() { // 上游买一个月，到期就是一个月后
					fz.mu.Lock()
					defer fz.mu.Unlock()
					for _, h := range fz.hosts {
						if h.due == 0 {
							h.due = time.Now().In(cstZone).AddDate(0, 1, 0).Unix()
						}
					}
				}})
			fz.mu.Lock()
			defer fz.mu.Unlock()
			for _, h := range fz.hosts {
				checkTerm(t, local, time.Unix(h.due, 0), fz.renewPays, int(qty)-1, tasks)
			}
			if len(fz.hosts) != 1 {
				t.Errorf("上游应只有一台，有 %d 台", len(fz.hosts))
			}
		})
	}
}

func TestFinanceProvisionTopsUpTerm(t *testing.T) {
	for _, qty := range []int32{1, 3} {
		t.Run(fmt.Sprintf("买%d期", qty), func(t *testing.T) {
			ff, srv := newFakeFinance(t)
			local, tasks := buyTerm(t, termCase{plugin: "mofang_finance", cfg: financeTestConfig(srv.URL, false), spec: "34", cycle: 1, qty: qty,
				params: map[string]any{"upstream_pid": "1", "spec_map": `{"cpu":"12"}`},
				tick: func() {
					ff.mu.Lock()
					defer ff.mu.Unlock()
					for _, h := range ff.hosts {
						if h.due.IsZero() {
							h.due = time.Now().In(cstZone).AddDate(0, 1, 0)
						}
					}
				}})
			ff.mu.Lock()
			defer ff.mu.Unlock()
			for _, h := range ff.hosts {
				checkTerm(t, local, h.due, ff.renewPays, int(qty)-1, tasks)
			}
		})
	}
}

// fakeSmartTerm 上游是另一套本平台：下单付款就开出实例，按「上游计费周期」给一期。
// lag > 0 时是排队开通的：头几次查还没有这台，再几次是「待开通」，然后才开好。
type fakeSmartTerm struct {
	mu      sync.Mutex
	expire  time.Time
	months  int
	periods map[int]int // 续费单 → 期数
	bought  int
	orders  int
	lag     int
	pays    int // 新购单付了几次
}

func (f *fakeSmartTerm) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := func(data any) {
		b, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": data})
		_, _ = w.Write(b)
	}
	inst := map[string]any{"id": 9, "order_id": 1, "status": 1, "name": "up-9", "expire_at": f.expire.In(cstZone).Format("2006-01-02 15:04:05")}
	path := strings.TrimPrefix(r.URL.Path, "/api/open/v1")
	var body struct {
		BillingCycle int `json:"billing_cycle"`
		Periods      int `json:"periods"`
	}
	_ = sonic.ConfigDefault.NewDecoder(r.Body).Decode(&body)
	switch {
	case path == "/orders" && r.Method == http.MethodPost:
		f.orders++
		f.months = upstreamCycleMonths[body.BillingCycle]
		f.expire = time.Now().AddDate(0, f.months, 0)
		ok(map[string]any{"order_id": 1})
	case path == "/orders/1/pay":
		f.pays++
		ok(map[string]any{})
	case path == "/instances" || path == "/instances/9":
		if f.lag > 0 {
			f.lag--
			inst["status"] = 0
		}
		switch {
		case path == "/instances/9":
			ok(inst)
		case f.lag >= 2:
			ok(map[string]any{"list": []any{}, "total": 0})
		default:
			ok(map[string]any{"list": []any{inst}, "total": 1})
		}
	case path == "/instances/9/renew":
		f.periods[100+len(f.periods)] = body.Periods
		ok(map[string]any{"order_id": 99 + len(f.periods)})
	case strings.HasSuffix(path, "/pay"):
		var id int
		_, _ = fmt.Sscanf(path, "/orders/%d/pay", &id)
		n := f.periods[id]
		f.bought += n
		f.expire = f.expire.AddDate(0, n*f.months, 0)
		ok(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestSmartUpstreamProvisionTopsUpTerm(t *testing.T) {
	for _, c := range []struct {
		name        string
		cycle, qty  int32
		billingType string
		want        int
		lag         int
	}{
		{"月付买1期", 1, 1, "1", 0, 0},
		{"月付买3期", 1, 3, "1", 2, 0},
		{"本地年付_上游参数填月付", 4, 1, "1", 11, 0},
		{"上游后付费_不按到期管", 1, 3, "2", 0, 0},
		{"月付买3期_上游过一会儿才开好", 1, 3, "1", 2, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := &fakeSmartTerm{periods: map[int]int{}, lag: c.lag}
			srv := httptest.NewServer(http.HandlerFunc(fs.handler))
			defer srv.Close()
			local, tasks := buyTerm(t, termCase{plugin: "upstream", spec: "2", cycle: c.cycle, qty: c.qty,
				cfg:    map[string]string{"base_url": srv.URL, "api_key": "ak-1", "api_secret": "up-secret"},
				params: map[string]any{"upstream_product_id": "3", "billing_type": c.billingType, "billing_cycle": "1"}})
			fs.mu.Lock()
			defer fs.mu.Unlock()
			if c.billingType != "1" {
				if fs.bought != 0 || tasks != 0 {
					t.Errorf("上游后付费不用补：补了 %d 期，任务 %d 条", fs.bought, tasks)
				}
				return
			}
			checkTerm(t, local, fs.expire, fs.bought, c.want, tasks)
			if fs.orders != 1 || fs.pays != 1 || fs.lag != 0 {
				t.Errorf("上游应只下 1 张新购单、付 1 次款，并且等到它开好：下了 %d 张、付了 %d 次、还差 %d 次才好", fs.orders, fs.pays, fs.lag)
			}
		})
	}
}

// pushTasks 只推这台机器自己的任务。不用整批认领的执行器：别的包的测试可能同时在用这个库，会把人家的任务领走。
func pushTasks(t *testing.T, si int64) {
	t.Helper()
	rows, err := globals.DB.Pool.Query(context.Background(),
		`SELECT id FROM provision_tasks WHERE service_instance_id = $1 AND status IN ('queued', 'failed', 'polling') AND next_run_at <= NOW()`, si)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		service_instance_service.KickTask(id)
	}
}
