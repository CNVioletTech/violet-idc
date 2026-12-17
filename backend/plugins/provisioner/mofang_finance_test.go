package provisioner

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/conformance"
	"Printf/backend_template/plugins/provisioner/mfapi"

	"github.com/bytedance/sonic"
)

// fakeFinance 模拟一套老魔方财务上游（协议来自 v10 下游代码的 finance 分支）。
type fakeFinance struct {
	upgraded       map[string]string
	upgradeInvoice int64
	upgradePaid    bool

	t              *testing.T
	mu             sync.Mutex
	calls          []string
	byToken        map[string]*ffHost
	hosts          map[int64]*ffHost
	invoices       map[int64]*ffHost
	cartPID        string
	nextHost       int64
	nextInvoice    int64
	insufficient   bool // 余额不足
	creditLimitOK  bool // 信用额可用
	failApplyOnce  bool
	renewInvoices  map[int64]*ffHost
	renewFixedDays bool   // 续费按固定天数往后推（月 / 季 / 年 = 30 / 90 / 365 天）；默认按日历（financeCycleStep）
	cartCycle      string // 最近一次加购提交的周期
	// setConfig 非空时回 cart/set_config（数量型配置项的下单前核对要读它）；空时按未知接口报错
	setConfig func(cycle string) map[string]any
	lastCart  url.Values // 最近一次加购提交的整张表单

	// 续费到期日（RenewUntil 测试用）
	renewPays            int  // 续费账单付款次数
	failRenewPayAt       int  // 第几次续费付款失败（不生效），0 = 不失败
	dropRenewPayRespOnce bool // 下一次续费付款生效了，但回包报错
}

type ffHost struct {
	id, invoiceID int64
	paid          bool
	status        string
	renewed       int
	lastCycle     string
	due           time.Time      // 到期时间，零值 = 默认 Unix 1800000000；续费付款生效时按周期往后推
	dueRaw        any            // 非 nil 时 nextduedate 原样回它（测格式；续费后不会变）
	dueFormat     string         // 非空时 nextduedate 按这个格式回当前到期时间（东八区，续费后跟着变）
	dueLoc        *time.Location // dueFormat 按哪个时区格式化（上游服务器的时区），nil = 东八区
	omitDue       bool           // 不给 nextduedate
}

// ffFixedDays 假上游按固定天数续时，各周期是几天。
var ffFixedDays = map[string]int{"monthly": 30, "quarterly": 90, "annually": 365}

// ffRenewStep 假上游续一期后到期日怎么往后推：按日历（financeCycleStep）或按固定天数。
func ffRenewStep(due time.Time, cycle string, fixedDays bool) time.Time {
	if fixedDays {
		return due.Add(time.Duration(ffFixedDays[cycle]) * 24 * time.Hour)
	}
	if at := financeCycleStep(due, cycle); at != nil {
		return at(1)
	}
	return due
}

func (h *ffHost) dueTime() time.Time {
	if h.due.IsZero() {
		return time.Unix(1800000000, 0)
	}
	return h.due
}

func (f *fakeFinance) write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	b, _ := sonic.Marshal(v)
	_, _ = w.Write(b)
}

func (f *fakeFinance) fail(w http.ResponseWriter, msg string) {
	f.write(w, map[string]any{"status": 400, "msg": msg})
}

