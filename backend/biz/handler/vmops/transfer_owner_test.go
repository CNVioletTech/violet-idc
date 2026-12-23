package vmops

// 过户时上游归属一起改（#124 exec-19）：渠道把机器开在客户自己的上游用户名下时，本站过户以后走后台任务到上游改归属，
// 改完之前谁都不能用一键登录打开面板；改不成要重试、告警；不按客户归属的、别的渠道照旧，不多做一步。
//
// 走真的过户流程 → 真任务执行器 → 真驱动。假上游按 PVE 云的真代码写：普通用户只能动自己租户的机器；改归属只有管理员接口能调，
// 是异步任务（先置 transferring，最后才换主人）；已经是这个主人的回 400；正在改的时候再调会再起一个任务。需要真实 PostgreSQL。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/handler/admininst"
	"Printf/backend_template/biz/handler/instancetransfer"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/service/transfer_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
)

type pvcInst struct{ tenant, status, ip, before string }

type pvcTask struct{ inst, target, status string }

type fakePVC struct {
	sync.Mutex
	users     map[string]bool // 有没有这个租户的用户（externalId）
	insts     map[string]*pvcInst
	tasks     map[string]*pvcTask
	tickets   map[string]string // 票据 → 租户
	transfers []string          // 收到的改归属：实例>用户
	sync      []string          // 收到的暂停 / 终止
	down      bool              // 改归属接口回 502
	dropReply bool              // 改归属照做，但回包丢了
	n         int
}