func (f *fakeFinance) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	form := fzForm(r)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	switch r.URL.Path {
	case "/zjmf_api_login":
		if form.Get("username") != "agent" || form.Get("password") != "apipw" {
			f.fail(w, "鉴权失败")
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "ok", "jwt": "F1"})
		return
	case "/api/product/list":
		f.write(w, map[string]any{"status": 200, "msg": "请求成功", "data": map[string]any{"list": []any{
			map[string]any{"id": 1, "name": "十堰电信 - A", "type": "dcimcloud", "gid": 15},
			map[string]any{"id": 2, "name": "免费试用", "type": "other", "gid": 15},
		}}})
		return
	}
	if r.Header.Get("Authorization") != "Bearer F1" {
		f.write(w, map[string]any{"status": 401, "msg": "login_expired"})
		return
	}
	hostOf := func(key string) *ffHost {
		id, _ := strconv.ParseInt(form.Get(key), 10, 64)
		return f.hosts[id]
	}
	switch r.URL.Path {
	case "/cart/clear":
		tok := form.Get("downstream_token")
		if tok == "" || form.Get("downstream_id") == "" || form.Get("downstream_url") == "" {
			f.fail(w, "缺少 downstream 身份")
			return
		}
		if h, ok := f.byToken[tok]; ok {
			if h.paid {
				f.write(w, map[string]any{"status": 400, "msg": "订单已开通", "hostid": h.id, "domainstatus": h.status})
				return
			}
			f.write(w, map[string]any{"status": 200, "hostid": h.id, "invoiceid": h.invoiceID})
			return
		}
		f.write(w, map[string]any{"status": 200, "msg": "ok"})
	case "/cart/add_to_shop":
		if form.Get("billingcycle") == "" || form.Get("host") == "" || form.Get("password") == "" || form.Get("qty") != "1" || form.Get("currencyid") != "1" {
			f.fail(w, "加购参数不对: "+form.Encode())
			return
		}
		f.cartCycle = form.Get("billingcycle")
		f.lastCart = form
		if form.Get("pid") == "1" && form.Get("configoption[12]") != "34" {
			f.fail(w, "配置项缺失: "+form.Encode())
			return
		}
		f.cartPID = form.Get("pid")
		f.write(w, map[string]any{"status": 200})
	case "/cart/set_config":
		if f.setConfig == nil {
			f.fail(w, "unknown "+r.Method+" "+r.URL.Path)
			return
		}
		f.write(w, f.setConfig(form.Get("billingcycle")))
	case "/cart/settle":
		tok := form.Get("downstream_token")
		if tok == "" {
			f.fail(w, "settle 缺少 downstream_token")
			return
		}
		f.nextHost++
		h := &ffHost{id: 300 + f.nextHost, status: "Pending"}
		f.byToken[tok] = h
		f.hosts[h.id] = h
		if f.cartPID == "2" { // 免费商品：结算即开通
			h.paid = true
			f.write(w, map[string]any{"status": 1001, "data": map[string]any{"hostid": []any{h.id}}})
			return
		}
		f.nextInvoice++
		h.invoiceID = 500 + f.nextInvoice
		f.invoices[h.invoiceID] = h
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"hostid": []any{h.id}, "invoiceid": h.invoiceID}})
	case "/apply_credit":
		id, _ := strconv.ParseInt(form.Get("invoiceid"), 10, 64)
		if f.upgradeInvoice != 0 && id == f.upgradeInvoice {
			f.upgradePaid = true
			f.write(w, map[string]any{"status": 1001})
			return
		}
		if form.Get("use_credit") == "0" {
			f.write(w, map[string]any{"status": 200, "msg": "released"})
			return
		}
		if f.failApplyOnce {
			f.failApplyOnce = false
			f.fail(w, "网络抖动")
			return
		}
		if f.insufficient {
			f.fail(w, "余额不足")
			return
		}
		if h, ok := f.invoices[id]; ok {
			h.paid = true
			f.write(w, map[string]any{"status": 1001, "data": map[string]any{"hostid": []any{h.id}, "invoiceid": id}})
			return
		}
		if h, ok := f.renewInvoices[id]; ok {
			f.renewPays++
			if f.failRenewPayAt > 0 && f.renewPays == f.failRenewPayAt {
				f.fail(w, "余额不足")
				return
			}
			h.renewed++
			h.due = ffRenewStep(h.dueTime(), h.lastCycle, f.renewFixedDays)
			if f.dropRenewPayRespOnce {
				f.dropRenewPayRespOnce = false
				f.fail(w, "网络超时") // 付款已经生效，回包丢了
				return
			}
			f.write(w, map[string]any{"status": 1001})
			return
		}
		f.fail(w, "账单不存在")
	case "/apply_credit_limit":
		id, _ := strconv.ParseInt(form.Get("invoiceid"), 10, 64)
		h, ok := f.invoices[id]
		if !ok || form.Get("use_credit_limit") != "1" {
			f.fail(w, "信用额参数不对")
			return
		}
		if !f.creditLimitOK {
			f.fail(w, "未开启信用额")
			return
		}
		h.paid = true
		f.write(w, map[string]any{"status": 1001, "data": map[string]any{"hostid": []any{h.id}}})
	case "/host/header":
		h := hostOf("host_id")
		if h == nil {
			f.fail(w, "产品不存在")
			return
		}
		status := h.status
		if h.status == "Pending" && h.paid {
			h.status = "Active" // 第一次读到 Pending（IP 已分配），之后 Active
		}
		hd := map[string]any{
			"domainstatus": status, "dedicatedip": "1.2.3.4", "assignedips": []any{"5.6.7.8"}, "domain": "vm-" + strconv.FormatInt(h.id, 10),
			"username": "root", "password": "pw", "os": "Debian 12", "port": 22, "nextduedate": h.dueTime().Unix()}
		if h.dueFormat != "" {
			loc := cstZone
			if h.dueLoc != nil {
				loc = h.dueLoc
			}
			hd["nextduedate"] = h.dueTime().In(loc).Format(h.dueFormat)
		}
		if h.dueRaw != nil {
			hd["nextduedate"] = h.dueRaw
		}
		if h.omitDue {
			delete(hd, "nextduedate")
		}
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"host_data": hd}})
	case "/provision/default":
		h := hostOf("id")
		if h == nil || form.Get("is_api") != "1" {
			f.fail(w, "provision 参数不对")
			return
		}
		switch form.Get("func") {
		case "suspend":
			h.status = "Suspended"
		case "unsuspend":
			h.status = "Active"
		default:
			f.fail(w, "未知 func")
			return
		}
		f.write(w, map[string]any{"status": 200})
	case "/host/cancel":
		h := hostOf("id")
		if h == nil || form.Get("type") != "Immediate" {
			f.fail(w, "cancel 参数不对")
			return
		}
		if h.status == "Deleted" {
			f.fail(w, "已取消")
			return
		}
		h.status = "Deleted"
		f.write(w, map[string]any{"status": 200})
	case "/upgrade/upgrade_config_post":
		if form.Get("hid") == "" {
			f.fail(w, "缺 hid")
			return
		}
		f.upgraded = map[string]string{}
		for k, v := range form {
			if strings.HasPrefix(k, "configoption[") && len(v) > 0 {
				f.upgraded[strings.TrimSuffix(strings.TrimPrefix(k, "configoption["), "]")] = v[0]
			}
		}
		f.write(w, map[string]any{"status": 200})
	case "/upgrade/checkout_config_upgrade":
		f.upgradeInvoice = 8801
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"invoiceid": f.upgradeInvoice}})
	case "/host/renew":
		h := hostOf("hostid")
		if h == nil {
			f.fail(w, "产品不存在")
			return
		}
		h.lastCycle = form.Get("billingcycles")
		f.nextInvoice++
		inv := 900 + f.nextInvoice
		f.renewInvoices[inv] = h
		f.write(w, map[string]any{"status": 200, "data": map[string]any{"invoiceid": inv}})
	default:
		f.fail(w, "unknown "+r.Method+" "+r.URL.Path)
	}
}