func newFakePVC(t *testing.T) (*fakePVC, string) {
	f := &fakePVC{users: map[string]bool{}, insts: map[string]*pvcInst{}, tasks: map[string]*pvcTask{}, tickets: map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakePVC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	w.Header().Set("Content-Type", "application/json")
	ok := func(d any) {
		b, _ := json.Marshal(map[string]any{"code": 0, "message": "ok", "data": d})
		_, _ = w.Write(b)
	}
	fail := func(status int, msg string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"code":%d,"message":%q}`, status, msg)
	}
	var b map[string]any
	_ = json.NewDecoder(r.Body).Decode(&b)
	seg := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1"), "/"), "/")
	path := strings.Join(seg, "/")
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case path == "users/by-external":
		id := r.URL.Query().Get("id")
		if !f.users[id] {
			fail(404, "未找到对应用户")
			return
		}
		ok(map[string]any{"id": "usr-" + id, "username": "c" + id, "tenantId": "ten-" + id})
	case path == "users" && r.Method == http.MethodPost:
		id := fmt.Sprint(b["externalId"])
		f.users[id] = true
		ok(map[string]any{"userId": "usr-" + id})
	case path == "integration/sso-token":
		who := fmt.Sprint(b["externalId"])
		if uid, _ := b["userId"].(string); uid != "" {
			who = strings.TrimPrefix(uid, "usr-")
		}
		f.n++
		tk := fmt.Sprintf("tk%d", f.n)
		f.tickets[tk] = "ten-" + who
		ok(map[string]any{"ticket": tk, "loginPath": "/sso?ticket=" + tk})
	case len(seg) == 2 && seg[0] == "tasks":
		tk := f.tasks[seg[1]]
		if tk == nil {
			fail(404, "task not found")
			return
		}
		msg := ""
		if tk.status == "failed" {
			msg = "创建VPC失败"
		}
		ok(map[string]any{"id": seg[1], "type": "transfer_instance", "status": tk.status, "error": msg})
	case len(seg) >= 2 && seg[0] == "instances":
		in := f.insts[seg[1]]
		if in == nil || (bearer != "" && f.tickets[bearer] != in.tenant) {
			fail(404, "instance not found")
			return
		}
		if len(seg) == 3 && seg[2] == "transfer" {
			if bearer != "" {
				fail(403, "admin only")
				return
			}
			if f.down {
				fail(502, "bad gateway")
				return
			}
			uid := fmt.Sprint(b["userId"])
			f.transfers = append(f.transfers, seg[1]+">"+uid)
			target := "ten-" + strings.TrimPrefix(uid, "usr-")
			if !f.users[strings.TrimPrefix(uid, "usr-")] {
				fail(400, "target user not found")
				return
			}
			if target == in.tenant {
				fail(400, "instance already belongs to this user")
				return
			}
			f.n++
			id := fmt.Sprintf("task-%d", f.n)
			f.tasks[id] = &pvcTask{inst: seg[1], target: target, status: "running"}
			in.before, in.status = in.status, "transferring"
			if f.dropReply {
				f.dropReply = false
				if hj, can := w.(http.Hijacker); can {
					if c, _, err := hj.Hijack(); err == nil {
						_ = c.Close()
					}
				}
				return
			}
			ok(map[string]any{"taskId": id, "status": "transferring"})
			return
		}
		ok(map[string]any{"id": seg[1], "status": in.status, "tenantId": in.tenant, "privateIp": in.ip, "cpu": 2, "memory": 4096})
	default:
		if strings.HasSuffix(path, "/suspend") || strings.HasSuffix(path, "/terminate") {
			f.sync = append(f.sync, fmt.Sprintf("%s（上游主人 %s，状态 %s）", seg[len(seg)-1], f.insts["inst-sold"].tenant, f.insts["inst-sold"].status))
		}
		_, _ = io.WriteString(w, `{"code":0,"message":"ok","data":{}}`)
	}
}

// finish 上游把正在改的归属都做完（换主人、换内网 IP、恢复原来的状态）；success=false 就是做失败了（主人不变、标成 error）。
func (f *fakePVC) finish(success bool) {
	f.Lock()
	defer f.Unlock()
	for _, tk := range f.tasks {
		if tk.status != "running" {
			continue
		}
		in := f.insts[tk.inst]
		if !success {
			tk.status, in.status = "failed", "error"
			continue
		}
		tk.status, in.status, in.tenant, in.ip = "success", in.before, tk.target, "10.0.9.9"
	}
}

func (f *fakePVC) set(fn func()) { f.Lock(); defer f.Unlock(); fn() }

func (f *fakePVC) sent() []string {
	f.Lock()
	defer f.Unlock()
	return append([]string(nil), f.transfers...)
}

// moveCase 一次过户的场景：A 有两台（sold 过户走，keep 留着），B、C 是买家。
type moveCase struct {
	t          *testing.T
	f          *fakePVC
	srv        string
	ta, tb, tc int64
	sold, keep int64
}

func newMoveCase(t *testing.T, pluginName, extra string) *moveCase {
	t.Helper()
	f, srv := newFakePVC(t)
	cfg := fmt.Sprintf(`{"base_url":%q,"api_key":"fake"%s}`, srv, extra)
	m := &moveCase{t: t, f: f, srv: srv}
	m.ta, m.sold = ownSetup(t, pluginName, "inst-sold", cfg)
	_, m.keep = ownSetup(t, pluginName, "inst-keep", cfg)
	m.tb, _ = ownSetup(t, pluginName, "inst-b", cfg)
	m.tc, _ = ownSetup(t, pluginName, "inst-c", cfg)
	m.exec(`UPDATE service_instances SET tenant_id = $1 WHERE id = $2`, m.ta, m.keep)
	m.exec(`UPDATE service_instances SET billing_cycle = 'monthly', current_price = '59.90', expires_at = NOW() + INTERVAL '20 days',
		next_billing_at = NOW() + INTERVAL '20 days' WHERE id = ANY($1)`, []int64{m.sold, m.keep})
	a := fmt.Sprint(m.ta)
	f.users[a] = true
	f.insts["inst-sold"] = &pvcInst{tenant: "ten-" + a, status: "running", ip: "10.0.1.5"}
	f.insts["inst-keep"] = &pvcInst{tenant: "ten-" + a, status: "running", ip: "10.0.1.6"}
	prev := transfer_service.Enabled(context.Background())
	_ = transfer_service.SetEnabled(context.Background(), true)
	t.Cleanup(func() {
		ctx, pool := context.Background(), globals.DB.Pool
		_ = transfer_service.SetEnabled(ctx, prev)
		tenants, insts := []int64{m.ta, m.tb, m.tc}, []int64{m.sold, m.keep}
		_, _ = pool.Exec(ctx, `DELETE FROM provision_task_reviews WHERE task_id IN (SELECT id FROM provision_tasks WHERE service_instance_id = ANY($1))`, insts)
		_, _ = pool.Exec(ctx, `DELETE FROM provision_tasks WHERE service_instance_id = ANY($1)`, insts)
		_, _ = pool.Exec(ctx, `DELETE FROM instance_transfers WHERE service_instance_id = ANY($1)`, insts)
		_, _ = pool.Exec(ctx, `DELETE FROM provisioner_accounts WHERE tenant_id = ANY($1)`, tenants)
		_, _ = pool.Exec(ctx, `DELETE FROM tenant_messages WHERE tenant_id = ANY($1)`, tenants)
	})
	return m
}

func (m *moveCase) exec(q string, args ...any) {
	m.t.Helper()
	if _, err := globals.DB.Pool.Exec(context.Background(), q, args...); err != nil {
		m.t.Fatalf("%s: %v", q, err)
	}
}

func (m *moveCase) actor(tenant int64) (transfer_service.Actor, string) {
	var (
		uid  int64
		name string
	)
	if err := globals.DB.Pool.QueryRow(context.Background(),
		`SELECT u.id, u.username FROM tenants t JOIN users u ON u.id = t.user_id WHERE t.id = $1`, tenant).Scan(&uid, &name); err != nil {
		m.t.Fatal(err)
	}
	return transfer_service.Actor{TenantID: tenant, UserID: uid, Role: "owner", Name: "x", IP: "198.51.100.1"}, name
}

// accept 客户自助过户：from 发起、to 接受。
func (m *moveCase) accept(from, to int64) {
	m.t.Helper()
	ctx := context.Background()
	af, _ := m.actor(from)
	at, name := m.actor(to)
	v, ret, why := transfer_service.Create(ctx, af, transfer_service.CreateReq{ServiceInstanceID: m.sold, Target: name})
	if v == nil {
		m.t.Fatalf("发起过户 code=%d %v", ret, why)
	}
	if _, ret, why = transfer_service.Accept(ctx, at, v.Id); ret != code.Success {
		m.t.Fatalf("接受过户 code=%d %v", ret, why)
	}
	if got := m.owner(); got != to {
		m.t.Fatalf("本站归属=%d，应为 %d", got, to)
	}
}

func (m *moveCase) owner() (tid int64) {
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT tenant_id FROM service_instances WHERE id = $1`, m.sold).Scan(&tid)
	return tid
}

// adminMove 后台过户。
func (m *moveCase) adminMove(to int64) map[string]any {
	m.t.Helper()
	r := noteEngine()
	r.Group("/admin/service-instances", AdminOps(), ActionLog(entity.ActorAdmin)).POST("/:id/transfer", admininst.Transfer)
	return callJSON(m.t, r, "POST", fmt.Sprintf("/admin/service-instances/%d/transfer", m.sold), 0, fmt.Sprintf(`{"tenant_id":%d}`, to))
}

// task 这台机器最新的一条改归属任务。
func (m *moveCase) task() (id int64, status, lastErr string, attempts int) {
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT id, status, COALESCE(last_error, ''), attempts FROM provision_tasks
		WHERE service_instance_id = $1 AND verb = 'transfer' ORDER BY id DESC LIMIT 1`, m.sold).Scan(&id, &status, &lastErr, &attempts)
	return
}

// settle 把这台机器到点的任务都做完。只推自己的任务，不用整批认领的执行器：别的包的测试可能同时在用这个库。
// 排在「上游正在改归属」后面的不算到点。
func (m *moveCase) settle() {
	m.t.Helper()
	for i := 0; i < 600; i++ {
		var (
			running bool
			due     []int64
		)
		if err := globals.DB.Pool.QueryRow(context.Background(), `
			SELECT COALESCE(bool_or(status = 'running'), false),
			       COALESCE(array_agg(id) FILTER (WHERE status IN ('queued', 'failed', 'polling') AND attempts < max_attempts AND next_run_at <= NOW()
			           AND NOT EXISTS (SELECT 1 FROM provision_tasks o WHERE o.service_instance_id = t.service_instance_id AND o.id <> t.id
			                             AND o.verb = 'transfer' AND o.status = 'polling')), '{}')
			  FROM provision_tasks t WHERE service_instance_id = $1`, m.sold).Scan(&running, &due); err != nil {
			m.t.Fatal(err)
		}
		if !running && len(due) == 0 {
			return
		}
		if !running {
			service_instance_service.KickTask(due[0])
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.t.Fatal("任务一直没跑完")
}

// tick 时间推到下一轮，没做完的任务都再推一次（该排队的推了也不会做）。
func (m *moveCase) tick() {
	m.t.Helper()
	m.settle()
	rows, err := globals.DB.Pool.Query(context.Background(), `UPDATE provision_tasks SET next_run_at = NOW() - INTERVAL '1 second'
		WHERE service_instance_id = $1 AND status IN ('queued', 'failed', 'polling') RETURNING id`, m.sold)
	if err != nil {
		m.t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		m.t.Fatal(err)
	}
	for _, id := range ids {
		service_instance_service.KickTask(id)
	}
	time.Sleep(50 * time.Millisecond)
	m.settle()
}

// panel 某个客户在某台机器上点「打开面板」：返回码、拿到的登录票据。
func (m *moveCase) panel(tenant, si int64) (string, string) {
	m.t.Helper()
	r := noteEngine()
	r.Group("/api/v1/service-instances", ActionLog(entity.ActorUser)).POST("/:id/actions/:key", admininst.RunAction)
	res := callJSON(m.t, r, "POST", fmt.Sprintf("/api/v1/service-instances/%d/actions/panel_login", si), tenant, `{}`)
	d, _ := res["data"].(map[string]any)
	open := fmt.Sprint(d["open_url"])
	return fmt.Sprint(res["code"]), open[strings.LastIndex(open, "=")+1:]
}

// touch 拿着票据在上游面板里动一台机器，返回 HTTP 状态。
func (m *moveCase) touch(ticket, inst string) int {
	m.t.Helper()
	req, _ := http.NewRequest("POST", m.srv+"/api/v1/instances/"+inst+"/reset-password", strings.NewReader(`{"password":"x"}`))
	req.Header.Set("Authorization", "Bearer "+ticket)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// syncAlerts 「上游没同步上」的告警一共发了几次。
func syncAlerts(t *testing.T) (n float64) {
	t.Helper()
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() != "billing_money_critical_failures_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, lp := range m.GetLabel() {
				if lp.GetName() == "scenario" && lp.GetValue() == alert.ScenarioRemoteSyncFailed {
					n += m.GetCounter().GetValue()
				}
			}
		}
	}
	return n
}

const panelWait = "68232"

func (m *moveCase) wantClosed(when string, tenant, si int64) {
	m.t.Helper()
	if c, _ := m.panel(tenant, si); c != panelWait {
		m.t.Errorf("%s：打开面板返回 %s，应拒绝（%s）", when, c, panelWait)
	}
}

// wantDone 上游已经是 to 的：to 能动这台机器，from 开面板恢复正常、但动不了这台。
func (m *moveCase) wantDone(from, to int64) {
	m.t.Helper()
	if got, want := m.f.insts["inst-sold"].tenant, fmt.Sprintf("ten-%d", to); got != want {
		m.t.Errorf("上游归属=%s，应为 %s", got, want)
	}
	c, tk := m.panel(to, m.sold)
	if c != fmt.Sprint(code.Success) {
		m.t.Fatalf("改完以后新主人打不开面板：%s", c)
	}
	if got := m.touch(tk, "inst-sold"); got != 200 {
		m.t.Errorf("新主人在上游面板里动这台机器 → %d，应为 200", got)
	}
	if from != m.ta {
		return
	}
	c, tk = m.panel(from, m.keep)
	if c != fmt.Sprint(code.Success) {
		m.t.Fatalf("改完以后旧主人自己留下的那台打不开面板：%s", c)
	}
	if got := m.touch(tk, "inst-keep"); got != 200 {
		m.t.Errorf("旧主人动自己留下的那台 → %d，应为 200", got)
	}
	if got := m.touch(tk, "inst-sold"); got != 404 {
		m.t.Errorf("旧主人在上游面板里还能动已经过户的机器 → %d，应为 404", got)
	}
}

func TestTransferMovesUpstreamOwner(t *testing.T) {
	for _, way := range []string{"客户过户", "后台过户"} {
		t.Run(way, func(t *testing.T) {
			m := newMoveCase(t, "pvecloud", "")
			if way == "客户过户" {
				m.accept(m.ta, m.tb)
			} else if res := m.adminMove(m.tb); fmt.Sprint(res["code"]) != fmt.Sprint(code.Success) || m.owner() != m.tb {
				t.Fatalf("后台过户 %v，归属 %d", res, m.owner())
			}
			m.settle()
			// 上游还在改：旧主人用留下的那台、新主人用这台都打不开面板
			m.wantClosed("上游还在改（旧主人）", m.ta, m.keep)
			m.wantClosed("上游还在改（新主人）", m.tb, m.sold)
			m.tick()
			if _, st, e, _ := m.task(); st != "polling" {
				t.Errorf("上游任务没做完时本站任务 status=%q（%s），应为 polling", st, e)
			}
			m.f.finish(true)
			m.tick()
			if _, st, e, _ := m.task(); st != "succeeded" {
				t.Fatalf("改归属任务 status=%q（%s），应为 succeeded", st, e)
			}
			if got := m.f.sent(); len(got) != 1 || got[0] != fmt.Sprintf("inst-sold>usr-%d", m.tb) {
				t.Errorf("发给上游的改归属=%v，应只有一次、改到新主人", got)
			}
			m.wantDone(m.ta, m.tb)
			// 内网 IP 变了，主机信息跟着刷新
			var ip string
			_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT COALESCE(main_ip, '') FROM service_instance_hosts WHERE service_instance_id = $1`, m.sold).Scan(&ip)
			if ip != "10.0.9.9" {
				t.Errorf("主机行 IP=%q，应刷新成 10.0.9.9", ip)
			}
		})
	}
}