func newFakeFinance(t *testing.T) (*fakeFinance, *httptest.Server) {
	t.Helper()
	f := &fakeFinance{t: t, byToken: map[string]*ffHost{}, hosts: map[int64]*ffHost{}, invoices: map[int64]*ffHost{}, renewInvoices: map[int64]*ffHost{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return f, srv
}

func financeTestConfig(base string, passthrough bool) map[string]string {
	cfg := map[string]string{"base_url": base, "username": "agent", "api_password": "apipw", "downstream_url": "https://smart.example.com"}
	if passthrough {
		cfg["suspend_passthrough"] = "1"
	}
	return cfg
}

func financeTestRequest(no, pid string) plugin.ProvisionRequest {
	return plugin.ProvisionRequest{
		TenantID:     9,
		InstanceNo:   no,
		Specs:        map[string]any{"cpu": "34"},
		BillingCycle: "monthly",
		Extra: map[string]any{
			"upstream_pid": pid,
			"billingcycle": "monthly",
			"spec_map":     `{"cpu":"12"}`,
			"host_prefix":  "sc-",
		},
	}
}

func TestFinance_Conformance(t *testing.T) {
	shortReplayWindow(t)
	_, srv := newFakeFinance(t)
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, true)).(plugin.ProvisionerPlugin)
	conformance.Run(t, p, financeTestRequest("INS-FIN-1", "1"), conformance.Options{RequireMainIP: true})
}

func TestFinance_PaidFlowRecoveryAndDescribe(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeFinance(t)
	ctx := context.Background()
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)

	f.failApplyOnce = true
	if _, err := p.Provision(ctx, financeTestRequest("INS-FIN-2", "1")); err == nil {
		t.Fatal("支付抖动应报错，留给平台重试")
	}
	f.calls = nil
	res, err := p.Provision(ctx, financeTestRequest("INS-FIN-2", "1"))
	if err != nil {
		t.Fatalf("重试: %v", err)
	}
	if res.ExternalID != "301" || res.Status != "provisioning" {
		t.Fatalf("result = %+v", res)
	}
	// 重试只走 探针 → 付账单，不再加购/结算
	if got := strings.Join(f.calls, ","); got != "POST /cart/clear,POST /apply_credit" {
		t.Fatalf("重试路径 = %s", got)
	}
	if res.AccessInfo[plugin.AccessHostname] != "sc-INS-FIN-2" {
		t.Fatalf("主机名应为 前缀+实例编号: %v", res.AccessInfo)
	}
	// 已付款后再来一次：探针 400「订单已开通」+ hostid（此时上游还是 Pending）→ 直接认回，不重复开机
	res3, err := p.Provision(ctx, financeTestRequest("INS-FIN-2", "1"))
	if err != nil || res3.ExternalID != "301" {
		t.Fatalf("已开通重试应幂等: %+v err=%v", res3, err)
	}
	if len(f.hosts) != 1 {
		t.Fatalf("不应重复开机: %d", len(f.hosts))
	}

	done, _, err := p.ProvisionProgress(ctx, plugin.ResourceRef{ExternalID: "301"})
	if err != nil || done {
		t.Fatalf("首次轮询 Pending: done=%v err=%v", done, err)
	}
	done, info, err := p.ProvisionProgress(ctx, plugin.ResourceRef{ExternalID: "301"})
	if err != nil || !done || info == nil {
		t.Fatalf("二次轮询应完成: %v %v", done, err)
	}
	access := plugin.NormalizeAccess(info.Access)
	if plugin.AccessString(access, plugin.AccessMainIP) != "1.2.3.4" || plugin.AccessString(access, plugin.AccessPassword) != "pw" ||
		plugin.AccessString(access, plugin.AccessUsername) != "root" || info.OSName != "Debian 12" || plugin.AccessInt(access, plugin.AccessPort) != 22 {
		t.Fatalf("Describe 映射不对: %+v", access)
	}
	if _, has := info.Raw["password"]; has {
		t.Fatal("Raw 不应带密码")
	}
	st, err := p.QueryStatus(ctx, plugin.ResourceRef{ExternalID: "301"})
	if err != nil || st.Status != "running" {
		t.Fatalf("QueryStatus = %+v err=%v", st, err)
	}
}