// 上游自己改失败了：机器在上游是错误状态、主人没变，自动重发会把机器弄得更乱，直接转待人工并告警；期间面板一直不开；
// 管理员处理好点重试再改。
func TestTransferUpstreamTaskFailed(t *testing.T) {
	m := newMoveCase(t, "pvecloud", "")
	alerts := syncAlerts(t)
	m.accept(m.ta, m.tb)
	m.settle()
	m.f.finish(false)
	m.tick()
	id, st, e, _ := m.task()
	if st != "failed" || !strings.Contains(e, "创建VPC失败") {
		t.Fatalf("任务 status=%q last_error=%q，应失败并写明上游原因", st, e)
	}
	m.tick()
	if got := m.f.sent(); len(got) != 1 {
		t.Errorf("上游改失败以后又自动发了：%v", got)
	}
	if got := syncAlerts(t) - alerts; got != 1 {
		t.Errorf("告警 %v 次，应为 1 次", got)
	}
	m.wantClosed("上游改失败、还没处理", m.ta, m.keep)
	m.f.set(func() { m.f.insts["inst-sold"].status = "running" })
	if err := service_instance_service.RetryTaskByID(context.Background(), id, service_instance_service.TaskActor{Type: entity.ActorAdmin, ID: 1}); err != nil {
		t.Fatal(err)
	}
	m.settle()
	m.f.finish(true)
	m.tick()
	m.wantDone(m.ta, m.tb)
}