func TestFinance_FreeProductAndCreditLimitFallback(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeFinance(t)
	ctx := context.Background()
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)

	res, err := p.Provision(ctx, financeTestRequest("INS-FIN-3", "2"))
	if err != nil {
		t.Fatalf("免费商品: %v", err)
	}
	if res.ExternalID != "301" || anyToStr(res.AccessInfo[plugin.AccessUsername]) != "root" {
		t.Fatalf("免费商品结算即开通: %+v", res)
	}
	if _, has := res.AccessInfo[plugin.AccessPassword]; has {
		t.Fatal("上游会覆盖我们传的密码，不能把它当机器密码写回")
	}
	if strings.Contains(strings.Join(f.calls, ","), "/apply_credit") {
		t.Fatalf("免费商品不应走支付: %v", f.calls)
	}

	// 余额不足 → 信用额兜底
	f.insufficient, f.creditLimitOK = true, true
	res, err = p.Provision(ctx, financeTestRequest("INS-FIN-4", "1"))
	if err != nil || res.ExternalID != "302" {
		t.Fatalf("信用额兜底: %+v err=%v", res, err)
	}
	if !strings.Contains(strings.Join(f.calls, ","), "/apply_credit_limit") {
		t.Fatalf("应尝试信用额: %v", f.calls)
	}

	// 都不行：释放账单并把上游原话带出来
	f.creditLimitOK = false
	f.calls = nil
	_, err = p.Provision(ctx, financeTestRequest("INS-FIN-5", "1"))
	if err == nil || !strings.Contains(err.Error(), "余额不足") {
		t.Fatalf("应报上游原话: %v", err)
	}
	joined := strings.Join(f.calls, ",")
	if strings.Count(joined, "POST /apply_credit,") < 1 || !strings.HasSuffix(joined, "POST /apply_credit") {
		t.Fatalf("失败后应释放账单(use_credit=0): %v", f.calls)
	}
}

func TestFinance_RenewTerminateOptions(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeFinance(t)
	ctx := context.Background()
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, true)).(*mofangFinancePlugin)
	if _, err := p.Provision(ctx, financeTestRequest("INS-FIN-6", "1")); err != nil {
		t.Fatal(err)
	}
	ref := plugin.ResourceRef{ExternalID: "301"}
	var r plugin.Renewer = p
	if err := r.Renew(ctx, ref, "hourly", 3); err != nil {
		t.Fatalf("Renew: %v", err)
	}
	if f.hosts[301].renewed != 3 || f.hosts[301].lastCycle != "hour" {
		t.Fatalf("续费 3 次且周期名规整: renewed=%d cycle=%q", f.hosts[301].renewed, f.hosts[301].lastCycle)
	}
	if err := p.Suspend(ctx, ref, ""); err != nil || f.hosts[301].status != "Suspended" {
		t.Fatalf("透传暂停: err=%v status=%s", err, f.hosts[301].status)
	}
	if err := p.Unsuspend(ctx, ref); err != nil || f.hosts[301].status != "Active" {
		t.Fatalf("透传恢复: err=%v status=%s", err, f.hosts[301].status)
	}
	if err := p.Terminate(ctx, ref, ""); err != nil || f.hosts[301].status != "Deleted" {
		t.Fatalf("Terminate: err=%v status=%s", err, f.hosts[301].status)
	}
	if err := p.Terminate(ctx, ref, ""); err != nil {
		t.Fatalf("Terminate 幂等: %v", err)
	}
	opts, err := p.Options(ctx, "upstream_pid", nil)
	if err != nil || len(opts) != 2 || opts[0].Value != "1" || !strings.Contains(opts[0].Label, "dcimcloud") {
		t.Fatalf("Options = %+v err=%v", opts, err)
	}
	m := p.Manifest()
	if m.Name != "mofang_finance" || m.Type != plugin.TypeProvisioner {
		t.Fatalf("manifest = %+v", m)
	}
}

// 周期：本地周期优先，商品参数 billingcycle 只是兜底
func TestFinance_CyclePrecedence(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeFinance(t)
	ctx := context.Background()
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)
	req := financeTestRequest("INS-FIN-CY", "1")
	req.BillingCycle = "annually" // 商品参数里还是 monthly
	if _, err := p.Provision(ctx, req); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if f.cartCycle != "annually" {
		t.Fatalf("本地年付应提交 annually，实际 %q", f.cartCycle)
	}
	req = financeTestRequest("INS-FIN-CY2", "1")
	req.BillingCycle = "semi_annually"
	if _, err := p.Provision(ctx, req); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if f.cartCycle != "semiannually" {
		t.Fatalf("本地半年付应提交 semiannually，实际 %q", f.cartCycle)
	}
	if financeCycle("weekly", map[string]any{"billingcycle": "monthly"}) != "monthly" {
		t.Error("本地周期对不上时应退回商品参数")
	}
	if financeCycle("weekly", nil) != "" {
		t.Error("两边都没有应为空（调用方报错）")
	}
	// 探针 200 + hostid：给了 paid 就按 paid 判，没给照旧认领
	if financeProbeAdopts(&mfapi.Response{Status: 200, Raw: map[string]any{"hostid": 5, "paid": false}}) {
		t.Error("paid=false 不应认领")
	}
	if !financeProbeAdopts(&mfapi.Response{Status: 200, Raw: map[string]any{"hostid": 5, "paid": true}}) ||
		!financeProbeAdopts(&mfapi.Response{Status: 200, Raw: map[string]any{"hostid": 5}}) {
		t.Error("paid=true / 无 paid 字段应认领")
	}
}

// 变配：upgrade_config_post → checkout_config_upgrade → apply_credit(1001)
func TestFinanceChangePlan(t *testing.T) {
	f, srv := newFakeFinance(t)
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)
	ctx := context.Background()
	res, err := p.Provision(ctx, financeTestRequest("SI-FUP-1", "1"))
	if err != nil {
		t.Fatalf("开通: %v", err)
	}
	ref := plugin.ResourceRef{InstanceID: 1, InstanceNo: "SI-FUP-1", ExternalID: res.ExternalID}
	params := map[string]any{"spec_map": `{"cpu":"cpu","memory_gb":"memory"}`}
	if err := p.ChangePlanWithParams(ctx, ref, map[string]any{"cpu": 4, "memory_gb": 8}, params); err != nil {
		t.Fatalf("变配: %v", err)
	}
	if f.upgraded["cpu"] != "4" || f.upgraded["memory"] != "8" {
		t.Fatalf("上游收到的配置项不对: %v", f.upgraded)
	}
	if !f.upgradePaid {
		t.Fatal("变配账单没有走 apply_credit")
	}
	if err := p.ChangePlanWithParams(ctx, ref, map[string]any{"cpu": 4}, map[string]any{}); err == nil {
		t.Fatal("空配置项应报错")
	}
}