// 管理员到上游手工改好、把任务关掉：面板恢复。
func TestTransferTaskClosedByAdminReopensPanel(t *testing.T) {
	m := newMoveCase(t, "pvecloud", "")
	m.accept(m.ta, m.tb)
	m.settle()
	m.f.finish(false)
	m.tick()
	id, _, _, _ := m.task()
	m.wantClosed("待人工", m.ta, m.keep)
	m.f.set(func() { in := m.f.insts["inst-sold"]; in.tenant, in.status = fmt.Sprintf("ten-%d", m.tb), "running" })
	m.exec(`INSERT INTO provision_task_reviews (task_id, closed_at, closed_by) VALUES ($1, NOW(), 1)`, id)
	m.wantDone(m.ta, m.tb)
}

// 上游连不上 / 回包丢了：本站过户照样生效，任务退避重试；上游已经在改的不重发。
func TestTransferUpstreamRetry(t *testing.T) {
	t.Run("上游暂时不可用", func(t *testing.T) {
		m := newMoveCase(t, "pvecloud", "")
		m.f.down = true
		alerts := syncAlerts(t)
		m.accept(m.ta, m.tb)
		m.settle()
		if got := syncAlerts(t) - alerts; got != 1 {
			t.Errorf("第一次没成告警 %v 次，应为 1 次", got)
		}
		if _, st, _, n := m.task(); st != "failed" || n != 1 {
			t.Errorf("任务 status=%q attempts=%d，应失败 1 次、等着重试", st, n)
		}
		m.wantClosed("上游不可用", m.ta, m.keep)
		m.f.set(func() { m.f.down = false })
		m.tick()
		m.f.finish(true)
		m.tick()
		m.wantDone(m.ta, m.tb)
	})
	t.Run("上游收到了但回包丢了", func(t *testing.T) {
		m := newMoveCase(t, "pvecloud", "")
		m.f.dropReply = true
		m.accept(m.ta, m.tb)
		m.settle()
		m.tick()
		m.tick()
		if got := m.f.sent(); len(got) != 1 {
			t.Errorf("上游正在改，又发了一次：%v", got)
		}
		m.f.finish(true)
		m.tick()
		m.wantDone(m.ta, m.tb)
	})
}