// 「先看上游到期日，不够才续」（复查 M3）：老财务 nextduedate 两种格式都认；只续差的期数；
// 续到一半失败重试只补剩下的；付款成功回包丢了重试不重复续；读不到不盲续；超上限转人工。
func TestFinance_RenewUntil(t *testing.T) {
	shortReplayWindow(t)
	f, srv := newFakeFinance(t)
	ctx := context.Background()
	h := &ffHost{id: 321, status: "Active", paid: true}
	f.hosts[h.id] = h
	p := (&mofangFinancePlugin{}).WithConfig(financeTestConfig(srv.URL, false)).(*mofangFinancePlugin)
	ref := plugin.ResourceRef{ExternalID: "321"}
	target := func(until time.Time, periods int) plugin.RenewTarget {
		return plugin.RenewTarget{Until: until, BillingCycle: "monthly", Periods: periods}
	}

	// 1. 上游已经够了：不续
	if out, err := p.RenewUntil(ctx, ref, target(h.dueTime().Add(-time.Hour), 1)); err != nil || out.Periods != 0 || h.renewed != 0 {
		t.Fatalf("上游已经够了不应续: out=%+v err=%v", out, err)
	}
	// 2. 差 2 个月零两天（超过 1 天容差）：续 3 期（按自然月）
	start := h.dueTime()
	out, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 2, 2), 3))
	if err != nil || out.Periods != 3 || h.renewed != 3 || h.lastCycle != "monthly" {
		t.Fatalf("差 2 个月零两天应续 3 期: out=%+v err=%v renewed=%d cycle=%s", out, err, h.renewed, h.lastCycle)
	}
	// 3. 续到一半失败 → 重试只补剩下的
	start, f.renewPays, f.failRenewPayAt = h.dueTime(), 0, 2
	until := start.AddDate(0, 3, 0)
	if _, err := p.RenewUntil(ctx, ref, target(until, 3)); err == nil || h.renewed != 4 {
		t.Fatalf("第 2 期付款失败应报错、已续上 1 期: err=%v renewed=%d", err, h.renewed)
	}
	f.failRenewPayAt = 0
	if out, err := p.RenewUntil(ctx, ref, target(until, 3)); err != nil || out.Periods != 2 || h.renewed != 6 {
		t.Fatalf("重试应只补剩下的 2 期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	// 4. 付款成功但回包丢了 → 重试不重复续
	f.dropRenewPayRespOnce = true
	until = h.dueTime().AddDate(0, 0, 10)
	if _, err := p.RenewUntil(ctx, ref, target(until, 1)); err == nil {
		t.Fatal("回包丢了应报错")
	}
	if out, err := p.RenewUntil(ctx, ref, target(until, 1)); err != nil || out.Periods != 0 || h.renewed != 7 {
		t.Fatalf("重试时上游已延期，不应再续: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	// 5. 超上限（复查 N3 按时间算）：上游比本地续费前的到期早 13 个月 → 不续，转人工
	if _, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: h.dueTime().AddDate(0, 14, 0), LocalFrom: h.dueTime().AddDate(0, 13, 0),
		BillingCycle: "monthly", Periods: 1}); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 7 {
		t.Fatalf("上游落后 13 个月应转人工且不续: err=%v renewed=%d", err, h.renewed)
	}
	// 5b. 本地年付一次续 4 期（对齐）：照常自动续 4 期（原来「最多 36 个月」会转人工）
	if out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: h.dueTime().AddDate(4, 0, 0), LocalFrom: h.dueTime(),
		BillingCycle: "annually", Periods: 4}); err != nil || out.Periods != 4 || h.renewed != 11 || h.lastCycle != "annually" {
		t.Fatalf("本地年付续 4 期应自动续 4 期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	// 6. 日期字符串格式也认：上游到期 2020 年（早于目标），要续（上游按纯日期回，续完重读也是纯日期）
	h.due, h.dueFormat = time.Date(2020, 1, 31, 0, 0, 0, 0, cstZone), "2006-01-02"
	if out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: time.Date(2020, 3, 1, 0, 0, 0, 0, cstZone), BillingCycle: "monthly", Periods: 1}); err != nil || out.Periods != 1 {
		t.Fatalf("日期字符串格式应认出并续: out=%+v err=%v", out, err)
	}
	// 6b. 第一次同步不多续（复查 N1）：上游纯日期、本地到期带时分，客户续 1 期 → 上游只续 1 期（月付、年付）
	localOld := time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone)
	for _, c := range []struct {
		cycle  string
		months int
	}{{"monthly", 1}, {"annually", 12}} {
		h.due = time.Date(2027, 1, 10, 0, 0, 0, 0, cstZone) // 回 "2027-01-10"
		before := h.renewed
		out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: localOld.AddDate(0, c.months, 0), LocalFrom: localOld, BillingCycle: c.cycle, Periods: 1})
		if err != nil || out.Periods != 1 || h.renewed != before+1 || h.lastCycle != c.cycle {
			t.Fatalf("%s 第一次同步应只续 1 期: out=%+v err=%v renewed=%d cycle=%s", c.cycle, out, err, h.renewed-before, h.lastCycle)
		}
	}
	// 6c. 上游纯日期 01-10（按 0 点算），本地新到期 01-10 22:00：差 22 小时、不到容差，算够，不续
	h.due = time.Date(2027, 1, 10, 0, 0, 0, 0, cstZone)
	before := h.renewed
	if out, err := p.RenewUntil(ctx, ref, target(time.Date(2027, 1, 10, 22, 0, 0, 0, cstZone), 1)); err != nil || out.Periods != 0 || h.renewed != before {
		t.Fatalf("只差不到 1 天不应续: out=%+v err=%v", out, err)
	}
	// 6d. 上游纯日期 01-10，本地新到期 01-11 14:30：差 38.5 小时，超过 1 天，要续（复查第三轮 S-A：以前纯日期按当天结束算、
	//     再加 1 天容差，会判成够了，上游若在当天 0 点停就比本地早停 38.5 小时）
	if out, err := p.RenewUntil(ctx, ref, target(time.Date(2027, 1, 11, 14, 30, 0, 0, cstZone), 1)); err != nil || out.Periods != 1 || h.renewed != before+1 {
		t.Fatalf("差 38.5 小时应续 1 期: out=%+v err=%v renewed=%d", out, err, h.renewed-before)
	}
	// 7. 读不到：字段缺失、格式都对不上 → 转人工不续；主机不存在 → 转人工
	h.dueFormat = ""
	h.dueRaw, h.omitDue = nil, true
	renewed := h.renewed
	if _, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(5, 0, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != renewed {
		t.Fatalf("nextduedate 缺失应转人工且不续: err=%v", err)
	}
	h.omitDue, h.dueRaw = false, "next tuesday"
	if _, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(5, 0, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != renewed {
		t.Fatalf("nextduedate 格式对不上应转人工且不续: err=%v", err)
	}
	// 远得不合理（复查 N4）：nextduedate 是毫秒（读出来几万年以后）→ 转人工、不当成「已经够了」
	h.dueRaw = float64(time.Now().Unix() * 1000)
	if out, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(0, 1, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != renewed {
		t.Fatalf("nextduedate 远得不合理应转人工且不续: out=%+v err=%v", out, err)
	}
	// 领先 3 年以内（上游年付、本地月付）照常算够了，不续
	h.dueRaw = float64(time.Now().AddDate(2, 0, 0).Unix())
	if out, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(0, 1, 0), 1)); err != nil || out.Periods != 0 || h.renewed != renewed {
		t.Fatalf("上游领先两年应算够了: out=%+v err=%v", out, err)
	}
	// 8. 0 / "0000-00-00"：上游不按到期管，不续
	for _, raw := range []any{0, "0000-00-00"} {
		h.dueRaw = raw
		if out, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(1, 0, 0), 1)); err != nil || !out.NoExpiry || h.renewed != renewed {
			t.Fatalf("nextduedate=%v 应不续: out=%+v err=%v", raw, out, err)
		}
	}
	h.dueRaw = nil
}

func TestFinanceDueDate(t *testing.T) {
	cst := func(y int, m time.Month, d, hh, mm, ss int) time.Time {
		return time.Date(y, m, d, hh, mm, ss, 0, cstZone)
	}
	for _, c := range []struct {
		in   any
		want time.Time
		ok   bool
	}{
		{float64(1800000000), time.Unix(1800000000, 0), true},
		{"1800000000", time.Unix(1800000000, 0), true},
		{"2026-12-03", cst(2026, 12, 3, 0, 0, 0), true}, // 纯日期按当天 0 点（最早可能停机的时刻，复查第三轮 S-A）
		{"2026-12-03 15:04:05", cst(2026, 12, 3, 15, 4, 5), true},
		{float64(0), time.Time{}, true}, {"", time.Time{}, true}, {"0000-00-00", time.Time{}, true}, {nil, time.Time{}, true},
		{"12/03/2026", time.Time{}, false}, {float64(-5), time.Time{}, false}, {true, time.Time{}, false},
	} {
		got, ok := financeDueDate(c.in, cstZone)
		if ok != c.ok || !got.Equal(c.want) {
			t.Errorf("financeDueDate(%v, cstZone) = %v %v，想要 %v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}