// 上游一直没做完：超过轮询上限按失败重试，但只查进度、不重新发起；做完了照样收尾。
func TestTransferUpstreamTooSlow(t *testing.T) {
	m := newMoveCase(t, "pvecloud", "")
	m.accept(m.ta, m.tb)
	m.settle()
	m.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('polling_since', NOW() - INTERVAL '31 minutes') WHERE service_instance_id = $1`, m.sold)
	m.tick()
	if _, st, e, n := m.task(); st != "failed" || n != 1 || !strings.Contains(e, "改归属") {
		t.Errorf("任务 status=%q attempts=%d last_error=%q，应按失败 1 次算", st, n, e)
	}
	m.wantClosed("上游一直没做完", m.ta, m.keep)
	m.f.finish(true)
	m.tick()
	if got := m.f.sent(); len(got) != 1 {
		t.Errorf("上游还在做，又发了一次：%v", got)
	}
	m.wantDone(m.ta, m.tb)
}

// 上一次还没改成又转给别人：只认最后的主人；最早的主人在上游改完之前也不能开面板。
func TestTransferTwiceEndsAtLastOwner(t *testing.T) {
	m := newMoveCase(t, "pvecloud", "")
	m.f.down = true
	m.accept(m.ta, m.tb)
	m.settle()
	if res := m.adminMove(m.tc); fmt.Sprint(res["code"]) != fmt.Sprint(code.Success) {
		t.Fatalf("后台过户 %v", res)
	}
	m.settle()
	m.wantClosed("转了两手、上游还没改（最早的主人）", m.ta, m.keep)
	m.f.set(func() { m.f.down = false })
	m.tick()
	m.f.finish(true)
	m.tick()
	if got := m.f.sent(); len(got) != 1 || got[0] != fmt.Sprintf("inst-sold>usr-%d", m.tc) {
		t.Errorf("发给上游的改归属=%v，应只改到最后的主人", got)
	}
	m.wantDone(m.ta, m.tc)
}

// 上游正在改归属（关机、换网、再开机）的时候，同一台机器的暂停、退订要排在后面，不然刚停又被开起来。
func TestLifecycleWaitsForTransfer(t *testing.T) {
	for verb, status := range map[string]int{service_instance_service.VerbSuspend: 2, service_instance_service.VerbTerminate: 4} {
		t.Run(verb, func(t *testing.T) {
			m := newMoveCase(t, "pvecloud", "")
			m.accept(m.ta, m.tb)
			m.settle()
			m.exec(`UPDATE service_instances SET status = $2 WHERE id = $1`, m.sold, status)
			out := service_instance_service.SyncRemoteByID(context.Background(), m.sold,
				service_instance_service.SyncRequest{Verb: verb, Trigger: service_instance_service.TriggerAdmin})
			m.tick() // 上游还在改：再查一次进度，后面排着的不动
			if len(m.f.sync) != 0 {
				t.Errorf("上游正在改归属，却直接发了过去：%v（%+v）", m.f.sync, out)
			}
			m.f.finish(true)
			m.tick()
			m.tick()
			want := fmt.Sprintf("%s（上游主人 ten-%d，状态 running）", verb, m.tb)
			if len(m.f.sync) != 1 || m.f.sync[0] != want {
				t.Errorf("改完以后上游收到 %v，应为 [%s]", m.f.sync, want)
			}
		})
	}
}

// 机器正在开通（这一次用的是旧主人的上游用户，还没有机器编号）：后台过户先等它开完。
func TestAdminTransferWaitsForRunningProvision(t *testing.T) {
	m := newMoveCase(t, "pvecloud", "")
	m.exec(`INSERT INTO provision_tasks (service_instance_id, tenant_id, verb, status, attempts, max_attempts, locked_by, locked_at, created_at, updated_at)
		VALUES ($1, $2, 'provision', 'running', 0, 5, 'other', NOW(), NOW(), NOW())`, m.sold, m.ta)
	if res := m.adminMove(m.tb); fmt.Sprint(res["code"]) != fmt.Sprint(code.TransferTaskRunning) || m.owner() != m.ta {
		t.Errorf("后台过户 %v，归属 %d；应拒绝（%d）、归属不变", res, m.owner(), code.TransferTaskRunning)
	}
	m.exec(`UPDATE provision_tasks SET status = 'succeeded' WHERE service_instance_id = $1`, m.sold)
	res := m.adminMove(m.tb)
	d, _ := res["data"].(map[string]any)
	if n, _ := d["notice"].(map[string]any); m.owner() != m.tb || n["verb"] != "transfer" || n["remote_sync"] != "queued" {
		t.Errorf("开完以后后台过户 %v，归属 %d；应转过去并带上「上游接着改」的提示", res, m.owner())
	}
}

// 对照：机器不挂在客户名下、或别的渠道，过户照旧，不落任务、不碰上游。
func TestTransferWithoutCustomerOwnership(t *testing.T) {
	for name, c := range map[string][2]string{
		"关了按客户归属": {"pvecloud", `,"per_customer":"false","default_user_id":"usr-fixed"`},
		"别的渠道":    {"proxmox", ``},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMoveCase(t, c[0], c[1])
			m.accept(m.ta, m.tb)
			if res := m.adminMove(m.tc); fmt.Sprint(res["code"]) != fmt.Sprint(code.Success) || m.owner() != m.tc {
				t.Fatalf("后台过户 %v，归属 %d", res, m.owner())
			}
			if id, _, _, _ := m.task(); id != 0 {
				t.Errorf("不该落改归属任务，却落了 #%d", id)
			}
			if got := m.f.sent(); len(got) != 0 {
				t.Errorf("不该动上游，却发了 %v", got)
			}
			if c, _ := m.panel(m.ta, m.keep); c == panelWait {
				t.Error("没有改归属这回事，不该说「过户同步中」")
			}
		})
	}
}

// 过户前就能看出来会不会动机器（页面据此提示会重启、内网 IP 可能变）。
func TestTransferTellsMayRestart(t *testing.T) {
	for name, c := range map[string]struct {
		extra string
		want  bool
	}{"按客户归属": {"", true}, "固定用户": {`,"per_customer":"false","default_user_id":"usr-fixed"`, false}} {
		t.Run(name, func(t *testing.T) {
			m := newMoveCase(t, "pvecloud", c.extra)
			ctx := context.Background()
			af, _ := m.actor(m.ta)
			at, to := m.actor(m.tb)
			flag := func(v any) bool {
				raw, _ := json.Marshal(v)
				var o map[string]any
				_ = json.Unmarshal(raw, &o)
				b, _ := o["may_restart"].(bool)
				return b
			}
			r := noteEngine()
			r.GET("/api/v1/instance-transfers/check", func(_ context.Context, c *app.RequestContext) {
				c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(af.UserID)})
			}, instancetransfer.Check)
			chk := callJSON(t, r, "GET", fmt.Sprintf("/api/v1/instance-transfers/check?service_instance_id=%d", m.sold), m.ta, "")
			if got := flag(chk["data"]); got != c.want {
				t.Errorf("发起前检查 may_restart=%v，应为 %v", got, c.want)
			}
			v, _, _ := transfer_service.Create(ctx, af, transfer_service.CreateReq{ServiceInstanceID: m.sold, Target: to})
			if got := flag(v); got != c.want {
				t.Errorf("过户单（发起方）may_restart=%v，应为 %v", got, c.want)
			}
			list, _ := transfer_service.Get(ctx, at, v.Id)
			if got := flag(list); got != c.want {
				t.Errorf("过户单（接收方）may_restart=%v，应为 %v", got, c.want)
			}
		})
	}
}

// 改归属转了待人工：给管理员发一条运营提醒，处理好之前不重复发；正常过户的不发。
func TestTransferFailedNoticesOps(t *testing.T) {
	const event = "upstream.transfer_failed"
	ctx := context.Background()
	notices := func(m *moveCase, want int) (out []string) {
		m.t.Helper()
		for i := 0; i < 150; i++ {
			rows, err := globals.DB.Pool.Query(ctx, `SELECT DISTINCT ON (content, date_trunc('second', created_at)) subject || E'\n' || content FROM notification_logs
				WHERE event = $1 AND tenant_id = 0 AND content LIKE '%' || $2 || '%'`, event, fmt.Sprintf("实例 %d「", m.sold))
			if err != nil {
				m.t.Fatal(err)
			}
			if out, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				m.t.Fatal(err)
			}
			if want > 0 && len(out) >= want || want == 0 && i >= 15 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		return out
	}
	reset := func(m *moveCase) {
		m.exec(`UPDATE provision_tasks SET result = result || jsonb_build_object('ops_noticed_at', NOW() - INTERVAL '2 hours') WHERE result ? 'ops_noticed_at'`)
	}
	m := newMoveCase(t, "pvecloud", "")
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE event = $1`, event)
	})
	reset(m)
	m.accept(m.ta, m.tb)
	m.settle()
	m.f.finish(false)
	m.tick()
	id, _, _, _ := m.task()
	for i := 0; i < 3; i++ {
		service_instance_service.RequeueAndNoticeTasks(ctx)
	}
	got := notices(m, 1)
	if len(got) != 1 || !strings.Contains(got[0], fmt.Sprintf("#%d", id)) || strings.Contains(got[0], "{") {
		t.Fatalf("应只提醒一次、写明任务号、没有没替换的变量，得到 %d 条：%v", len(got), got)
	}
	t.Log(got[0])
	reset(m)
	service_instance_service.RequeueAndNoticeTasks(ctx)
	if got = notices(m, 1); len(got) != 1 {
		t.Errorf("还没处理，第二天又提醒了：%d 条", len(got))
	}

	// 对照：正常过户做完的不提醒
	ok := newMoveCase(t, "pvecloud", "")
	ok.accept(ok.ta, ok.tb)
	ok.settle()
	ok.f.finish(true)
	ok.tick()
	service_instance_service.RequeueAndNoticeTasks(ctx)
	if got = notices(ok, 0); len(got) != 0 {
		t.Errorf("正常过户不该提醒：%v", got)
	}
}
